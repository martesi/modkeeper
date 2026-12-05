//go:build e2e

package uiapp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/deployment"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const syncHookEnv = "MODKEEPER_E2E_SYNC_HOOK_DIR"

const (
	syncRestartChildEnv = "MODKEEPER_E2E_SYNC_RESTART_CHILD"
	syncRestartRootEnv  = "MODKEEPER_E2E_SYNC_RESTART_ROOT"
)

// TestHeadlessRootSyncRecoversAfterProcessKill exercises the real desktop
// backend across a forced process boundary. The parent owns all fixture data
// and inspects the durable intent before starting a replacement process.
func TestHeadlessRootSyncRecoversAfterProcessKill(t *testing.T) {
	switch os.Getenv(syncRestartChildEnv) {
	case "interrupt":
		interruptRootSyncChild(t)
		return
	case "retry":
		retryRootSyncChild(t)
		return
	}

	root := t.TempDir()
	for _, dir := range []string{"home", "config", "data", "cache", "tmp"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatalf("create disposable child %s: %v", dir, err)
		}
	}
	fixture, _, _ := newSyncFixtureAt(t, filepath.Join(root, "fixture"))
	archive := fixture.WriteArchive("process-restart", "content.txt")
	fixture.InstallArchives(archive)
	unrelatedSentinel := filepath.Join(fixture.Env.ServerMods, "unrelated-sentinel", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(unrelatedSentinel), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unrelatedSentinel, []byte("leave this deployment alone"), 0600); err != nil {
		t.Fatal(err)
	}
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	libraryID := *workspace.ActiveLibraryID
	hookDir := filepath.Join(root, "sync-hook")
	if err := os.MkdirAll(hookDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookDir, "pause-at"), []byte("pre-publication"), 0600); err != nil {
		t.Fatal(err)
	}

	cmd := startSyncRestartChild(t, root, "interrupt", hookDir)
	if !waitForHookMarker(t, filepath.Join(hookDir, "reached"), 10*time.Second) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("real root Sync did not reach pre-publication boundary")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("forcibly kill interrupted Sync process: %v", err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("interrupted Sync process exited cleanly; expected forced termination")
	}
	cmd.Process = nil

	// Inspect files only after the process is reaped. This boundary is before
	// publication, so absence of the destination is the expected disk state.
	intentPath := deployment.Layout{LibraryRoot: fixture.Env.LibraryRoot}.Paths().SyncIntent
	var journal struct {
		Records []struct {
			Token     string `toml:"token"`
			Completed bool   `toml:"completed"`
			Targets   []struct {
				Path string `toml:"path"`
			} `toml:"targets"`
		} `toml:"records"`
	}
	if _, err := toml.DecodeFile(intentPath, &journal); err != nil {
		t.Fatalf("read interrupted intent: %v", err)
	}
	if len(journal.Records) == 0 {
		t.Fatal("forced process exit left no durable Sync intent")
	}
	var token string
	foundTarget := false
	for _, record := range journal.Records {
		if record.Token == "" || record.Completed || len(record.Targets) == 0 {
			t.Fatalf("unexpected interrupted intent record: %+v", record)
		}
		for _, target := range record.Targets {
			if strings.Contains(filepath.ToSlash(target.Path), "/process-restart/") {
				foundTarget = true
				token = record.Token
			}
		}
	}
	if !foundTarget {
		t.Fatalf("interrupted intent does not describe the test mod target: %+v", journal.Records)
	}
	var manifest struct {
		IsDirty bool `toml:"isDirty"`
	}
	if _, err := toml.DecodeFile(filepath.Join(fixture.Env.LibraryRoot, "manifest.toml"), &manifest); err != nil {
		t.Fatal(err)
	}
	if !manifest.IsDirty {
		t.Fatal("interrupted Sync did not preserve dirty manifest")
	}
	deployed := filepath.Join(fixture.Env.ServerMods, "process-restart", "content.txt")
	if _, err := os.Lstat(deployed); !os.IsNotExist(err) {
		t.Fatalf("pre-publication interruption unexpectedly published data (stat: %v)", err)
	}

	// The second process opens the existing config and drives Sync through the
	// production root; no fixture is recreated and no event is injected.
	writeRestartChildProof(t, root, token, libraryID)
	output, err := runSyncRestartChild(root, "retry", "")
	if err != nil {
		t.Fatalf("replacement root Sync process: %v\n%s", err, output)
	}
	assertSyncRestartIntentCompleted(t, intentPath, token)
	if contents, err := os.ReadFile(deployed); err != nil || string(contents) != "test archive" {
		t.Fatalf("recovered deployed bytes = %q, %v", contents, err)
	}
	sentinel := filepath.Join(fixture.Env.LibraryRoot, "mods", "process-restart", "content.txt")
	if contents, err := os.ReadFile(sentinel); err != nil || string(contents) != "test archive" {
		t.Fatalf("unrelated library source bytes = %q, %v", contents, err)
	}
	if contents, err := os.ReadFile(unrelatedSentinel); err != nil || string(contents) != "leave this deployment alone" {
		t.Fatalf("unrelated deployed sentinel = %q, %v", contents, err)
	}
}

func newSyncFixtureAt(t *testing.T, root string) (*testkit.Fixture, *uiapp.EventBus, uiapp.Backend) {
	t.Helper()
	bus := uiapp.NewEventBus()
	var backend uiapp.Backend
	fixture := testkit.NewFixtureAtWithAppSetup(t, root, func(f *testkit.Fixture) func() {
		backend = uiapp.NewDesktopBackend(f.App, bus)
		return observeEventBus(t, bus, f.Events)
	})
	return fixture, bus, backend
}

func startSyncRestartChild(t *testing.T, root, mode, hookDir string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHeadlessRootSyncRecoversAfterProcessKill$", "-test.count=1")
	cmd.Env = syncRestartEnvironment(root, mode, hookDir)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s Sync child: %v", mode, err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return cmd
}

func runSyncRestartChild(root, mode, hookDir string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHeadlessRootSyncRecoversAfterProcessKill$", "-test.count=1")
	cmd.Env = syncRestartEnvironment(root, mode, hookDir)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return output, fmt.Errorf("child exceeded 30 second bound: %w", ctx.Err())
	}
	return output, err
}

func syncRestartEnvironment(root, mode, hookDir string) []string {
	env := make([]string, 0, len(os.Environ())+4)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case syncRestartChildEnv, syncRestartRootEnv, syncHookEnv, "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMPDIR", "TMP", "TEMP":
			continue
		}
		env = append(env, entry)
	}
	home := filepath.Join(root, "home")
	env = append(env, "HOME="+home, "USERPROFILE="+home, "XDG_CONFIG_HOME="+filepath.Join(root, "config"), "XDG_DATA_HOME="+filepath.Join(root, "data"), "XDG_CACHE_HOME="+filepath.Join(root, "cache"), "TMPDIR="+filepath.Join(root, "tmp"), "TMP="+filepath.Join(root, "tmp"), "TEMP="+filepath.Join(root, "tmp"), syncRestartChildEnv+"="+mode, syncRestartRootEnv+"="+root)
	if hookDir != "" {
		env = append(env, syncHookEnv+"="+hookDir)
	}
	return env
}

func interruptRootSyncChild(t *testing.T) {
	root := os.Getenv(syncRestartRootEnv)
	if root == "" {
		t.Fatal("interrupt child has no parent-owned root")
	}
	app := backend.NewAppAt(filepath.Join(root, "fixture", "config", "config.toml"))
	if app.InitErr != nil {
		t.Fatal(app.InitErr)
	}
	bus := uiapp.NewEventBus()
	app.Sink = bus
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	if err := app.Library.WaitForInitialLoad(); err != nil {
		t.Fatal(err)
	}
	backend := uiapp.NewDesktopBackend(app, bus)
	tester := newSyncTester(t, backend, bus)
	if err := tester.Click("Sync"); err != nil {
		t.Fatal(err)
	}
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for {
		tester.Frame()
		if _, err := os.Stat(filepath.Join(os.Getenv(syncHookEnv), "reached")); err == nil {
			select {}
		}
		select {
		case <-deadline.C:
			t.Fatal("Sync did not reach the parent-controlled hook")
		default:
			runtime.Gosched()
		}
	}
}

func retryRootSyncChild(t *testing.T) {
	root := os.Getenv(syncRestartRootEnv)
	if root == "" {
		t.Fatal("retry child has no parent-owned root")
	}
	proof, err := os.ReadFile(filepath.Join(root, "restart-proof"))
	if err != nil {
		t.Fatal(err)
	}
	var expected struct{ Token, LibraryID string }
	if err := json.Unmarshal(proof, &expected); err != nil {
		t.Fatal(err)
	}
	app := backend.NewAppAt(filepath.Join(root, "fixture", "config", "config.toml"))
	if app.InitErr != nil {
		t.Fatal(app.InitErr)
	}
	bus := uiapp.NewEventBus()
	app.Sink = bus
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	if err := app.Library.WaitForInitialLoad(); err != nil {
		t.Fatal(err)
	}
	backend := uiapp.NewDesktopBackend(app, bus)
	tester := newSyncTester(t, backend, bus)
	subscription := bus.Subscribe()
	defer subscription.Close()
	if err := tester.Click("Sync"); err != nil {
		t.Fatal(err)
	}
	taskID := ""
	var progress []models.TaskProgressEvent
	var resultSeen bool
	var terminalSeen bool
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	for {
		tester.Frame()
		select {
		case event := <-subscription.Events():
			if event.Kind == uiapp.EventProgress {
				var p models.TaskProgressEvent
				if err := json.Unmarshal(event.Data, &p); err != nil {
					t.Fatal(err)
				}
				if p.Operation != models.TaskOperationSync || p.LibraryID != expected.LibraryID {
					continue
				}
				if taskID == "" {
					taskID = p.TaskID
				}
				if p.TaskID == taskID {
					progress = append(progress, p)
					terminalSeen = p.Stage == models.TaskStageTaskCompleted
				}
			}
			if event.Kind == uiapp.EventWorkspace {
				var result models.WorkspaceEvent
				if err := json.Unmarshal(event.Data, &result); err != nil {
					t.Fatal(err)
				}
				if result.Type == models.WorkspaceEventSyncCompleted && taskID != "" && result.TaskID == taskID {
					if result.Status != models.SyncSuccess {
						t.Fatalf("retry Sync result = %q", result.Status)
					}
					resultSeen = true
				}
			}
			if resultSeen && terminalSeen {
				if len(progress) < 3 {
					t.Fatalf("real Sync progress events = %+v", progress)
				}
				return
			}
		case <-deadline.C:
			t.Fatalf("replacement root did not complete a real Sync; progress=%+v", progress)
		default:
			runtime.Gosched()
		}
	}
}

func writeRestartChildProof(t *testing.T, root, token, libraryID string) {
	t.Helper()
	data, err := json.Marshal(struct{ Token, LibraryID string }{token, libraryID})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "restart-proof"), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func assertSyncRestartIntentCompleted(t *testing.T, path, token string) {
	t.Helper()
	var journal struct {
		Records []struct {
			Token     string `toml:"token"`
			Completed bool   `toml:"completed"`
		} `toml:"records"`
	}
	if _, err := toml.DecodeFile(path, &journal); err != nil {
		t.Fatal(err)
	}
	for _, r := range journal.Records {
		if r.Token == token && r.Completed {
			return
		}
	}
	t.Fatalf("reopened root Sync did not complete original intent token %q: %+v", token, journal.Records)
}

// These journeys drive a headless MyGo Tester over the real desktop backend
// and service. They are not native-window E2E; native platform journeys remain
// separate in the native E2E suite.
func TestHeadlessRootSyncRunsRealServiceAndPersistsDeployedData(t *testing.T) {
	fixture, bus, desktopBackend := newSyncFixture(t)
	archive := fixture.WriteArchive("real-sync", "content.txt")
	fixture.InstallArchives(archive)
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	hookDir := prepareSyncHook(t, fixture.Env.Root)
	tester := newSyncTester(t, desktopBackend, bus)
	subscription := bus.Subscribe()
	defer subscription.Close()

	taskID, progress := startSyncAtBoundary(t, tester, subscription, *workspace.ActiveLibraryID, hookDir)
	openTaskCenterForSync(t, tester, taskID)
	if !tester.HasText("sync · sync_deploy") {
		t.Fatalf("Task Center did not display deployment progress: %q", tester.Texts())
	}
	releaseSyncHook(t, hookDir)
	remaining, result := waitForSyncResult(t, tester, subscription, taskID, *workspace.ActiveLibraryID)
	progress = append(progress, remaining...)
	fixture.App.Library.Wait()
	assertProgressIdentityAndOrder(t, progress, taskID, *workspace.ActiveLibraryID)
	terminal := progress[len(progress)-1]
	if result.Status != models.SyncSuccess || terminal.Stage != models.TaskStageTaskCompleted {
		t.Fatalf("real sync outcome workspace=%q progress=%q", result.Status, terminal.Stage)
	}
	if err := waitForTaskHistory(t, tester, taskID, "success"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Completed") {
		t.Fatalf("Task Center did not display successful history: %q", tester.Texts())
	}
	deployed := filepath.Join(fixture.Env.GameRoot, "SPT", "user", "mods", "real-sync", "content.txt")
	contents, err := os.ReadFile(deployed)
	if err != nil || string(contents) != "test archive" {
		t.Fatalf("deployed file = %q, %v", contents, err)
	}
}

func TestHeadlessTaskCenterCancelsRealSyncAtDeploymentBoundary(t *testing.T) {
	fixture, bus, desktopBackend := newSyncFixture(t)
	archive := fixture.WriteArchive("cancel-sync", "content.txt")
	fixture.InstallArchives(archive)
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	hookDir := prepareSyncHook(t, fixture.Env.Root)
	tester := newSyncTester(t, desktopBackend, bus)
	subscription := bus.Subscribe()
	defer subscription.Close()

	taskID, progress := startSyncAtBoundary(t, tester, subscription, *workspace.ActiveLibraryID, hookDir)
	openTaskCenterForSync(t, tester, taskID)
	if !tester.HasText("sync · sync_deploy") {
		t.Fatalf("Task Center did not display deployment progress: %q", tester.Texts())
	}
	if err := tester.Click("Cancel " + taskID); err != nil {
		t.Fatal(err)
	}
	if !waitForHookMarker(t, filepath.Join(hookDir, "cancelled"), 5*time.Second) {
		t.Fatal("UI cancellation did not cancel the service context")
	}
	// Cleanup always releases the service boundary, including on assertion or
	// timeout failures, before the fixture waits for its service goroutines.
	releaseSyncHook(t, hookDir)
	remaining, result := waitForSyncResult(t, tester, subscription, taskID, *workspace.ActiveLibraryID)
	progress = append(progress, remaining...)
	fixture.App.Library.Wait()
	assertProgressIdentityAndOrder(t, progress, taskID, *workspace.ActiveLibraryID)
	terminal := progress[len(progress)-1]
	if result.Status != models.SyncCancelled || terminal.Stage != models.TaskStageTaskCancelled {
		t.Fatalf("real sync outcome workspace=%q progress=%q", result.Status, terminal.Stage)
	}
	if err := waitForTaskHistory(t, tester, taskID, "cancelled"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Cancelled") {
		t.Fatalf("Task Center did not display cancelled history: %q", tester.Texts())
	}
	deployed := filepath.Join(fixture.Env.GameRoot, "SPT", "user", "mods", "cancel-sync", "content.txt")
	if _, err := os.Lstat(deployed); !os.IsNotExist(err) {
		t.Fatalf("cancelled pre-publication sync left deployed content (stat error %v)", err)
	}
	cancelledToken := assertCancelledSyncRecoveryState(t, fixture, *workspace.ActiveLibraryID)

	// Reopen the real backend from the same disposable config. The next real
	// service Sync must recover the persisted cancellation intent before planning
	// and deploying the library again.
	fixture.Reload()
	if err := fixture.App.Library.WaitForInitialLoad(); err != nil {
		t.Fatalf("wait for reopened library load: %v", err)
	}
	retryBackend := uiapp.NewDesktopBackend(fixture.App, bus)
	retryTester := newSyncTester(t, retryBackend, bus)
	retrySubscription := bus.Subscribe()
	defer retrySubscription.Close()
	retryTaskID := "recovery-retry"
	if _, err := fixture.App.SyncMods(models.SyncModsInput{TaskID: retryTaskID, LibraryID: *workspace.ActiveLibraryID}); err != nil {
		t.Fatalf("start real Sync after reopening canceled fixture: %v", err)
	}
	retryProgress, retryResult := waitForSyncResult(t, retryTester, retrySubscription, retryTaskID, *workspace.ActiveLibraryID)
	fixture.App.Library.Wait()
	assertProgressIdentityAndOrder(t, retryProgress, retryTaskID, *workspace.ActiveLibraryID)
	if retryResult.Status != models.SyncSuccess || retryProgress[len(retryProgress)-1].Stage != models.TaskStageTaskCompleted {
		t.Fatalf("reopened real Sync outcome workspace=%q progress=%q", retryResult.Status, retryProgress[len(retryProgress)-1].Stage)
	}
	assertRecoveredSyncIntent(t, fixture, *workspace.ActiveLibraryID, cancelledToken)
	deployedAfterRecovery := filepath.Join(fixture.Env.GameRoot, "SPT", "user", "mods", "cancel-sync", "content.txt")
	if contents, err := os.ReadFile(deployedAfterRecovery); err != nil || string(contents) != "test archive" {
		t.Fatalf("post-recovery deployed content = %q, %v", contents, err)
	}
}

func newSyncFixture(t *testing.T) (*testkit.Fixture, *uiapp.EventBus, uiapp.Backend) {
	t.Helper()
	bus := uiapp.NewEventBus()
	var desktopBackend uiapp.Backend
	fixture := testkit.NewFixtureWithAppSetup(t, func(fixture *testkit.Fixture) func() {
		desktopBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return observeEventBus(t, bus, fixture.Events)
	})
	return fixture, bus, desktopBackend
}

func assertCancelledSyncRecoveryState(t *testing.T, fixture *testkit.Fixture, libraryID string) string {
	t.Helper()
	workspace := fixture.Workspace()
	var libraryRoot string
	for _, entry := range workspace.Libraries {
		if entry.Summary != nil && entry.Summary.ID == libraryID {
			libraryRoot = entry.Summary.LibraryRoot
			break
		}
	}
	if libraryRoot == "" {
		t.Fatalf("active library %q is missing from workspace %+v", libraryID, workspace.Libraries)
	}
	var manifest struct {
		IsDirty bool `toml:"isDirty"`
	}
	if _, err := toml.DecodeFile(filepath.Join(libraryRoot, "manifest.toml"), &manifest); err != nil {
		t.Fatalf("read canceled sync manifest: %v", err)
	}
	if !manifest.IsDirty {
		t.Fatal("canceled sync did not preserve the dirty manifest for recovery")
	}
	intent := deployment.Layout{LibraryRoot: libraryRoot}.Paths().SyncIntent
	var journal struct {
		Records []struct {
			Token     string `toml:"token"`
			Completed bool   `toml:"completed"`
			Targets   []struct {
				Path string `toml:"path"`
			} `toml:"targets"`
		} `toml:"records"`
	}
	if _, err := toml.DecodeFile(intent, &journal); err != nil {
		t.Fatalf("read canceled sync intent %q: %v", intent, err)
	}
	if len(journal.Records) == 0 {
		t.Fatalf("canceled pre-publication sync left no recovery records in %q", intent)
	}
	foundCanceledTarget := false
	cancelledToken := ""
	for _, record := range journal.Records {
		if record.Token == "" || record.Completed {
			t.Fatalf("canceled sync recovery record is not an open operation: %+v", record)
		}
		if len(record.Targets) == 0 {
			t.Fatalf("canceled sync recovery record has no planned targets: %+v", record)
		}
		for _, target := range record.Targets {
			if strings.Contains(filepath.ToSlash(target.Path), "/cancel-sync/") {
				foundCanceledTarget = true
				cancelledToken = record.Token
			}
		}
	}
	if !foundCanceledTarget {
		t.Fatalf("canceled sync intent does not describe the canceled mod target: %+v", journal.Records)
	}
	return cancelledToken
}

func assertRecoveredSyncIntent(t *testing.T, fixture *testkit.Fixture, libraryID, token string) {
	t.Helper()
	workspace := fixture.Workspace()
	var libraryRoot string
	for _, entry := range workspace.Libraries {
		if entry.Summary != nil && entry.Summary.ID == libraryID {
			libraryRoot = entry.Summary.LibraryRoot
			break
		}
	}
	if libraryRoot == "" {
		t.Fatalf("active library %q is missing after recovery", libraryID)
	}
	var journal struct {
		Records []struct {
			Token     string `toml:"token"`
			Completed bool   `toml:"completed"`
		} `toml:"records"`
	}
	intent := deployment.Layout{LibraryRoot: libraryRoot}.Paths().SyncIntent
	if _, err := toml.DecodeFile(intent, &journal); err != nil {
		t.Fatalf("read recovered Sync intent %q: %v", intent, err)
	}
	for _, record := range journal.Records {
		if record.Token == token && record.Completed {
			return
		}
	}
	t.Fatalf("reopening and retrying Sync did not complete canceled intent %q: %+v", token, journal.Records)
}

func observeEventBus(t *testing.T, bus *uiapp.EventBus, recorder *testkit.Recorder) func() {
	t.Helper()
	return bus.Observe(func(event uiapp.Event) {
		testkit.RecordBusEvent(recorder, event.Kind, event.Sequence, event.Data, func(err error) {
			t.Errorf("%v", err)
		})
	})
}

func prepareSyncHook(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, "sync-hook")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pause-at"), []byte("pre-publication"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(syncHookEnv, dir)
	// NewFixture registered its drain before this cleanup. LIFO cleanup creates
	// the release signal first, so a failed journey cannot strand its service.
	t.Cleanup(func() {
		if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0600); err != nil {
			t.Errorf("release sync boundary during cleanup: %v", err)
		}
	})
	return dir
}

func newSyncTester(t *testing.T, backend uiapp.Backend, bus *uiapp.EventBus) *ui.Tester {
	t.Helper()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	return tester
}

func startSyncAtBoundary(t *testing.T, tester *ui.Tester, subscription *uiapp.EventSubscription, libraryID, hookDir string) (string, []models.TaskProgressEvent) {
	t.Helper()
	if err := tester.Click("Sync"); err != nil {
		t.Fatal(err)
	}
	var taskID string
	var progress []models.TaskProgressEvent
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		tester.Frame()
		select {
		case event := <-subscription.Events():
			if event.Kind != uiapp.EventProgress {
				continue
			}
			var value models.TaskProgressEvent
			if err := json.Unmarshal(event.Data, &value); err != nil {
				t.Fatal(err)
			}
			if value.LibraryID != libraryID || value.Operation != models.TaskOperationSync {
				t.Fatalf("sync progress identity = task %q library %q operation %q", value.TaskID, value.LibraryID, value.Operation)
			}
			if taskID == "" {
				taskID = value.TaskID
			} else if value.TaskID != taskID {
				t.Fatalf("sync task changed from %q to %q", taskID, value.TaskID)
			}
			progress = append(progress, value)
			if value.Stage == models.TaskStageSyncDeploy {
				if !waitForHookMarker(t, filepath.Join(hookDir, "reached"), 5*time.Second) {
					t.Fatal("real sync did not reach the controlled pre-publication boundary")
				}
				return taskID, progress
			}
		case <-deadline.C:
			_, hookErr := os.Stat(filepath.Join(hookDir, "reached"))
			route := "no root task was admitted"
			if installedTaskCenter.ActiveCount() > 0 {
				route = "root admitted a task, but no progress event reached the EventBus"
			}
			t.Fatalf("real sync did not reach deployment: %s; hook reached=%v; progress=%+v", route, hookErr == nil, progress)
		default:
			runtime.Gosched()
		}
	}
}

func openTaskCenterForSync(t *testing.T, tester *ui.Tester, taskID string) {
	t.Helper()
	if err := tester.Click("Tasks"); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "Cancel "+taskID)
}

func waitForSyncResult(t *testing.T, tester *ui.Tester, subscription *uiapp.EventSubscription, taskID, libraryID string) ([]models.TaskProgressEvent, models.WorkspaceEvent) {
	t.Helper()
	var progress []models.TaskProgressEvent
	var terminal *models.TaskProgressEvent
	var result *models.WorkspaceEvent
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for terminal == nil || result == nil {
		tester.Frame()
		select {
		case event := <-subscription.Events():
			switch event.Kind {
			case uiapp.EventProgress:
				var value models.TaskProgressEvent
				if err := json.Unmarshal(event.Data, &value); err != nil {
					t.Fatal(err)
				}
				if value.TaskID != taskID || value.LibraryID != libraryID || value.Operation != models.TaskOperationSync {
					t.Fatalf("terminal progress identity mismatch: %+v", value)
				}
				progress = append(progress, value)
				if value.Stage == models.TaskStageTaskCompleted || value.Stage == models.TaskStageTaskCancelled || value.Stage == models.TaskStageTaskFailed {
					terminal = &value
				}
			case uiapp.EventWorkspace:
				var value models.WorkspaceEvent
				if err := json.Unmarshal(event.Data, &value); err != nil {
					t.Fatal(err)
				}
				if value.Type == models.WorkspaceEventSyncCompleted && value.TaskID == taskID {
					if value.LibraryID != libraryID {
						t.Fatalf("sync result library = %q, want %q", value.LibraryID, libraryID)
					}
					result = &value
				}
			}
		case <-deadline.C:
			t.Fatalf("sync did not emit terminal progress and result (progress=%+v result=%+v)", terminal, result)
		default:
			runtime.Gosched()
		}
	}
	return progress, *result
}

func assertProgressIdentityAndOrder(t *testing.T, events []models.TaskProgressEvent, taskID, libraryID string) {
	t.Helper()
	if len(events) < 3 {
		t.Fatalf("real sync progress stages = %+v, want started, deploy and terminal", events)
	}
	var previous uint32
	for _, event := range events {
		if event.TaskID != taskID || event.LibraryID != libraryID || event.Operation != models.TaskOperationSync {
			t.Fatalf("progress identity mismatch: %+v", event)
		}
		if event.Sequence <= previous {
			t.Fatalf("progress sequence is not increasing: %+v", events)
		}
		previous = event.Sequence
	}
	if events[0].Stage != models.TaskStageTaskStarted {
		t.Fatalf("first progress stage = %q, want started", events[0].Stage)
	}
	seenDeploy := false
	for _, event := range events {
		seenDeploy = seenDeploy || event.Stage == models.TaskStageSyncDeploy
	}
	if !seenDeploy {
		t.Fatalf("progress omitted deployment stage: %+v", events)
	}
}

func waitForTaskHistory(t *testing.T, tester *ui.Tester, taskID, status string) error {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		for _, entry := range installedTaskCenter.History() {
			if entry.TaskID == taskID {
				if entry.Status != status {
					return fmt.Errorf("Task Center history status = %q, want %q", entry.Status, status)
				}
				return nil
			}
		}
		tester.Frame()
		select {
		case <-deadline.C:
			return fmt.Errorf("Task Center did not record terminal task %s: %+v", taskID, installedTaskCenter.History())
		default:
			runtime.Gosched()
		}
	}
}

func releaseSyncHook(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
}

func waitForHookMarker(t *testing.T, path string, timeout time.Duration) bool {
	t.Helper()
	deadline := time.NewTimer(timeout)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer deadline.Stop()
	defer ticker.Stop()
	for {
		if _, err := os.Stat(path); err == nil {
			return true
		} else if !os.IsNotExist(err) {
			t.Fatalf("read sync hook marker %q: %v", path, err)
		}
		select {
		case <-deadline.C:
			return false
		case <-ticker.C:
		}
	}
}
