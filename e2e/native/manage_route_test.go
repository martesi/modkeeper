//go:build linux

package native

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/martes/modkeeper/internal/testnetwork"
)

func TestShellManageDialogRoutesFromEmptyLibraryAndRegistry(t *testing.T) {
	binary := requireGuardedNativeBinary(t, requiredEnv(t, "MODKEEPER_NATIVE_E2E_BINARY"))
	cli := requiredEnv(t, "MYGO_AUTOMATION_BINARY")
	xserver := requireIsolatedXvfb(t)
	root := t.TempDir()
	for _, dir := range []string{"config", "data", "cache", "runtime", "tmp"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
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
	tree = waitManageRouteTree(t, cli, root, "open Manage from Library", func(tree string) bool {
		return strings.Contains(tree, `"Manage Library"`) && strings.Contains(tree, `[button] "Add library"`)
	})
	clickSemantic(t, xserver, app.Process.Pid, windowID, tree, `[button] "Add library"`)
	tree = waitManageRouteTree(t, cli, root, "open Add form", func(tree string) bool {
		return strings.Contains(tree, `"Create a library"`) && strings.Contains(tree, `[button] "Browse game path"`)
	})

	closeManage := `[button] "Close manage library"`
	closeClick := prepareCloseClick(t, xserver, app.Process.Pid, windowID, tree, closeManage, "library")
	clickPreparedClose(t, closeClick)
	var closeErr error
	tree, closeErr = waitManageRouteTreeResult(t, cli, root, "close Manage from Library", func(tree string) bool {
		return emptyLibraryTree(tree) && !strings.Contains(tree, `"Create a library"`) && !strings.Contains(tree, `"Manage Library"`)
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
		return strings.Contains(tree, `"Manage Library"`) && strings.Contains(tree, `[button] "Add library"`)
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
	if err := xserver.verify(); err != nil {
		t.Fatal(err)
	}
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
