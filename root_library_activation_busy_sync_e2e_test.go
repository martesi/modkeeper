//go:build e2e && !server

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/deployment"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/spt"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	activationSelectionSyncHookEnv         = "MODKEEPER_E2E_SYNC_HOOK_DIR"
	activationSelectionBusyActivationLimit = 5 * time.Second
)

type activationSelectionBusyBackend struct {
	*activationSelectionBackend
	busyMu            sync.RWMutex
	busySyncLibraryID string
}

func (b *activationSelectionBusyBackend) ActivateLibrary(input models.ActivateLibraryInput) (*models.LibraryWorkspace, error) {
	b.busyMu.RLock()
	activeID := b.busySyncLibraryID
	b.busyMu.RUnlock()
	if activeID == "" {
		return b.activationSelectionBackend.ActivateLibrary(input)
	}
	err := validateActivationSelectionBusyActivationTarget(b.paths, input.LibraryID, activeID)
	var workspace *models.LibraryWorkspace
	if err == nil {
		workspace, err = b.Backend.ActivateLibrary(input)
	}
	b.results <- activationSelectionForwarded{input: input, workspace: workspace, err: err}
	return workspace, err
}

func (b *activationSelectionBusyBackend) setBusySyncLibrary(libraryID string) {
	b.busyMu.Lock()
	b.busySyncLibraryID = libraryID
	b.busyMu.Unlock()
}

func validateActivationSelectionBusyActivationTarget(paths activationSelectionPathSet, targetID, activeID string) error {
	activeRoot := paths.libraryRoots[activeID]
	if paths.fixtureRoot == "" || len(paths.paths) == 0 || activeRoot == "" || targetID == activeID || paths.libraryRoots[targetID] == "" {
		return fmt.Errorf("busy activation path set is incomplete or not a distinct disposable target")
	}
	if err := validateHiddenSelectionPaths(paths.fixtureRoot, paths.paths); err != nil {
		return err
	}
	activeRecoveryRootFound := false
	for _, root := range paths.recovery {
		if filepath.Clean(root) == filepath.Clean(activeRoot) {
			// The active library's recovery state belongs to the real Sync held at
			// the boundary. All other fixture roots must still be clean.
			activeRecoveryRootFound = true
			continue
		}
		if err := activationSelectionRecoveryClean(root); err != nil {
			return fmt.Errorf("recovery preflight for %q: %w", root, err)
		}
	}
	if !activeRecoveryRootFound {
		return fmt.Errorf("active Sync library %q has no confined recovery root", activeID)
	}
	return nil
}

func assertActivationSelectionBusyManageActivation(t *testing.T, sandboxRoot, nonce string, fixture *testkit.Fixture, tester *ui.Tester, backend *activationSelectionBackend, rootBackend *activationSelectionBusyBackend, completions <-chan activationSelectionCompletion, bus *uiapp.EventBus, activeID, alphaID, betaID string, baseline map[string]models.ModSummary) {
	t.Helper()
	hookDir := prepareActivationSelectionBusySyncHook(t, fixture.Env.Root)
	subscription := bus.Subscribe()
	defer subscription.Close()

	if err := validateActivationSelectionBusySyncPreflight(sandboxRoot, nonce, fixture.Env.Root, backend.paths, fixture.Workspace(), activeID, betaID, alphaID, betaID); err != nil {
		t.Fatalf("confined clean Alpha/Beta preflight before real Sync admission: %v", err)
	}
	taskID, progress := startActivationSelectionSyncAtBoundary(t, tester, subscription, bus, activeID, hookDir)
	assertActivationSelectionSyncAttempt(t, bus.SessionState(), taskID, activeID, false)
	if _, err := os.Lstat(filepath.Join(hookDir, "release")); !os.IsNotExist(err) {
		t.Fatalf("real Sync boundary was released before the activation attempt: %v", err)
	}
	busyDeadline := time.Now().Add(activationSelectionBusyActivationLimit)

	if err := tester.Click("Manage Library"); err != nil {
		t.Fatalf("open Manage during real Sync: %v; UI=%q", err, tester.Texts())
	}
	if err := tester.Click("Beta"); err != nil {
		t.Fatalf("select Beta during real Sync: %v; UI=%q", err, tester.Texts())
	}
	activate, found := tester.AccessByRole(ui.RoleButton, "Switch to this library")
	if !found || activate.Disabled {
		t.Fatalf("Beta activation control while Alpha Sync is active = %+v found=%t; want enabled to report backend busy", activate, found)
	}
	rootBackend.setBusySyncLibrary(activeID)
	defer rootBackend.setBusySyncLibrary("")
	if err := tester.Click("Switch to this library"); err != nil {
		t.Fatalf("attempt Beta activation during real Sync: %v; UI=%q", err, tester.Texts())
	}

	forwarded := awaitActivationSelectionBusyForward(t, backend.results, betaID, busyDeadline)
	var coded *models.Error
	if !errors.As(forwarded.err, &coded) || coded.Code != models.LibraryBusy {
		t.Fatalf("real backend activation error = %v; want LibraryBusy", forwarded.err)
	}
	if completionErr := awaitActivationSelectionBusyCompletion(t, completions, busyDeadline); !errors.As(completionErr, &coded) || coded.Code != models.LibraryBusy {
		t.Fatalf("Manage activation completion error = %v; want the real LibraryBusy error", completionErr)
	}
	waitForActivationSelectionBusyFeedback(t, tester, busyDeadline)
	if !tester.HasText(locales.ErrorLibraryBusy()) {
		t.Fatalf("Manage did not show actionable busy feedback: %q", tester.Texts())
	}
	assertActivationSelectionSession(t, bus, activeID, alphaID, betaID, baseline)
	assertActivationSelectionSyncAttempt(t, bus.SessionState(), taskID, activeID, false)

	if err := tester.Click("Close manage library"); err != nil {
		t.Fatal(err)
	}
	releaseActivationSelectionBusySyncHook(t, hookDir)
	remaining, result := waitForActivationSelectionSyncResult(t, tester, subscription, taskID, activeID)
	progress = append(progress, remaining...)
	fixture.App.Library.Wait()
	assertActivationSelectionSyncProgress(t, progress, taskID, activeID)
	if result.Status != models.SyncSuccess {
		t.Fatalf("real Sync outcome after releasing busy boundary = %q; want success", result.Status)
	}
	rules, err := spt.Discover(fixture.Env.GameRoot)
	if err != nil {
		t.Fatalf("discover Alpha game layout after real Sync: %v", err)
	}
	if err := deployment.VerifyOwnership(deployment.Layout{LibraryRoot: backend.paths.libraryRoots[activeID], GameRoot: fixture.Env.GameRoot, Rules: rules}); err != nil {
		t.Fatalf("real Sync did not retain ownership of its deployed artifacts: %v", err)
	}
	verifyActivationSelectionAlphaDeployment(t, fixture.Env.Root, backend.paths.libraryRoots[activeID])
	assertActivationSelectionSyncAttempt(t, bus.SessionState(), taskID, activeID, true)
	assertActivationSelectionWorkspace(t, fixture.Workspace(), activeID, alphaID, betaID, baseline)
	assertActivationSelectionSession(t, bus, activeID, alphaID, betaID, baseline)
}

func prepareActivationSelectionBusySyncHook(t *testing.T, fixtureRoot string) string {
	t.Helper()
	dir := filepath.Join(fixtureRoot, "sync-hook")
	if err := requireHiddenSelectionPathWithin(fixtureRoot, dir); err != nil {
		t.Fatalf("Sync hook path must stay inside the disposable fixture: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(dir); err != nil {
		t.Fatalf("Sync hook path must be fresh: %v", err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatalf("create disposable Sync hook directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pause-at"), []byte("pre-publication"), 0600); err != nil {
		t.Fatalf("configure disposable Sync boundary: %v", err)
	}
	t.Setenv(activationSelectionSyncHookEnv, dir)
	// Fixture cleanup drains service tasks. LIFO cleanup releases this boundary first.
	t.Cleanup(func() { releaseActivationSelectionBusySyncHook(t, dir) })
	return dir
}

func releaseActivationSelectionBusySyncHook(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0600); err != nil {
		t.Errorf("release held disposable Sync boundary: %v", err)
	}
}

func startActivationSelectionSyncAtBoundary(t *testing.T, tester *ui.Tester, subscription *uiapp.EventSubscription, bus *uiapp.EventBus, libraryID, hookDir string) (string, []models.TaskProgressEvent) {
	t.Helper()
	if err := tester.Click("Sync"); err != nil {
		t.Fatalf("start real Sync for busy activation journey: %v; UI=%q", err, tester.Texts())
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
				t.Fatalf("held Sync identity = task %q library %q operation %q", value.TaskID, value.LibraryID, value.Operation)
			}
			if taskID == "" {
				taskID = value.TaskID
			} else if value.TaskID != taskID {
				t.Fatalf("held Sync task changed from %q to %q", taskID, value.TaskID)
			}
			progress = append(progress, value)
			if value.Stage == models.TaskStageSyncDeploy {
				if !waitForActivationSelectionSyncHook(t, filepath.Join(hookDir, "reached"), 5*time.Second) {
					t.Fatal("real Sync did not reach its controlled pre-publication boundary")
				}
				return taskID, progress
			}
		case <-deadline.C:
			_, hookErr := os.Stat(filepath.Join(hookDir, "reached"))
			t.Fatalf(
				"real Sync did not reach deployment progress; hook reached=%t (stat=%v); root task attempts=%+v; events=%+v",
				hookErr == nil, hookErr, bus.SessionState().TaskAttempts(), progress,
			)
		default:
			runtime.Gosched()
		}
	}
}

func waitForActivationSelectionSyncHook(t *testing.T, path string, timeout time.Duration) bool {
	t.Helper()
	deadline := time.NewTimer(timeout)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer deadline.Stop()
	defer ticker.Stop()
	for {
		if _, err := os.Stat(path); err == nil {
			return true
		} else if !os.IsNotExist(err) {
			t.Fatalf("read real Sync boundary marker %q: %v", path, err)
		}
		select {
		case <-deadline.C:
			return false
		case <-ticker.C:
		}
	}
}

func assertActivationSelectionSyncAttempt(t *testing.T, state *uiapp.SessionState, taskID, libraryID string, completed bool) {
	t.Helper()
	for _, attempt := range state.TaskAttempts() {
		if attempt.TaskID == taskID {
			if attempt.LibraryID != libraryID || attempt.Operation != models.TaskOperationSync || attempt.Completed != completed || attempt.Unknown || attempt.ClientAttemptID == "" {
				t.Fatalf("owned Sync task state = %+v; want library=%q operation=sync completed=%t", attempt, libraryID, completed)
			}
			return
		}
	}
	t.Fatalf("root session does not own Sync task %q", taskID)
}

func awaitActivationSelectionBusyForward(t *testing.T, results <-chan activationSelectionForwarded, wantID string, deadline time.Time) activationSelectionForwarded {
	t.Helper()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case result := <-results:
		if result.input.LibraryID != wantID {
			t.Fatalf("forwarded busy activation ID = %q, want %q", result.input.LibraryID, wantID)
		}
		return result
	case <-timer.C:
		t.Fatalf("timed out waiting for real busy ActivateLibrary(%q)", wantID)
		return activationSelectionForwarded{}
	}
}

func awaitActivationSelectionBusyCompletion(t *testing.T, completions <-chan activationSelectionCompletion, deadline time.Time) error {
	t.Helper()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case completion := <-completions:
		if completion.operation != activationSelectionOperation {
			return fmt.Errorf("operation=%q, want %q", completion.operation, activationSelectionOperation)
		}
		return completion.err
	case <-timer.C:
		return fmt.Errorf("timed out waiting for busy Manage activation completion")
	}
}

func waitForActivationSelectionBusyFeedback(t *testing.T, tester *ui.Tester, deadline time.Time) {
	t.Helper()
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText(locales.ErrorLibraryBusy()) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("Manage did not show real LibraryBusy feedback: %q", tester.Texts())
}

func waitForActivationSelectionSyncResult(t *testing.T, tester *ui.Tester, subscription *uiapp.EventSubscription, taskID, libraryID string) ([]models.TaskProgressEvent, models.WorkspaceEvent) {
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
					t.Fatalf("real Sync progress identity mismatch: %+v", value)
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
						t.Fatalf("real Sync result library = %q, want %q", value.LibraryID, libraryID)
					}
					result = &value
				}
			}
		case <-deadline.C:
			t.Fatalf("released real Sync did not emit terminal progress and result: progress=%+v result=%+v", terminal, result)
		default:
			runtime.Gosched()
		}
	}
	return progress, *result
}

func assertActivationSelectionSyncProgress(t *testing.T, events []models.TaskProgressEvent, taskID, libraryID string) {
	t.Helper()
	if len(events) < 3 {
		t.Fatalf("real Sync progress = %+v; want start, deploy and completion", events)
	}
	var previous uint32
	seenDeploy, seenComplete := false, false
	for _, event := range events {
		if event.TaskID != taskID || event.LibraryID != libraryID || event.Operation != models.TaskOperationSync || event.Sequence <= previous {
			t.Fatalf("real Sync progress identity/order mismatch: %+v", events)
		}
		previous = event.Sequence
		seenDeploy = seenDeploy || event.Stage == models.TaskStageSyncDeploy
		seenComplete = seenComplete || event.Stage == models.TaskStageTaskCompleted
	}
	if events[0].Stage != models.TaskStageTaskStarted || !seenDeploy || !seenComplete {
		t.Fatalf("real Sync progress stages = %+v; want started, deploy and completed", events)
	}
}
