//go:build linux

package native

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/deployment"
	"github.com/martes/modkeeper/backend/store"
	"github.com/martes/modkeeper/internal/testnetwork"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestNativeWindowCancelsAndCompletesContainedSync(t *testing.T) {
	cli := requiredEnv(t, "MYGO_AUTOMATION_BINARY")
	t.Setenv(testnetwork.PolicyEnv, testnetwork.PolicyLoopback)
	binary := trustedNativeE2EBinary(t)
	xserver := requireIsolatedXvfb(t)
	root := t.TempDir()
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil || realRoot != root {
		t.Fatalf("temporary root must not cross a symlink: %s (%v)", realRoot, err)
	}
	for _, dir := range []string{"config", "data", "cache", "state", "runtime", "tmp", "hook"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	var forgeRequests atomic.Int32
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		forgeRequests.Add(1)
		http.Error(w, "unexpected request in Sync journey", http.StatusForbidden)
	}))
	defer forge.Close()

	const mod = "native-real-sync"
	fixture := testkit.NewFixtureAt(t, filepath.Join(root, "fixture"))
	fixture.InstallArchives(fixture.WriteArchive(mod, "content.txt"))
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture is missing its active library")
	}
	libraryID := *workspace.ActiveLibraryID
	library := filepath.Join(fixture.Env.Root, "library")
	game := fixture.Env.GameRoot
	config, err := store.LoadFrom(fixture.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	registration := config.FindLibrary(libraryID)
	if len(config.KnownLibraries) != 1 || registration == nil || registration.LibraryRoot != library {
		t.Fatalf("configuration must register only the fixture library at %s", library)
	}
	config.Settings.ForgeEndpoint = forge.URL
	appConfig := filepath.Join(root, "config", "Modkeeper", "config.toml")
	if err := store.SaveTo(appConfig, config); err != nil {
		t.Fatal(err)
	}
	legacyHistory := filepath.Join(filepath.Dir(appConfig), "task-history.json")
	const legacyData = `[{"taskId":"synthetic-legacy-install","libraryId":"legacy-library","operation":"forge_install","status":"success","timestamp":"2026-01-01T00:00:00Z","logTail":[]}]`
	writeNativeSyncFile(t, legacyHistory, legacyData)
	// Paths created by the fixture and configuration must be real directories
	// or files before the app starts against this disposable tree.
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type()&os.ModeSymlink != 0 {
			t.Fatalf("unexpected symbolic link before Sync: %s", path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	layout := deployment.Layout{LibraryRoot: library, GameRoot: game}
	if err := deployment.CheckNoPendingSync(layout); err != nil {
		t.Fatalf("fixture has pending recovery before admission: %v", err)
	}

	sentinel := filepath.Join(game, "fixture-sentinel.txt")
	writeNativeSyncFile(t, sentinel, "unchanged")
	hook := filepath.Join(root, "hook")
	writeNativeSyncFile(t, filepath.Join(hook, "pause-at"), "pre-publication")
	published := filepath.Join(fixture.Env.ServerMods, mod, "content.txt")
	socket := filepath.Join(root, "automation.sock")
	if len(socket) >= 108 {
		t.Fatalf("automation socket path exceeds the Unix socket limit: %s", socket)
	}
	app, done, output := startContainedSyncApp(t, binary, root, socket, hook)
	openContainedSyncSocket(t, cli, root, socket, done, output)
	tree := waitManageRouteTree(t, cli, root, "fixture Library and Sync button", func(tree string) bool {
		return strings.Contains(tree, `[button] "Sync"`) && strings.Contains(tree, mod)
	})
	window := xdotoolWindow(t, xserver, app.Process.Pid)
	click := func(tree, selector string) {
		clickSemantic(t, xserver, app.Process.Pid, window, tree, selector)
	}
	click(tree, `[button] "Sync"`)
	waitNativeSyncMarker(t, filepath.Join(hook, "reached"))
	assertNativeSyncUnpublished(t, published)
	tree = waitManageRouteTree(t, cli, root, "Tasks navigation during Sync", func(tree string) bool {
		return strings.Contains(tree, `[button] "Tasks"`)
	})
	click(tree, `[button] "Tasks"`)
	const cancelControl = `[button] "Cancel Sync"`
	tree = waitManageRouteTree(t, cli, root, "Cancel control for the active real Sync", func(tree string) bool {
		return strings.Contains(tree, cancelControl)
	})
	if strings.Count(tree, cancelControl) != 1 {
		t.Fatalf("want exactly one real Sync cancellation target:\n%s", tree)
	}
	click(tree, cancelControl)
	waitNativeSyncMarker(t, filepath.Join(hook, "cancelled"))
	assertNativeSyncUnpublished(t, published)

	tree = waitManageRouteTree(t, cli, root, "Cancelled result and Library navigation", func(tree string) bool {
		return strings.Contains(tree, `"Cancelled"`) && !strings.Contains(tree, "legacy-library") && strings.Contains(tree, `[button] "Library"`)
	})
	click(tree, `[button] "Library"`)
	tree = waitManageRouteTree(t, cli, root, "Library after leaving Task Center", func(tree string) bool {
		return strings.Contains(tree, `[button] "Sync"`) && !strings.Contains(tree, "Task Center page")
	})
	if err := os.Remove(filepath.Join(hook, "reached")); err != nil {
		t.Fatal(err)
	}
	click(tree, `[button] "Sync"`)
	waitNativeSyncMarker(t, filepath.Join(hook, "reached"))
	assertNativeSyncUnpublished(t, published)
	writeNativeSyncFile(t, filepath.Join(hook, "release"), "continue")
	tree = waitManageRouteTree(t, cli, root, "Task Center navigation after successful Sync", func(tree string) bool {
		return strings.Contains(tree, `[button] "Tasks"`)
	})
	click(tree, `[button] "Tasks"`)
	waitManageRouteTree(t, cli, root, "separate completed and cancelled Sync outcomes in this session", func(tree string) bool {
		return strings.Contains(tree, `"Completed"`) && strings.Contains(tree, `"Cancelled"`) &&
			strings.Count(tree, `[button] "Dismiss Sync for `) == 2 && !strings.Contains(tree, "legacy-library")
	})
	if data, err := os.ReadFile(published); err != nil || string(data) != "test archive" {
		t.Fatalf("completed Sync did not publish fixture bytes: %q (%v)", data, err)
	}
	requestNativeWindowClose(t, xserver, app.Process.Pid, window)
	select {
	case <-done:
		if err := app.ProcessState.ExitCode(); err != 0 {
			t.Fatalf("desktop exited with status %d:\n%s", err, output.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the built desktop did not exit after closing its window:\n%s", output.String())
	}

	// Open the same configuration in a fresh process, without starting another task.
	restartSocket := filepath.Join(root, "restarted.sock")
	restarted, restartedDone, restartedOutput := startContainedSyncApp(t, binary, root, restartSocket, hook)
	openContainedSyncSocket(t, cli, root, restartSocket, restartedDone, restartedOutput)
	tree = waitManageRouteTree(t, cli, root, "Library after process restart", func(tree string) bool {
		return strings.Contains(tree, `[button] "Tasks"`) && strings.Contains(tree, mod)
	})
	restartedWindow := xdotoolWindow(t, xserver, restarted.Process.Pid)
	clickSemantic(t, xserver, restarted.Process.Pid, restartedWindow, tree, `[button] "Tasks"`)
	waitManageRouteTree(t, cli, root, "empty Task Center after process restart", func(tree string) bool {
		return strings.Contains(tree, "No events yet.") && !strings.Contains(tree, "legacy-library")
	})
	requestNativeWindowClose(t, xserver, restarted.Process.Pid, restartedWindow)
	select {
	case <-restartedDone:
		if err := restarted.ProcessState.ExitCode(); err != 0 {
			t.Fatalf("restarted desktop exited with status %d:\n%s", err, restartedOutput.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("restarted desktop did not exit after closing its window:\n%s", restartedOutput.String())
	}
	if data, err := os.ReadFile(legacyHistory); err != nil || string(data) != legacyData {
		t.Fatalf("legacy Task Center history was changed: %q (%v)", data, err)
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "unchanged" {
		t.Fatalf("fixture sentinel was changed: %q (%v)", data, err)
	}
	if err := deployment.CheckNoPendingSync(layout); err != nil {
		t.Fatalf("completed Sync left pending recovery: %v", err)
	}
	if requests := forgeRequests.Load(); requests != 0 {
		t.Fatalf("Sync unexpectedly made %d requests to the fixture Forge endpoint", requests)
	}
}

func openContainedSyncSocket(t *testing.T, cli, root, socket string, done <-chan struct{}, output *synchronizedBuffer) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var lastErr error
	for ctx.Err() == nil {
		info, err := os.Lstat(socket)
		if err == nil {
			if info.Mode()&os.ModeSocket == 0 {
				t.Fatalf("native automation path is not a Unix socket: %s", socket)
			}
			attempt, finish := context.WithTimeout(ctx, time.Second)
			_, lastErr = runBoundedAutomationCommand(attempt, cli, root, "open", "--socket", socket)
			finish()
			if lastErr == nil {
				return
			}
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		select {
		case <-done:
			t.Fatalf("built desktop exited before its fixture socket was ready: %s", output.String())
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Fatalf("native fixture socket did not become ready: %v\n%s", lastErr, output.String())
}

func startContainedSyncApp(t *testing.T, binary, root, socket, hook string) (*exec.Cmd, <-chan struct{}, *synchronizedBuffer) {
	t.Helper()
	app := exec.Command(binary)
	app.Dir = root
	for _, key := range []string{"PATH", "DISPLAY", "XAUTHORITY", "LD_LIBRARY_PATH", "FONTCONFIG_FILE", "XDG_DATA_DIRS", "__EGL_VENDOR_LIBRARY_DIRS", "GIO_MODULE_DIR"} {
		if value, ok := os.LookupEnv(key); ok {
			app.Env = append(app.Env, key+"="+value)
		}
	}
	app.Env = envWith(app.Env, map[string]string{
		"HOME": root, "XDG_CONFIG_HOME": filepath.Join(root, "config"), "XDG_CACHE_HOME": filepath.Join(root, "cache"),
		"XDG_DATA_HOME": filepath.Join(root, "data"), "XDG_STATE_HOME": filepath.Join(root, "state"),
		"XDG_RUNTIME_DIR": filepath.Join(root, "runtime"), "TMPDIR": filepath.Join(root, "tmp"),
		"MYGO_AUTOMATION": socket, "MYGO_AUTOMATION_SESSION": "native-shell",
		"GDK_BACKEND": "x11", "GIO_USE_VFS": "local", "GSETTINGS_BACKEND": "memory",
		"DBUS_SESSION_BUS_ADDRESS": "unix:path=" + filepath.Join(root, "runtime", "no-session-bus"),
		"NO_AT_BRIDGE":             "1", "MODKEEPER_E2E_SYNC_HOOK_DIR": hook,
		testnetwork.PolicyEnv: testnetwork.PolicyLoopback,
	})
	app.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	app.WaitDelay = time.Second
	output := &synchronizedBuffer{}
	app.Stdout, app.Stderr = output, output
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = app.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		select {
		case <-done:
		default:
			if err := syscall.Kill(-app.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
				t.Errorf("stop owned native test process group: %v", err)
			}
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Errorf("owned native test process did not exit:\n%s", output.String())
			}
		}
	})
	return app, done, output
}

func writeNativeSyncFile(t *testing.T, path, data string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := file.WriteString(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		t.Fatal(err)
	}
}

func waitNativeSyncMarker(t *testing.T, path string) {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(25 * time.Millisecond) {
		if data, err := os.ReadFile(path); err == nil && string(data) == "pre-publication" {
			return
		}
	}
	t.Fatalf("no real Sync boundary marker in %s", filepath.Base(path))
}

func assertNativeSyncUnpublished(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("deployment published before release: %s (%v)", path, err)
	}
}
