//go:build linux

package native

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

func openNativeDirectoryChooser(t *testing.T, xserver xvfbProcess, pid int, windowID, tree string) string {
	t.Helper()
	clickSemantic(t, xserver, pid, windowID, tree, `[button] "Browse game path"`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xdotool", "search", "--sync", "--onlyvisible", "--all", "--pid", strconv.Itoa(pid), "--name", "^Select directory$")
	result, err := cmd.CombinedOutput()
	windows := strings.Fields(string(result))
	if err != nil || len(windows) != 1 {
		t.Fatalf("expected one visible native directory chooser: %v (%s)", err, result)
	}
	chooser := windows[0]
	verifyWindowPID(t, chooser, pid)
	output, err := runNativeDiagnosticCommand("xprop", "-id", chooser, "WM_TRANSIENT_FOR")
	parent, parseErr := strconv.ParseUint(windowID, 10, 64)
	if err != nil || parseErr != nil || !strings.HasSuffix(strings.TrimSpace(output), "0x"+strconv.FormatUint(parent, 16)) {
		t.Fatalf("directory chooser is not owned by the app window %s: %s (%v)", windowID, output, err)
	}
	return chooser
}

func waitNativeDirectoryChooserClosed(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		output, err := runNativeDiagnosticCommand("xdotool", "search", "--onlyvisible", "--name", "^Select directory$")
		var exited *exec.ExitError
		if errors.As(err, &exited) && exited.ExitCode() == 1 && strings.TrimSpace(output) == "" {
			return // xdotool exits 1 when there are no matching windows.
		}
		if err != nil {
			t.Fatalf("search for dismissed chooser: %v (%s)", err, output)
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("native directory chooser stayed visible")
}
