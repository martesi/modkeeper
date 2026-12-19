//go:build linux

package native

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/store"
	"github.com/martes/modkeeper/internal/testnetwork"
)

func TestShellManageDialogRoutesFromEmptyLibraryAndRegistry(t *testing.T) {
	cli := requiredEnv(t, "MYGO_AUTOMATION_BINARY")
	binary := trustedNativeE2EBinary(t)
	xserver := requireIsolatedXvfb(t)
	root := t.TempDir()
	for _, dir := range []string{"config", "data", "cache", "runtime", "tmp"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	config := filepath.Join(root, "config", "Modkeeper")
	if err := os.Mkdir(config, 0o700); err != nil {
		t.Fatal(err)
	}
	// This journey must never use the default live Forge endpoint.
	if err := os.WriteFile(filepath.Join(config, "config.toml"), []byte("[settings]\nforgeEndpoint = \"http://127.0.0.1:1/api/v0\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(root, "automation.sock")
	if len(socket) >= 108 {
		t.Fatalf("native automation socket path is too long (%d bytes): %s; run with a short TMPDIR", len(socket), socket)
	}
	app := exec.Command(binary)
	app.Env = manageRouteAppEnvironment(os.Environ(), root, socket)
	var appOutput synchronizedBuffer
	app.Stdout, app.Stderr = &appOutput, &appOutput
	if err := app.Start(); err != nil {
		t.Fatalf("start built desktop app: %v", err)
	}
	appDone := make(chan error, 1)
	go func() { appDone <- app.Wait() }()
	t.Cleanup(func() {
		select {
		case <-appDone:
			return
		default:
		}
		_ = app.Process.Kill()
		<-appDone
	})

	readyBy := time.Now().Add(30 * time.Second)
	var tree string
	var lastOpenErr error
	var lastOpenOutput []byte
	for time.Now().Before(readyBy) {
		cmd := exec.Command(cli, "open", "--socket", socket)
		cmd.Env = automationEnv(os.Environ(), root)
		lastOpenOutput, lastOpenErr = cmd.CombinedOutput()
		if lastOpenErr == nil {
			tree = runAutomation(t, cli, root, manageRouteSnapshotArgs()...)
			if emptyLibraryTree(tree) {
				break
			}
		}
		select {
		case appErr := <-appDone:
			appDone <- appErr
			t.Fatalf("desktop app exited before empty Library readiness: %v\n%s\n%s", appErr, tree, appOutput.String())
		default:
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !emptyLibraryTree(tree) {
		t.Fatalf("empty Library semantic tree did not become ready:\n%s\nlast automation open error: %v\n%s", tree, lastOpenErr, lastOpenOutput)
	}
	windowID := xdotoolWindow(t, xserver, app.Process.Pid)

	// Route from the actual empty Library page into Manage and inspect the Add form.
	clickSemantic(t, xserver, app.Process.Pid, windowID, tree, `[button] "Manage libraries"`)
	tree = waitManageRouteTree(t, cli, root, "open New directly from empty Library", func(tree string) bool {
		return strings.Contains(tree, `"Manage Library"`) && strings.Contains(tree, `[button] "Browse game path"`) &&
			strings.Contains(tree, `"Default library root"`) && strings.Contains(tree, `[button] "Create library"`)
	})

	// The GTK modal belongs to the app window and can cancel without ending
	// the app or opening another chooser.
	chooser := openNativeDirectoryChooser(t, xserver, app.Process.Pid, windowID, tree)
	xdotoolInput(t, xserver, app.Process.Pid, chooser, "windowfocus", "--sync", chooser)
	xdotoolInput(t, xserver, app.Process.Pid, chooser, "key", "Escape")
	waitNativeDirectoryChooserClosed(t)
	tree = waitManageRouteTree(t, cli, root, "cancel native directory chooser", func(tree string) bool {
		return strings.Contains(tree, `[button] "Browse game path"`) && !strings.Contains(tree, "Loading directory…")
	})

	closeManage := `[button] "Close manage library"`
	closeClick := prepareCloseClick(t, xserver, app.Process.Pid, windowID, tree, closeManage, "library")
	clickPreparedClose(t, closeClick)
	var closeErr error
	tree, closeErr = waitManageRouteTreeResult(t, cli, root, "close Manage from Library", func(tree string) bool {
		return emptyLibraryTree(tree) && !strings.Contains(tree, `"Create library"`) && !strings.Contains(tree, `"Manage Library"`)
	})
	if closeErr != nil {
		closeClick.captureTimeoutScreenshot()
		t.Fatal(closeClickWaitFailure(closeErr, closeClick.summary()))
	}

	// Follow real shell navigation to Registry, open the same dialog, and close it.
	clickSemantic(t, xserver, app.Process.Pid, windowID, tree, `[button] "Registry"`)
	tree = waitManageRouteTree(t, cli, root, "navigate to empty Registry", emptyRegistryTree)
	clickSemantic(t, xserver, app.Process.Pid, windowID, tree, `[button] "Manage Libraries"`)
	tree = waitManageRouteTree(t, cli, root, "open Manage from Registry", func(tree string) bool {
		return strings.Contains(tree, `"Manage Library"`) && strings.Contains(tree, `[tab] "Add library"`)
	})
	closeClick = prepareCloseClick(t, xserver, app.Process.Pid, windowID, tree, closeManage, "registry")
	clickPreparedClose(t, closeClick)
	tree, closeErr = waitManageRouteTreeResult(t, cli, root, "close Manage from Registry", func(tree string) bool {
		return emptyRegistryTree(tree) && !strings.Contains(tree, `"Manage Library"`)
	})
	if closeErr != nil {
		closeClick.captureTimeoutScreenshot()
		t.Fatal(closeClickWaitFailure(closeErr, closeClick.summary()))
	}
	clickSemantic(t, xserver, app.Process.Pid, windowID, tree, `[button] "Manage Libraries"`)
	tree = waitManageRouteTree(t, cli, root, "reopen Manage before closing the window", func(tree string) bool {
		return strings.Contains(tree, `[tab] "Add library"`)
	})
	clickSemantic(t, xserver, app.Process.Pid, windowID, tree, `[tab] "Add library"`)
	tree = waitManageRouteTree(t, cli, root, "reopen Add to create a library", func(tree string) bool {
		return strings.Contains(tree, `[button] "Create library"`)
	})
	gameRoot := filepath.Join(root, "fixture", "game")
	if err := os.MkdirAll(gameRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	// Paste as one edit so GTK cannot autocomplete a partial path.
	chooser = openNativeDirectoryChooser(t, xserver, app.Process.Pid, windowID, tree)
	xdotoolInput(t, xserver, app.Process.Pid, chooser, "windowfocus", "--sync", chooser)
	xdotoolInput(t, xserver, app.Process.Pid, chooser, "key", "ctrl+l")
	xdotoolInput(t, xserver, app.Process.Pid, chooser, "key", "ctrl+a", "BackSpace")
	stopClipboard := setNativeTestClipboard(t, xserver, gameRoot)
	xdotoolInput(t, xserver, app.Process.Pid, chooser, "key", "--delay", "200", "ctrl+v", "Return")
	waitNativeDirectoryChooserClosed(t)
	stopClipboard()
	tree = waitManageRouteTree(t, cli, root, "use the selected native directory", func(tree string) bool {
		return strings.Contains(tree, fmt.Sprintf(`[textField] "Game path" value=%q`, gameRoot))
	})

	// Keep the folder empty until selection so GTK cannot complete a child name.
	for name, contents := range map[string]string{
		"SPT/SPT.Server.exe":                 "disposable server fixture",
		"SPT/user/sptRegistry/registry.json": `{"SPT_Version":"SPT 4.0.11 - 278e72"}`,
		"EscapeFromTarkov.exe":               "disposable game fixture",
	} {
		path := filepath.Join(gameRoot, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	const libraryName = "Native E2E Library"
	// Bare Xvfb has no window manager to give the owner X11 keyboard
	// focus when GTK closes its transient chooser.
	xdotoolInput(t, xserver, app.Process.Pid, windowID, "windowfocus", "--sync", windowID)
	clickSemantic(t, xserver, app.Process.Pid, windowID, tree, `[textField] "Name"`)
	xdotoolInput(t, xserver, app.Process.Pid, windowID, "key", "ctrl+a")
	xdotoolInput(t, xserver, app.Process.Pid, windowID, "type", "--clearmodifiers", libraryName)
	tree = waitManageRouteTree(t, cli, root, "enter the library name", func(tree string) bool {
		return strings.Contains(tree, fmt.Sprintf(`[textField] "Name" value=%q`, libraryName))
	})
	clickSemantic(t, xserver, app.Process.Pid, windowID, tree, `[button] "Create library"`)
	tree = waitManageRouteTree(t, cli, root, "show created library", func(tree string) bool {
		return strings.Contains(tree, `[tab] "Add library"`) && strings.Contains(tree, `"`+libraryName+`"`) && !strings.Contains(tree, `"Create library"`)
	})
	cfg, err := store.LoadFrom(filepath.Join(config, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	wantRoot := filepath.Join(gameRoot, ".mod_keeper")
	if len(cfg.KnownLibraries) != 1 || cfg.KnownLibraries[0].LibraryRoot != wantRoot || cfg.KnownLibraries[0].ID == "" {
		t.Fatalf("persisted libraries = %+v, want one registration for %q", cfg.KnownLibraries, wantRoot)
	}

	deleteLabel := fmt.Sprintf(`[button] "Delete Library %s"`, libraryName)
	clickSemantic(t, xserver, app.Process.Pid, windowID, tree, deleteLabel)
	tree = waitManageRouteTree(t, cli, root, "open delete popover over unchanged details", func(tree string) bool {
		return strings.Contains(tree, `[button] "Cancel library deletion"`) && strings.Contains(tree, `[button] "Confirm library deletion"`) && strings.Contains(tree, `"Rename `+libraryName+`"`)
	})
	xdotoolInput(t, xserver, app.Process.Pid, windowID, "key", "Escape")
	tree = waitManageRouteTree(t, cli, root, "Escape cancels only library deletion", func(tree string) bool {
		return strings.Contains(tree, deleteLabel) && !strings.Contains(tree, `"Confirm library deletion"`)
	})

	clickSemantic(t, xserver, app.Process.Pid, windowID, tree, `[tab] "Add library"`)
	tree = waitManageRouteTree(t, cli, root, "reopen Add before closing the window", func(tree string) bool {
		return strings.Contains(tree, `[button] "Browse game path"`)
	})
	openNativeDirectoryChooser(t, xserver, app.Process.Pid, windowID, tree)
	// GTK ignores delete requests to the owner of a modal chooser. The
	// desktop's graceful quit signal goes through MyGo's App.Quit, which
	// closes the owner and dismisses its running native dialog.
	if err := xserver.verify(); err != nil {
		t.Fatal(err)
	}
	verifyWindowPID(t, windowID, app.Process.Pid)
	if err := app.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("request graceful desktop quit during native Browse: %v", err)
	}
	select {
	case err := <-appDone:
		appDone <- err
		if err != nil {
			t.Fatalf("desktop app failed to close during native Browse: %v\n%s", err, appOutput.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("desktop app did not close while the native chooser was open\n%s", appOutput.String())
	}
	waitNativeDirectoryChooserClosed(t)

	if err := xserver.verify(); err != nil {
		t.Fatal(err)
	}
}

// The clipboard belongs only to the test's isolated X server. Run xclip
// in the foreground so cleanup can stop and reap its selection owner.
func setNativeTestClipboard(t *testing.T, xserver xvfbProcess, text string) context.CancelFunc {
	t.Helper()
	if err := xserver.verify(); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	holder := exec.CommandContext(ctx, "xclip", "-quiet", "-selection", "clipboard", "-in")
	holder.Stdin = strings.NewReader(text)
	if err := holder.Start(); err != nil {
		stop()
		t.Fatalf("start X11 clipboard owner: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- holder.Wait() }()
	t.Cleanup(func() {
		stop()
		<-done
	})

	verifyCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for verifyCtx.Err() == nil {
		read := exec.CommandContext(verifyCtx, "xclip", "-selection", "clipboard", "-out")
		if actual, err := read.Output(); err == nil && string(actual) == text {
			return stop
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the test path did not reach the isolated X11 clipboard")
	return stop
}

func manageRouteAppEnvironment(parent []string, root, socket string) []string {
	return envWith(parent, map[string]string{
		"HOME": root, "USERPROFILE": root, "APPDATA": filepath.Join(root, "config"),
		"LOCALAPPDATA":    filepath.Join(root, "local"),
		"XDG_CONFIG_HOME": filepath.Join(root, "config"), "XDG_DATA_HOME": filepath.Join(root, "data"),
		"XDG_CACHE_HOME": filepath.Join(root, "cache"), "XDG_RUNTIME_DIR": filepath.Join(root, "runtime"),
		"TMPDIR": filepath.Join(root, "tmp"), "TMP": filepath.Join(root, "tmp"), "TEMP": filepath.Join(root, "tmp"),
		"MYGO_AUTOMATION": socket, "MYGO_AUTOMATION_SESSION": "native-shell", "GDK_BACKEND": "x11",
		testnetwork.PolicyEnv: testnetwork.PolicyLoopback,
		"GTK_USE_PORTAL":      "0", "GIO_USE_VFS": "local", "MODKEEPER_DEBUG": "0",
	})
}

func TestManageRouteAppEnvironmentForcesLoopbackPolicy(t *testing.T) {
	environment := manageRouteAppEnvironment(
		[]string{testnetwork.PolicyEnv + "=" + testnetwork.PolicyAllowExternal},
		"/tmp/modkeeper-native-root",
		"/tmp/modkeeper-native.sock",
	)
	var policies []string
	for _, entry := range environment {
		if strings.HasPrefix(entry, testnetwork.PolicyEnv+"=") {
			policies = append(policies, entry)
		}
	}
	if len(policies) != 1 || policies[0] != testnetwork.PolicyEnv+"="+testnetwork.PolicyLoopback {
		t.Fatalf("native app child policy entries = %q, want exactly one loopback policy", policies)
	}
}

func emptyLibraryTree(tree string) bool {
	return strings.Contains(tree, `"Activate a library"`) && strings.Contains(tree, `[button] "Manage libraries"`)
}

func emptyRegistryTree(tree string) bool {
	return strings.Contains(tree, `"No Active SPT Library"`) && strings.Contains(tree, `[button] "Manage Libraries"`)
}

func manageRouteSnapshotArgs() []string {
	return []string{"snapshot", "--full"}
}

func TestManageRouteSnapshotRetainsStaticAndInteractiveEvidence(t *testing.T) {
	args := manageRouteSnapshotArgs()
	if len(args) != 2 || args[0] != "snapshot" || args[1] != "--full" {
		t.Fatalf("manage route snapshot args = %q, want [snapshot --full] without interactive-only filtering", args)
	}

	if !emptyLibraryTree(`[text] "Activate a library"` + "\n" + `[button] "Manage libraries"`) {
		t.Fatal("empty Library readiness rejected its static message and Manage button")
	}
	if emptyLibraryTree(`[button] "Manage libraries"`) {
		t.Fatal("empty Library readiness accepted the Manage button without its static message")
	}
	if emptyLibraryTree(`[text] "Activate a library"`) {
		t.Fatal("empty Library readiness accepted its static message without the Manage button")
	}
}

func waitManageRouteTree(t *testing.T, cli, home, stage string, ready func(string) bool) string {
	t.Helper()
	tree, err := waitManageRouteTreeResult(t, cli, home, stage, ready)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func waitManageRouteTreeResult(t *testing.T, cli, home, stage string, ready func(string) bool) (string, error) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	return waitSemanticTree(ctx, stage, ready, func(ctx context.Context) (string, error) {
		return runBoundedAutomationCommand(ctx, cli, home, manageRouteSnapshotArgs()...)
	})
}

func waitSemanticTree(ctx context.Context, stage string, ready func(string) bool, snapshot func(context.Context) (string, error)) (string, error) {
	deadline, hasDeadline := ctx.Deadline()
	if !hasDeadline {
		return "", fmt.Errorf("semantic UI wait for %s requires a deadline", stage)
	}
	var lastTree string
	for {
		tree, err := snapshot(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return "", fmt.Errorf("semantic UI timed out after %s: %w\nlast snapshot output:\n%s\nlast accessibility tree:\n%s", stage, ctx.Err(), tree, lastTree)
			}
			return "", fmt.Errorf("automation snapshot failed after %s: %w\noutput:\n%s\nlast accessibility tree:\n%s", stage, err, tree, lastTree)
		}
		if ctx.Err() != nil || !time.Now().Before(deadline) {
			return "", fmt.Errorf("semantic UI timed out after %s: %w\nlast snapshot output:\n%s\nlast accessibility tree:\n%s", stage, context.DeadlineExceeded, tree, tree)
		}
		lastTree = tree
		if ready(lastTree) {
			return lastTree, nil
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", fmt.Errorf("semantic UI timed out after %s: %w\nlast accessibility tree:\n%s", stage, ctx.Err(), lastTree)
		case <-timer.C:
		}
	}
}
