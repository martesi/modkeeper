//go:build !js

// These tests isolate root command admission with a controlled fake executor.
// They are component coverage, not end-to-end service coverage; real Sync and
// cancellation behavior is exercised in root_sync_service_journey_test.go.
package uiapp_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const rootSyncJourneyRootEnv = "MODKEEPER_NATIVE_ROOT_SYNC_ROOT"
const rootSyncJourneyNonceEnv = "MODKEEPER_NATIVE_ROOT_SYNC_NONCE"
const rootSyncJourneyModeEnv = "MODKEEPER_NATIVE_ROOT_SYNC_MODE"
const rootSyncJourneyMarkerEnv = "MODKEEPER_NATIVE_ROOT_SYNC_MARKER"

type syncSubmission struct {
	input models.SyncModsInput
}

// recordingSyncAdmissionBackend replaces only the external sync execution.
// Root command routing and task admission still use the production adapters.
type recordingSyncAdmissionBackend struct {
	uiapp.Backend
	serverEpoch string
	submissions chan syncSubmission
	release     chan struct{}
	releaseOnce sync.Once
	started     chan struct{}
	startedOnce sync.Once
	done        chan struct{}
	markerPath  string
	hang        bool
}

func (b *recordingSyncAdmissionBackend) SyncMods(input models.SyncModsInput) (*models.OperationAccepted, error) {
	b.startedOnce.Do(func() { close(b.started) })
	defer close(b.done)
	if b.markerPath != "" {
		if err := os.WriteFile(b.markerPath, []byte("sync reached simulated executor"), 0600); err != nil {
			return nil, err
		}
	}
	b.submissions <- syncSubmission{input: input}
	if b.hang {
		select {}
	}
	<-b.release
	return &models.OperationAccepted{
		Accepted: true, ExecutionID: "simulated-root-sync", ServerEpoch: b.serverEpoch,
		ClientAttemptID: input.ClientAttemptID,
	}, nil
}

func (b *recordingSyncAdmissionBackend) releaseSubmission() {
	b.releaseOnce.Do(func() { close(b.release) })
}

func (b *recordingSyncAdmissionBackend) waitForSubmissionExit(t *testing.T) {
	t.Helper()
	// This joins only the fake SyncMods call, not root UI or event goroutines.
	select {
	case <-b.started:
	case <-time.After(time.Second):
		return
	}
	select {
	case <-b.done:
	case <-time.After(5 * time.Second):
		t.Error("simulated Sync executor did not exit after release")
	}
}

func TestRootSyncCommandAdmitsAndPropagatesClientAttempt(t *testing.T) {
	root := os.Getenv(rootSyncJourneyRootEnv)
	if root == "" {
		root = t.TempDir()
		nonce := createRootSyncSandboxMarker(t, root)
		runRootSyncChild(t, root, nonce, "normal")
		return
	}
	validateRootSyncSandbox(t, root, os.Getenv(rootSyncJourneyNonceEnv))
	rootSyncCommandJourneyChild(t, root, os.Getenv(rootSyncJourneyModeEnv))
}

func TestRootSyncJourneyTimeoutStopsChildBeforeFixtureCleanup(t *testing.T) {
	root, err := os.MkdirTemp("", "modkeeper-root-sync-timeout-")
	if err != nil {
		t.Fatal(err)
	}
	childExited := true
	var cancel context.CancelFunc = func() {}
	var waitDone chan error
	var childCmd *exec.Cmd
	defer func() {
		cancel()
		if !childExited && waitDone != nil {
			timer := time.NewTimer(5 * time.Second)
			select {
			case <-waitDone:
				childExited = true
			case <-timer.C:
				t.Errorf("Sync child did not exit after cancellation; forcing process termination")
				if childCmd != nil && childCmd.Process != nil {
					_ = childCmd.Process.Kill()
				}
				forceTimer := time.NewTimer(5 * time.Second)
				select {
				case <-waitDone:
					childExited = true
				case <-forceTimer.C:
					t.Errorf("could not reap timed-out Sync child; retaining fixture at %q", root)
				}
				forceTimer.Stop()
			}
			timer.Stop()
		}
		if childExited {
			if err := os.RemoveAll(root); err != nil {
				t.Errorf("remove root Sync fixture %q after child exit: %v", root, err)
			}
		}
	}()
	nonce := createRootSyncSandboxMarker(t, root)
	marker := filepath.Join(root, ".sync-executor-entered")
	ctx, stop := context.WithCancel(context.Background())
	cancel = stop
	cmd := rootSyncChildCommand(ctx, root, nonce, "hang", marker)
	childCmd = cmd
	if err := cmd.Start(); err != nil {
		t.Fatalf("start blocked Sync child: %v", err)
	}
	childExited = false
	waitDone = make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()
	deadline := time.NewTimer(15 * time.Second)
	tick := time.NewTicker(10 * time.Millisecond)
	defer deadline.Stop()
	defer tick.Stop()
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case err := <-waitDone:
			childExited = true
			t.Fatalf("blocked child exited before simulated Sync was reached: %v", err)
		case <-deadline.C:
			t.Fatal("blocked child did not reach the simulated Sync executor")
		case <-tick.C:
		}
	}
	// The timer models the parent journey deadline only after the fake executor
	// confirms that the child is blocked inside the external boundary.
	time.AfterFunc(200*time.Millisecond, cancel)
	select {
	case err := <-waitDone:
		childExited = true
		if err == nil {
			t.Fatal("blocked Sync child exited successfully after the parent deadline")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("parent timeout did not terminate the blocked Sync child")
	}
	if ctx.Err() != context.Canceled {
		t.Fatalf("parent timeout context error = %v, want canceled", ctx.Err())
	}
}

func createRootSyncSandboxMarker(t *testing.T, root string) string {
	t.Helper()
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(proof)
	if err := os.WriteFile(filepath.Join(root, ".native-root-sync-sandbox"), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	return nonce
}

func validateRootSyncSandbox(t *testing.T, root, nonce string) {
	t.Helper()
	if !filepath.IsAbs(root) {
		t.Fatalf("root Sync child root must be absolute, got %q", root)
	}
	marker, err := os.ReadFile(filepath.Join(root, ".native-root-sync-sandbox"))
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("root Sync child has no parent-created disposable fixture proof at %q: %v", root, err)
	}
}

func runRootSyncChild(t *testing.T, root, nonce, mode string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := rootSyncChildCommand(ctx, root, nonce, mode, "")
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded root Sync child exceeded its 60 second limit: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("root Sync child failed: %v\n%s", err, output)
	}
}

func rootSyncChildCommand(ctx context.Context, root, nonce, mode, marker string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRootSyncCommandAdmitsAndPropagatesClientAttempt$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key == rootSyncJourneyRootEnv || key == rootSyncJourneyNonceEnv || key == rootSyncJourneyModeEnv || key == rootSyncJourneyMarkerEnv {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env,
		rootSyncJourneyRootEnv+"="+root,
		rootSyncJourneyNonceEnv+"="+nonce,
		rootSyncJourneyModeEnv+"="+mode,
		rootSyncJourneyMarkerEnv+"="+marker,
	)
	return cmd
}

func rootSyncCommandJourneyChild(t *testing.T, root, mode string) {
	fixture := testkit.NewFixtureAt(t, filepath.Join(root, "fixture"))
	workspace := fixture.Workspace()
	libraryID := *workspace.ActiveLibraryID
	bus := uiapp.NewEventBus()
	backend := &recordingSyncAdmissionBackend{
		Backend: uiapp.NewDesktopBackend(fixture.App, bus), serverEpoch: workspace.ServerEpoch,
		submissions: make(chan syncSubmission, 1), release: make(chan struct{}),
		started: make(chan struct{}), done: make(chan struct{}),
		markerPath: os.Getenv(rootSyncJourneyMarkerEnv), hang: mode == "hang",
	}
	t.Cleanup(func() {
		backend.releaseSubmission()
		backend.waitForSubmissionExit(t)
	})
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("Sync")
	tester.Key(0, ui.KeyEnter)
	if mode == "hang" {
		select {
		case <-backend.started:
		case <-time.After(15 * time.Second):
			t.Fatal("Sync command did not reach the simulated external executor")
		}
		select {}
	}

	rootSyncCommandAdmitsAndPropagatesClientAttemptBody(t, tester, bus, backend, workspace.ServerEpoch, libraryID)
}

func rootSyncCommandAdmitsAndPropagatesClientAttemptBody(t *testing.T, tester *ui.Tester, bus *uiapp.EventBus, backend *recordingSyncAdmissionBackend, serverEpoch, libraryID string) {
	t.Helper()

	var submitted syncSubmission
	select {
	case submitted = <-backend.submissions:
	case <-time.After(5 * time.Second):
		t.Fatal("root Sync palette command did not reach the backend adapter")
	}
	if submitted.input.TaskID == "" || submitted.input.LibraryID != libraryID || submitted.input.ClientAttemptID == "" {
		t.Fatalf("root Sync command submitted incomplete identity: %+v", submitted.input)
	}
	var admitted uiapp.TaskAttempt
	for _, attempt := range bus.SessionState().TaskAttempts() {
		if attempt.TaskID == submitted.input.TaskID {
			admitted = attempt
			break
		}
	}
	if admitted.ClientAttemptID == "" || admitted.ClientAttemptID != submitted.input.ClientAttemptID || admitted.ExecutionID != "" {
		t.Fatalf("root Sync attempt was not admitted before dispatch: state=%+v submission=%+v", admitted, submitted.input)
	}
	backend.releaseSubmission()
	deadline := time.Now().Add(5 * time.Second)
	for admitted.ExecutionID != "simulated-root-sync" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		for _, attempt := range bus.SessionState().TaskAttempts() {
			if attempt.ClientAttemptID == submitted.input.ClientAttemptID {
				admitted = attempt
				break
			}
		}
	}
	if admitted.ExecutionID != "simulated-root-sync" {
		t.Fatalf("root Sync did not adopt simulated receipt: %+v", admitted)
	}
	if err := tester.Click("Tasks"); err != nil {
		t.Fatal(err)
	}
	backend.waitForSubmissionExit(t)
	if err := bus.PublishProgress(models.TaskProgressEvent{
		TaskID: submitted.input.TaskID, LibraryID: submitted.input.LibraryID,
		ExecutionID: admitted.ExecutionID, ServerEpoch: serverEpoch,
		ClientAttemptID: submitted.input.ClientAttemptID, Operation: models.TaskOperationSync,
		Sequence: 1, Kind: models.TaskProgressProgress, Stage: models.TaskStageSyncDeploy,
		Percent: floatPointer(42),
	}); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "sync · sync_deploy")
	progress, found := tester.AccessByRole(ui.RoleProgress, "Working")
	if !found || progress.Min != 0 || progress.Max != 1 || progress.Now != 0.42 {
		t.Fatalf("root Task Center progress = %+v, found=%v; want simulated 42%%", progress, found)
	}
	for _, attempt := range bus.SessionState().TaskAttempts() {
		if attempt.TaskID == submitted.input.TaskID {
			if attempt.ClientAttemptID != submitted.input.ClientAttemptID || attempt.Percent == nil || *attempt.Percent != 42 {
				t.Fatalf("root progress event lost the admitted attempt: %+v", attempt)
			}
			return
		}
	}
	t.Fatalf("root Sync task %q disappeared after its simulated progress event", submitted.input.TaskID)
}

func floatPointer(value float64) *float64 { return &value }
