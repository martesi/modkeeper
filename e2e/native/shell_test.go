//go:build linux

package native

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestShellNavigationCollapseUsesPointerAndKeyboard(t *testing.T) {
	cli := requiredEnv(t, "MYGO_AUTOMATION_BINARY")
	binary := trustedNativeE2EBinary(t)
	xserver := requireIsolatedXvfb(t)
	root := t.TempDir()
	for _, dir := range []string{"config", "data", "cache", "runtime", "tmp"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	socket := filepath.Join(root, "automation.sock")
	// Linux sockaddr_un.sun_path is 108 bytes including its trailing NUL.
	if len(socket) >= 108 {
		t.Fatalf("native automation socket path is too long (%d bytes): %s; run with a short TMPDIR", len(socket), socket)
	}
	env := map[string]string{
		"HOME": root, "USERPROFILE": root, "APPDATA": filepath.Join(root, "config"),
		"LOCALAPPDATA":    filepath.Join(root, "local"),
		"XDG_CONFIG_HOME": filepath.Join(root, "config"), "XDG_DATA_HOME": filepath.Join(root, "data"),
		"XDG_CACHE_HOME": filepath.Join(root, "cache"), "XDG_RUNTIME_DIR": filepath.Join(root, "runtime"),
		"TMPDIR": filepath.Join(root, "tmp"), "TMP": filepath.Join(root, "tmp"), "TEMP": filepath.Join(root, "tmp"),
		"MYGO_AUTOMATION": socket, "MYGO_AUTOMATION_SESSION": "native-shell", "GDK_BACKEND": "x11",
	}
	app := exec.Command(binary)
	app.Env = envWith(os.Environ(), env)
	var appOutput synchronizedBuffer
	app.Stdout, app.Stderr = &appOutput, &appOutput
	started := time.Now()
	if err := app.Start(); err != nil {
		t.Fatalf("start built desktop app: %v", err)
	}
	appDone := make(chan error, 1)
	go func() { appDone <- app.Wait() }()
	peakRSS := startRSSSampler([]int{os.Getpid(), app.Process.Pid}, xserver)
	t.Cleanup(func() {
		_, _ = peakRSS()
		select {
		case <-appDone:
			return
		default:
		}
		if app.Process != nil {
			_ = app.Process.Kill()
			<-appDone
		}
	})

	if _, err := os.Stat(socket); err != nil {
		select {
		case appErr := <-appDone:
			appDone <- appErr
			t.Fatalf("desktop app exited before automation socket was ready: %v\n%s", appErr, appOutput.String())
		default:
		}
	}
	// Readiness is the first settled semantic shell tree, not socket creation
	// or a successful automation handshake.
	readyBy := time.Now().Add(30 * time.Second)
	var initial string
	var lastOpenErr error
	var lastOpenOutput []byte
	for time.Now().Before(readyBy) {
		cmd := exec.Command(cli, "open", "--socket", socket)
		cmd.Env = automationEnv(os.Environ(), root)
		openOutput, openErr := cmd.CombinedOutput()
		lastOpenErr, lastOpenOutput = openErr, openOutput
		if openErr == nil {
			initial = runAutomation(t, cli, root, "snapshot", "-i", "--full")
			if strings.Contains(initial, "key=shell.navigation-toggle") && strings.Contains(initial, `[button] "Manage libraries"`) {
				break
			}
		}
		select {
		case appErr := <-appDone:
			appDone <- appErr
			t.Fatalf("desktop app exited before first shell tree: %v\n%s\n%s", appErr, initial, appOutput.String())
		default:
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(initial, `key=shell.navigation-toggle`) || !strings.Contains(initial, `[button] "Manage libraries"`) {
		t.Fatalf("first settled shell tree did not become ready:\n%s\nlast automation open error: %v\nlast automation open output:\n%s\ndesktop app output:\n%s", initial, lastOpenErr, lastOpenOutput, appOutput.String())
	}
	assert := func(want, step string) string {
		t.Helper()
		output := runAutomation(t, cli, root, "snapshot", "-i", "--full")
		if !strings.Contains(output, want) {
			t.Fatalf("%s: accessibility tree missing %q:\n%s", step, want, output)
		}
		return output
	}
	// The toggle's name and focus change with input; the Library row's
	// geometry follows over several frames. Never use an in-flight snapshot
	// as the reference width or as the target of the next pointer action.
	const (
		libraryNav    = `[button] "Library"`
		closeButton   = `[button] "Close window"`
		expandedWidth = 184 - 2*6 - 1 // rail minus horizontal padding and border
		compactWidth  = 48 - 2*6 - 1
	)
	settledNavigation := func(want, step string, width, viewport float64) string {
		t.Helper()
		ready := func(tree string) bool {
			assertFocused(t, tree, `key=shell.navigation-toggle`, step)
			if !strings.Contains(tree, want) {
				t.Fatalf("%s: expected %s while waiting for Library width %g:\n%s", step, want, width, tree)
			}
			// The collapsed row is 35 DIP on both sides of a resize. Wait
			// for the shell itself to reflect the requested window size too.
			closeBounds := semanticBounds(t, tree, closeButton)
			return closeBounds.x+closeBounds.width == viewport && semanticBounds(t, tree, libraryNav).width == width
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		tree, err := waitSemanticTree(ctx, fmt.Sprintf("%s: Library width %g in window %g", step, width, viewport), ready, func(ctx context.Context) (string, error) {
			return runBoundedAutomationCommand(ctx, cli, root, "snapshot", "-i", "--full")
		})
		if err != nil {
			t.Fatal(err)
		}
		return tree
	}
	if !strings.Contains(initial, `"Library"`) || !strings.Contains(initial, `"Registry"`) || !strings.Contains(initial, `"Settings"`) {
		t.Fatalf("initial navigation destinations missing:\n%s", initial)
	}
	windowID := xdotoolWindow(t, xserver, app.Process.Pid)
	t.Logf("verified_display=%s xvfb_pid=%d selected_window=%s _NET_WM_PID=%d", xserver.display, xserver.pid, windowID, app.Process.Pid)
	clickSemantic(t, xserver, app.Process.Pid, windowID, initial, `key=shell.navigation-toggle`)
	initial = settledNavigation(`"Collapse navigation"`, "expand compact navigation", expandedWidth, 1200)
	expandedLibraryBounds := semanticBounds(t, initial, libraryNav)
	initialIndicator := assertNativeSelectedIndicator(t, windowID, root, expandedLibraryBounds)
	startup := time.Since(started)
	t.Log(initialIndicator)
	journeyStarted := time.Now()
	clickSemantic(t, xserver, app.Process.Pid, windowID, initial, `key=shell.navigation-toggle`)
	collapsed := settledNavigation(`"Expand navigation"`, "pointer collapse", compactWidth, 1200)
	collapsedLibraryBounds := semanticBounds(t, collapsed, libraryNav)
	if collapsedLibraryBounds.width >= expandedLibraryBounds.width {
		t.Fatalf("collapse did not reduce native Library navigation geometry: expanded=%+v collapsed=%+v", expandedLibraryBounds, collapsedLibraryBounds)
	}
	collapsedIndicator := assertNativeSelectedIndicator(t, windowID, root, collapsedLibraryBounds)

	// Match the browser journey's narrow/wide viewport changes by resizing the
	// actual native window. Do not refocus before the final keyboard event.
	xdotoolInput(t, xserver, app.Process.Pid, windowID, "windowsize", windowID, "350", "800")
	assertWindowSize(t, windowID, 350, 800)
	narrow := settledNavigation(`"Expand navigation"`, "narrow native window", compactWidth, 350)
	searchBounds := semanticBounds(t, narrow, `[textField] "Search mods"`)
	minimizeBounds := semanticBounds(t, narrow, `[button] "Minimize window"`)
	if searchBounds.x+searchBounds.width > minimizeBounds.x {
		t.Fatalf("search overlaps window controls at narrow width: search=%+v minimize=%+v", searchBounds, minimizeBounds)
	}
	xdotoolInput(t, xserver, app.Process.Pid, windowID, "windowsize", windowID, "1200", "800")
	assertWindowSize(t, windowID, 1200, 800)
	settledNavigation(`"Expand navigation"`, "restored native window", compactWidth, 1200)
	xdotoolInput(t, xserver, app.Process.Pid, windowID, "key", "Return")
	expanded := settledNavigation(`"Collapse navigation"`, "keyboard expand without refocus", expandedWidth, 1200)
	reexpandedLibraryBounds := semanticBounds(t, expanded, libraryNav)
	if reexpandedLibraryBounds.width != expandedLibraryBounds.width {
		t.Fatalf("keyboard expand did not restore native Library navigation geometry: initial=%+v restored=%+v", expandedLibraryBounds, reexpandedLibraryBounds)
	}
	reexpandedIndicator := assertNativeSelectedIndicator(t, windowID, root, reexpandedLibraryBounds)
	nativeCollapseResizeExpand := time.Since(journeyStarted)
	t.Log(collapsedIndicator)
	t.Log(reexpandedIndicator)
	t.Logf("library_navigation_width_dip=expanded:%.1f collapsed:%.1f reexpanded:%.1f", expandedLibraryBounds.width, collapsedLibraryBounds.width, reexpandedLibraryBounds.width)

	// Prove the semantic navigation controls reach their actual pages, then
	// return to the isolated empty Library fixture. This is outside the measured
	// native collapse/resize/expand action slice above.
	clickSemantic(t, xserver, app.Process.Pid, windowID, expanded, `[button] "Registry"`)
	registry := assert(`[button] "Manage Libraries"`, "Registry destination")
	clickSemantic(t, xserver, app.Process.Pid, windowID, registry, libraryNav)
	library := assert(`[button] "Manage libraries"`, "Library destination")
	peak, err := peakRSS()
	if err != nil {
		t.Fatalf("verify measured Xvfb process: %v", err)
	}
	if err := xserver.verify(); err != nil {
		t.Fatal(err)
	}
	t.Logf("startup_to_painted_shell_ready=%s native_collapse_resize_expand=%s peak_test_app_xvfb_tree_rss_before_search_kib=%d", startup, nativeCollapseResizeExpand, peak)

	// Use the actual local keyboard input; automation only observes focus.
	const librarySearch = `[textField] "Search mods"`
	assertFocused(t, library, libraryNav, "before focusing Library search")
	xdotoolInput(t, xserver, app.Process.Pid, windowID, "key", "ctrl+f")
	searchCtx, searchCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer searchCancel()
	if _, err := waitSemanticTree(searchCtx, "Ctrl+F focuses Library search", func(tree string) bool {
		return semanticFocused(tree, librarySearch)
	}, func(ctx context.Context) (string, error) {
		return runBoundedAutomationCommand(ctx, cli, root, "snapshot", "-i", "--full")
	}); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("MYGO_FRAME_STATS") == "all" {
		t.Logf("native_app_output_with_MYGO_FRAME_STATS=all:\n%s", appOutput.String())
	}
	// The app-drawn close button must reach the real desktop window.
	titleBar := runAutomation(t, cli, root, "snapshot", "-i", "--full")
	for _, label := range []string{`[button] "Minimize window"`, `[button] "Maximize window"`, closeButton} {
		if !strings.Contains(titleBar, label) {
			t.Fatalf("desktop title bar missing %s:\n%s", label, titleBar)
		}
	}
	clickSemantic(t, xserver, app.Process.Pid, windowID, titleBar, closeButton)
	select {
	case err := <-appDone:
		appDone <- err
		if err != nil {
			t.Fatalf("desktop window failed to close cleanly: %v\n%s", err, appOutput.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("Close window did not exit the desktop app:\n%s", appOutput.String())
	}
}

// synchronizedBuffer safely captures an app's stdout and stderr while the test
// reads diagnostics before the app process has exited.
type synchronizedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *synchronizedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *synchronizedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func assertNativeSelectedIndicator(t *testing.T, windowID, root string, row semanticRect) string {
	t.Helper()
	shot := filepath.Join(root, "native-shell.png")
	// Match the browser canvas check: sample the center of the selected 3x20
	// primary-color indicator at the left of the rail row.
	x := int(row.x + 1)
	y := int(row.y + row.height/2)
	deadline := time.Now().Add(5 * time.Second)
	var lastRGB string
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithDeadline(context.Background(), deadline)
		output, err := exec.CommandContext(ctx, "import", "-window", windowID, shot).CombinedOutput()
		captureTimedOut := ctx.Err() != nil
		cancel()
		if err != nil {
			if captureTimedOut {
				lastRGB = "screenshot capture exceeded readiness deadline"
				break
			}
			t.Fatalf("capture native shell window: %v\n%s", err, output)
		}
		file, err := os.Open(shot)
		if err != nil {
			t.Fatalf("open native shell screenshot: %v", err)
		}
		shotImage, decodeErr := png.Decode(file)
		_ = file.Close()
		if decodeErr != nil {
			t.Fatalf("decode native shell screenshot: %v", decodeErr)
		}
		if image.Pt(x, y).In(shotImage.Bounds()) {
			r, g, b, _ := shotImage.At(x, y).RGBA()
			lastRGB = fmt.Sprintf("#%02x%02x%02x", uint8(r>>8), uint8(g>>8), uint8(b>>8))
			if r>>8 <= 40 && g>>8 >= 70 && b>>8 >= 150 {
				return fmt.Sprintf("painted_selected_indicator_pixel=window:%s x:%d y:%d rgb:%s", windowID, x, y, strings.TrimPrefix(lastRGB, "#"))
			}
		} else {
			lastRGB = fmt.Sprintf("outside screenshot bounds %v", shotImage.Bounds())
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("selected Library indicator did not paint primary blue within 5s at (%d,%d); last pixel=%s", x, y, lastRGB)
	return ""
}

func requiredEnv(t *testing.T, name string) string {
	t.Helper()
	value := os.Getenv(name)
	if value == "" {
		t.Skipf("set %s by running task test:native-e2e", name)
	}
	return value
}

func runAutomation(t *testing.T, cli, home string, args ...string) string {
	t.Helper()
	output, err := runAutomationCommand(context.Background(), cli, home, args...)
	if err != nil {
		t.Fatalf("mygo-automation %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return output
}

func runAutomationCommand(ctx context.Context, cli, home string, args ...string) (string, error) {
	return runAutomationCommandWithWaitDelay(ctx, 0, cli, home, args...)
}

func runBoundedAutomationCommand(ctx context.Context, cli, home string, args ...string) (string, error) {
	return runAutomationCommandWithWaitDelay(ctx, time.Second, cli, home, args...)
}

func runAutomationCommandWithWaitDelay(ctx context.Context, waitDelay time.Duration, cli, home string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.WaitDelay = waitDelay
	cmd.Env = automationEnv(os.Environ(), home)
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func automationEnv(environment []string, home string) []string {
	return envWith(environment, map[string]string{
		"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, "config"),
		"XDG_CACHE_HOME": filepath.Join(home, "cache"), "TMPDIR": filepath.Join(home, "tmp"),
		"MYGO_AUTOMATION_SESSION": "native-shell",
	})
}

func assertFocused(t *testing.T, tree, selector, step string) {
	t.Helper()
	if !semanticFocused(tree, selector) {
		t.Fatalf("%s: expected %q to retain focus:\n%s", step, selector, tree)
	}
}

func semanticFocused(tree, selector string) bool {
	for _, line := range strings.Split(tree, "\n") {
		if strings.Contains(line, selector) && strings.Contains(line, " focused") {
			return true
		}
	}
	return false
}

func clickSemantic(t *testing.T, xserver xvfbProcess, appPID int, windowID, tree, selector string) {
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
	bounds := parseSemanticBounds(t, line)
	xdotoolInput(t, xserver, appPID, windowID, "mousemove", "--sync", "--window", windowID, strconv.Itoa(int(bounds.x+bounds.width/2)), strconv.Itoa(int(bounds.y+bounds.height/2)))
	xdotoolInput(t, xserver, appPID, windowID, "click", "1")
}

type semanticRect struct{ x, y, width, height float64 }

func semanticBounds(t *testing.T, tree, selector string) semanticRect {
	t.Helper()
	for _, line := range strings.Split(tree, "\n") {
		if strings.Contains(line, selector) {
			return parseSemanticBounds(t, line)
		}
	}
	t.Fatalf("semantic target %q not found in tree:\n%s", selector, tree)
	return semanticRect{}
}

func parseSemanticBounds(t *testing.T, line string) semanticRect {
	t.Helper()
	parts := regexp.MustCompile(`bounds=(-?[0-9.]+),(-?[0-9.]+),([0-9.]+)x([0-9.]+)`).FindStringSubmatch(line)
	if len(parts) != 5 {
		t.Fatalf("semantic target has no usable bounds: %s", line)
	}
	values := [4]float64{}
	for i := range values {
		value, err := strconv.ParseFloat(parts[i+1], 64)
		if err != nil {
			t.Fatalf("parse semantic bounds %q: %v", parts[0], err)
		}
		values[i] = value
	}
	return semanticRect{x: values[0], y: values[1], width: values[2], height: values[3]}
}

func xdotoolWindow(t *testing.T, xserver xvfbProcess, appPID int) string {
	t.Helper()
	if err := xserver.verify(); err != nil {
		t.Fatal(err)
	}
	output := xdotool(t, "search", "--onlyvisible", "--name", "Modkeeper")
	windows := strings.Fields(output)
	if len(windows) != 1 {
		t.Fatalf("expected one visible Modkeeper window on verified display %s; found %q", xserver.display, output)
	}
	windowID := windows[0]
	verifyWindowPID(t, windowID, appPID)
	return windowID
}

func assertWindowSize(t *testing.T, windowID string, wantWidth, wantHeight int) {
	t.Helper()
	geometry := xdotool(t, "getwindowgeometry", "--shell", windowID)
	width := regexp.MustCompile(`(?m)^WIDTH=([0-9]+)$`).FindStringSubmatch(geometry)
	height := regexp.MustCompile(`(?m)^HEIGHT=([0-9]+)$`).FindStringSubmatch(geometry)
	if len(width) != 2 || len(height) != 2 || width[1] != strconv.Itoa(wantWidth) || height[1] != strconv.Itoa(wantHeight) {
		t.Fatalf("native window geometry = %q, want WIDTH=%d HEIGHT=%d", geometry, wantWidth, wantHeight)
	}
}

func xdotool(t *testing.T, args ...string) string {
	t.Helper()
	output, err := exec.Command("xdotool", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("xdotool %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

func xdotoolInput(t *testing.T, xserver xvfbProcess, appPID int, windowID string, args ...string) {
	t.Helper()
	if err := xserver.verify(); err != nil {
		t.Fatal(err)
	}
	verifyWindowPID(t, windowID, appPID)
	_ = xdotool(t, args...)
}

func verifyWindowPID(t *testing.T, windowID string, wantPID int) {
	t.Helper()
	output, err := exec.Command("xprop", "-id", windowID, "_NET_WM_PID").CombinedOutput()
	if err != nil {
		t.Fatalf("read PID of selected X11 window %s: %v\n%s", windowID, err, output)
	}
	match := regexp.MustCompile(`_NET_WM_PID\(CARDINAL\) = ([0-9]+)`).FindStringSubmatch(string(output))
	if len(match) != 2 || match[1] != strconv.Itoa(wantPID) {
		t.Fatalf("selected X11 window %s has PID property %q; want launched app PID %d", windowID, strings.TrimSpace(string(output)), wantPID)
	}
}

func envWith(environment []string, values map[string]string) []string {
	result := make([]string, 0, len(environment)+len(values))
	for _, entry := range environment {
		key, _, _ := strings.Cut(entry, "=")
		if key == "WAYLAND_DISPLAY" {
			continue
		}
		if _, replaced := values[key]; !replaced {
			result = append(result, entry)
		}
	}
	for key, value := range values {
		result = append(result, fmt.Sprintf("%s=%s", key, value))
	}
	return result
}
