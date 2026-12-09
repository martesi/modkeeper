//go:build linux

package native

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const nativeDiagnosticCommandTimeout = 1500 * time.Millisecond

type closeClickDiagnostics struct {
	startedAt        time.Time
	xserver          xvfbProcess
	target           string
	bounds           semanticRect
	windowID         string
	appPID           int
	x                int
	y                int
	geometry         string
	pointer          string
	beforeScreenshot string
	afterScreenshot  string
	moveAt           time.Time
	clickAt          time.Time
	issues           []string
}

func prepareCloseClick(t *testing.T, xserver xvfbProcess, appPID int, windowID, tree, selector, journey string) *closeClickDiagnostics {
	t.Helper()
	line := ""
	for _, candidate := range strings.Split(tree, "\n") {
		if strings.Contains(candidate, selector) {
			line = candidate
			break
		}
	}
	if line == "" {
		t.Fatalf("semantic target %q not found in tree:\n%s", selector, tree)
	}
	diagnostics := &closeClickDiagnostics{
		startedAt: time.Now(), target: line, bounds: parseSemanticBounds(t, line),
		xserver: xserver, windowID: windowID, appPID: appPID,
	}
	diagnostics.x = int(diagnostics.bounds.x + diagnostics.bounds.width/2)
	diagnostics.y = int(diagnostics.bounds.y + diagnostics.bounds.height/2)
	if output, err := runNativeDiagnosticCommand("xdotool", "getwindowgeometry", "--shell", windowID); err != nil {
		diagnostics.issues = append(diagnostics.issues, fmt.Sprintf("window geometry: %v; output=%q", err, output))
	} else {
		diagnostics.geometry = output
	}
	diagnostics.beforeScreenshot = captureNativeDiagnosticScreenshot(windowID, journey+"-before", diagnostics)
	t.Logf("close-click diagnostic before: %s", diagnostics.summary())
	return diagnostics
}

func clickPreparedClose(t *testing.T, diagnostics *closeClickDiagnostics) {
	t.Helper()
	point := []string{strconv.Itoa(diagnostics.x), strconv.Itoa(diagnostics.y)}
	xdotoolInput(t, diagnostics.xserver, diagnostics.appPID, diagnostics.windowID,
		"mousemove", "--sync", "--window", diagnostics.windowID, point[0], point[1])
	diagnostics.moveAt = time.Now()
	if output, err := runNativeDiagnosticCommand("xdotool", "getmouselocation", "--shell"); err != nil {
		diagnostics.issues = append(diagnostics.issues, fmt.Sprintf("pointer location after move: %v; output=%q", err, output))
	} else {
		diagnostics.pointer = output
	}
	t.Logf("close-click diagnostic moved: %s", diagnostics.summary())
	xdotoolInput(t, diagnostics.xserver, diagnostics.appPID, diagnostics.windowID, "click", "1")
	diagnostics.clickAt = time.Now()
	t.Logf("close-click diagnostic clicked: %s", diagnostics.summary())
}

func (d *closeClickDiagnostics) captureTimeoutScreenshot() {
	d.afterScreenshot = captureNativeDiagnosticScreenshot(d.windowID, "close-timeout", d)
}

func captureNativeDiagnosticScreenshot(windowID, label string, diagnostics *closeClickDiagnostics) string {
	root := os.Getenv("MODKEEPER_E2E_ARTIFACTS")
	if root == "" {
		diagnostics.issues = append(diagnostics.issues, "screenshots unavailable: MODKEEPER_E2E_ARTIFACTS is unset")
		return "unavailable (artifact directory unset)"
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		diagnostics.issues = append(diagnostics.issues, fmt.Sprintf("create screenshot directory: %v", err))
		return fmt.Sprintf("unavailable (create directory: %v)", err)
	}
	file, err := os.CreateTemp(root, "native-manage-"+label+"-*.png")
	if err != nil {
		diagnostics.issues = append(diagnostics.issues, fmt.Sprintf("create screenshot file in %s: %v", root, err))
		return fmt.Sprintf("unavailable (create file: %v)", err)
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		diagnostics.issues = append(diagnostics.issues, fmt.Sprintf("close screenshot file %s: %v", path, err))
		return fmt.Sprintf("unavailable (close file: %v)", err)
	}
	output, err := runNativeDiagnosticCommand("import", "-window", windowID, path)
	if err != nil {
		diagnostics.issues = append(diagnostics.issues, fmt.Sprintf("screenshot %s: %v; output=%q", path, err, output))
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			diagnostics.issues = append(diagnostics.issues, fmt.Sprintf("remove incomplete screenshot %s: %v", path, removeErr))
		}
		return fmt.Sprintf("failed (%s: %v)", path, err)
	}
	return path
}

func runNativeDiagnosticCommand(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), nativeDiagnosticCommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 250 * time.Millisecond
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return string(output), fmt.Errorf("diagnostic command timed out after %s: %w", nativeDiagnosticCommandTimeout, ctx.Err())
	}
	if err != nil {
		return string(output), fmt.Errorf("diagnostic command %s %s: %w", name, strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(output)), nil
}

func (d *closeClickDiagnostics) summary() string {
	issues := "none"
	if len(d.issues) != 0 {
		issues = strings.Join(d.issues, " | ")
	}
	return fmt.Sprintf("started_at=%s target=%q bounds=%+v window_id=%s app_pid=%d geometry=%q window_relative_point=(%d,%d) moved_at=%s pointer_after_move=%q clicked_at=%s screenshot_before=%q screenshot_after_timeout=%q diagnostic_issues=%s",
		d.startedAt.Format(time.RFC3339Nano), d.target, d.bounds, d.windowID, d.appPID,
		d.geometry, d.x, d.y, timeString(d.moveAt), d.pointer, timeString(d.clickAt),
		d.beforeScreenshot, d.afterScreenshot, issues)
}

func timeString(value time.Time) string {
	if value.IsZero() {
		return "not-recorded"
	}
	return value.Format(time.RFC3339Nano)
}

func closeClickWaitFailure(waitErr error, diagnostics string) error {
	return fmt.Errorf("%w\nclose-click diagnostic: %s", waitErr, diagnostics)
}

func TestRunNativeDiagnosticCommandBoundsTimeout(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "diagnostic-child.pid")
	started := time.Now()
	output, err := runNativeDiagnosticCommand("/bin/sh", "-c", `echo $$ > "$1"; exec /bin/sleep 5`, "sh", pidFile)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("diagnostic command error = %v, want bounded timeout", err)
	}
	if time.Since(started) > 3*time.Second {
		t.Fatalf("diagnostic command exceeded its bound: %s", time.Since(started))
	}
	if output != "" {
		t.Fatalf("timed-out diagnostic output = %q, want empty", output)
	}
	pid, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read timed-out diagnostic PID: %v", err)
	}
	if _, err := os.Stat(filepath.Join("/proc", strings.TrimSpace(string(pid)))); !os.IsNotExist(err) {
		t.Fatalf("timed-out diagnostic process remains after command cleanup: stat error=%v", err)
	}
}

func TestCloseClickWaitFailureRetainsTimeoutAndDiagnosticErrors(t *testing.T) {
	waitErr := fmt.Errorf("semantic UI timed out: %w", context.DeadlineExceeded)
	diagnostics := &closeClickDiagnostics{issues: []string{"screenshot failed: permission denied"}}
	wrapped := closeClickWaitFailure(waitErr, diagnostics.summary())
	if !errors.Is(wrapped, context.DeadlineExceeded) {
		t.Fatalf("wrapped failure %v does not retain original timeout", wrapped)
	}
	if !strings.Contains(wrapped.Error(), "screenshot failed: permission denied") {
		t.Fatalf("wrapped failure %v does not retain diagnostic capture error", wrapped)
	}
}

func TestNativeScreenshotFailureIsRecordedWithoutCreatingArtifacts(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MODKEEPER_E2E_ARTIFACTS", root)
	diagnostics := &closeClickDiagnostics{}
	result := captureNativeDiagnosticScreenshot("not-a-window", "failure-case", diagnostics)
	if !strings.Contains(result, "failed") {
		t.Fatalf("screenshot result = %q, want a recorded failure", result)
	}
	if len(diagnostics.issues) != 1 || !strings.Contains(diagnostics.issues[0], "screenshot") {
		t.Fatalf("screenshot diagnostic issues = %q, want one capture error", diagnostics.issues)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed screenshot left artifacts behind: %v", entries)
	}
}
