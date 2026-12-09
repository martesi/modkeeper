package screens

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/logic"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestTaskCenterEventLifecycle(t *testing.T) {
	bus := uiapp.NewEventBus()
	center, err := NewTaskCenter(bus, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	center.Register("task-1", "library-1", models.TaskOperationSync)
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "task-1", LibraryID: "library-1", Operation: models.TaskOperationSync, Sequence: 1, Kind: models.TaskProgressStarted, Stage: models.TaskStageSyncPlan}); err != nil {
		t.Fatal(err)
	}
	center.ProcessPending()
	tester := ui.NewTester(center.View, 700, 600)
	if !tester.HasText("sync") {
		t.Fatalf("active task missing: %q", tester.Texts())
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "task-1", LibraryID: "library-1", Operation: models.TaskOperationSync, Sequence: 3, Kind: models.TaskProgressProgress, Stage: models.TaskStageSyncDeploy}); err != nil {
		t.Fatal(err)
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "task-1", LibraryID: "library-1", Operation: models.TaskOperationSync, Sequence: 3, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "task-1", LibraryID: "library-1", Operation: models.TaskOperationSync, Sequence: 2, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "task-1", LibraryID: "library-1", Operation: models.TaskOperationSync, Sequence: 4, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	center.ProcessPending()
	if center.ActiveCount() != 0 {
		t.Fatalf("active count=%d", center.ActiveCount())
	}
	if len(center.History()) != 1 {
		t.Fatalf("history=%+v", center.History())
	}
	tester.Frame()
	if err := tester.Click("Dismiss Sync for library-1"); err != nil {
		t.Fatal(err)
	}
	if len(center.History()) != 0 {
		t.Fatal("dismiss did not remove the completed task")
	}
}

func TestTaskCenterRendersLiveWorkspaceFailureDetailsButPersistsSanitizedHistory(t *testing.T) {
	bus := uiapp.NewEventBus()
	store := NewDesktopTaskHistoryStore(t.TempDir())
	center, err := NewTaskCenter(bus, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	center.Register("partial-install", "library-1", models.TaskOperationInstall)
	event := models.WorkspaceEvent{
		Type:      models.WorkspaceEventModInstallCompleted,
		TaskID:    "partial-install",
		LibraryID: "library-1",
		Failures:  []models.ArchiveFailure{{ArchivePath: "/private/uploads/broken.zip", Error: models.Error{Code: "ParseError"}}},
		Workspace: models.LibraryWorkspace{ServerEpoch: "epoch-1", WorkspaceRevision: 1},
	}
	if err := bus.PublishWorkspace(event); err != nil {
		t.Fatal(err)
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "partial-install", LibraryID: "library-1", Operation: models.TaskOperationInstall, Sequence: 1, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskPartialFailure}); err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(center.View, 700, 600)
	if !tester.HasText("broken.zip") || !tester.HasText("ParseError") {
		t.Fatalf("live archive failure detail missing: %q", tester.Texts())
	}
	center.ProcessPending()
	if history := center.History(); len(history) != 1 || history[0].Status != "partial_failure" {
		t.Fatalf("partial outcome missing from history: %+v", history)
	}
	data, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "/private/uploads/broken.zip") || strings.Contains(string(data), "ParseError") {
		t.Fatalf("live failure details leaked into persisted history: %s", data)
	}
}

func TestTaskCenterRendersAndPersistsAllowlistedSyncCause(t *testing.T) {
	bus := uiapp.NewEventBus()
	store := NewDesktopTaskHistoryStore(t.TempDir())
	center, err := NewTaskCenter(bus, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	center.Register("failed-sync", "library-1", models.TaskOperationSync)
	if err := bus.PublishWorkspace(models.WorkspaceEvent{
		Type:      models.WorkspaceEventSyncCompleted,
		TaskID:    "failed-sync",
		LibraryID: "library-1",
		Status:    models.SyncFailure,
		Cause:     models.SyncCauseFinalPersistence,
		Workspace: models.LibraryWorkspace{ServerEpoch: "epoch-1", WorkspaceRevision: 1},
	}); err != nil {
		t.Fatal(err)
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "failed-sync", LibraryID: "library-1", Operation: models.TaskOperationSync, Sequence: 1, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskFailed}); err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(center.View, 700, 600)
	if !tester.HasText("Sync cause: final_persistence") {
		t.Fatalf("sync cause missing from live outcome: %q", tester.Texts())
	}
	if history := center.History(); len(history) != 1 || history[0].Cause != string(models.SyncCauseFinalPersistence) {
		t.Fatalf("allowlisted sync cause missing from history: %+v", history)
	}
	data, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"cause":"final_persistence"`) {
		t.Fatalf("safe sync cause was not persisted: %s", data)
	}
}

func TestTaskCenterUsesAcceptedTaskCancellationCapability(t *testing.T) {
	for _, tc := range []struct {
		name              string
		operation         models.TaskOperation
		progressOperation models.TaskOperation
		stage             models.TaskProgressStage
		label             string
		cancellable       bool
		wantCancel        bool
	}{
		{name: "forge install", operation: models.TaskOperationForgeInstall, progressOperation: models.TaskOperationForgeInstall, stage: models.TaskStageForgeDownload, label: "forge_install · forge_download"},
		{name: "sync", operation: models.TaskOperationSync, progressOperation: models.TaskOperationSync, stage: models.TaskStageSyncDeploy, label: "sync · sync_deploy", cancellable: true, wantCancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cancellable := tc.cancellable
			bus := uiapp.NewEventBus()
			state := bus.SessionState()
			attempt, err := state.BeginTask("task-1", "library-1", tc.operation)
			if err != nil {
				t.Fatal(err)
			}
			if !state.AdoptReceipt(attempt.ClientAttemptID, models.OperationAccepted{
				Accepted: true, ExecutionID: "execution-1", Cancellable: &cancellable,
			}) {
				t.Fatal("accepted task receipt was not adopted")
			}
			if err := bus.PublishProgress(models.TaskProgressEvent{
				TaskID: "task-1", LibraryID: "library-1", Operation: tc.progressOperation,
				ClientAttemptID: attempt.ClientAttemptID, Sequence: 1, Kind: models.TaskProgressStarted,
				Stage: tc.stage,
			}); err != nil {
				t.Fatal(err)
			}
			center, err := NewTaskCenter(bus, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			tester := ui.NewTester(center.View, 700, 600)
			if !tester.HasText(tc.label) {
				t.Fatalf("operation label was not preserved: %q", tester.Texts())
			}
			if got := tester.HasText("Cancel task-1"); got != tc.wantCancel {
				t.Fatalf("Cancel visible = %v, want %v; texts=%q", got, tc.wantCancel, tester.Texts())
			}
		})
	}
}

func TestCancellableTaskRequiresKnownBackendCapability(t *testing.T) {
	tests := []struct {
		name string
		task uiapp.TaskAttempt
		want bool
	}{
		{name: "cancellable", task: uiapp.TaskAttempt{CancellationKnown: true, Cancellable: true, Stage: models.TaskStageSyncDeploy}, want: true},
		{name: "non-cancellable", task: uiapp.TaskAttempt{CancellationKnown: true, Cancellable: false, Stage: models.TaskStageForgeDownload}},
		{name: "unknown is not cancellable", task: uiapp.TaskAttempt{Stage: models.TaskStageSyncDeploy}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := cancellableTask(tc.task); got != tc.want {
				t.Fatalf("cancellableTask(%+v) = %v, want %v", tc.task, got, tc.want)
			}
		})
	}
}

func TestTaskCenterProgressBeforeReceiptUsesAuthoritativeCapability(t *testing.T) {
	bus := uiapp.NewEventBus()
	attempt, err := bus.SessionState().BeginTask("early-progress", "library-1", models.TaskOperationSync)
	if err != nil {
		t.Fatal(err)
	}
	cancellable := true
	if err := bus.PublishProgress(models.TaskProgressEvent{
		TaskID: attempt.TaskID, LibraryID: attempt.LibraryID, Operation: models.TaskOperationSync,
		ClientAttemptID: attempt.ClientAttemptID, ExecutionID: "early-execution",
		Cancellable: &cancellable,
		Sequence:    1, Kind: models.TaskProgressStarted, Stage: models.TaskStageSyncDeploy,
	}); err != nil {
		t.Fatal(err)
	}
	center, err := NewTaskCenter(bus, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(center.View, 700, 600)
	if !tester.HasText("Cancel early-progress") {
		t.Fatal("authoritative progress capability was not available before its accepted receipt")
	}
	if !bus.SessionState().AdoptReceipt(attempt.ClientAttemptID, models.OperationAccepted{
		Accepted: true, ExecutionID: "early-execution",
	}) {
		t.Fatal("legacy accepted receipt was not adopted")
	}
	tester.Frame()
	if !tester.HasText("Cancel early-progress") {
		t.Fatalf("receipt without capability erased known progress capability: %q", tester.Texts())
	}
}

func TestTaskCenterUsesKnownProgressCapabilityAcrossClients(t *testing.T) {
	for _, tc := range []struct {
		name       string
		capability *bool
		operation  models.TaskOperation
		stage      models.TaskProgressStage
		wantCancel bool
	}{
		{name: "new backend capability", capability: ptr(true), operation: models.TaskOperationSync, stage: models.TaskStageSyncDeploy, wantCancel: true},
		{name: "legacy progress capability unknown", operation: models.TaskOperationSync, stage: models.TaskStageSyncDeploy},
		{name: "forge capability explicitly false", capability: ptr(false), operation: models.TaskOperationForgeInstall, stage: models.TaskStageForgeDownload},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus := uiapp.NewEventBus()
			if err := bus.PublishProgress(models.TaskProgressEvent{
				TaskID: "remote-task", LibraryID: "library-1", ClientAttemptID: "other-client-attempt",
				ExecutionID: "remote-execution", Operation: tc.operation,
				Cancellable: tc.capability, Sequence: 1, Kind: models.TaskProgressStarted,
				Stage: tc.stage,
			}); err != nil {
				t.Fatal(err)
			}
			center, err := NewTaskCenter(bus, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			tester := ui.NewTester(center.View, 700, 600)
			if got := tester.HasText("Cancel remote-task"); got != tc.wantCancel {
				t.Fatalf("cross-client Cancel visible = %v, want %v; texts=%q", got, tc.wantCancel, tester.Texts())
			}
		})
	}
}

func TestRejectedWorkspaceSnapshotResolvesRecoveryFence(t *testing.T) {
	bus := uiapp.NewEventBus()
	state := bus.SessionState()
	initial := state.BeginRecovery()
	if got := state.ApplyWorkspaceSnapshot(initial, models.LibraryWorkspace{ServerEpoch: "epoch-1", WorkspaceRevision: 1, ActiveLibraryID: stringPointer("library-a")}); got != uiapp.SnapshotApplied {
		t.Fatalf("initial snapshot result = %q", got)
	}
	center, err := NewTaskCenter(bus, nil, rejectedSnapshotBackend{})
	if err != nil {
		t.Fatal(err)
	}
	center.refreshWorkspace()
	if err := state.WithTaskDispatch(func() error { return nil }); err != nil {
		t.Fatalf("rejected snapshot left task admission fenced: %v", err)
	}
}

type rejectedSnapshotBackend struct{ uiapp.Backend }

func (rejectedSnapshotBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	return &models.LibraryCheckpoint{Epoch: "epoch-1", VersionedWorkspace: models.LibraryWorkspace{ServerEpoch: "epoch-1", WorkspaceRevision: 1, ActiveLibraryID: stringPointer("library-b")}}, nil
}

func TestTaskCenterRestoresProgressConsumedBeforeViewCreation(t *testing.T) {
	bus := uiapp.NewEventBus()
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "replayed", LibraryID: "library-1", Operation: models.TaskOperationSync, ClientAttemptID: "attempt-replayed", ExecutionID: "execution-replayed", Sequence: 1, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	center, err := NewTaskCenter(bus, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if center.ActiveCount() != 0 || len(center.History()) != 1 || center.History()[0].TaskID != "replayed" || center.History()[0].Status != "success" {
		t.Fatalf("session progress was not restored into task history: active=%d history=%+v", center.ActiveCount(), center.History())
	}
}

func TestTaskCenterRestoresFreshFixtureReplayByClientAttemptID(t *testing.T) {
	started := `{"taskId":"task-replayed","libraryId":"library-replay","executionId":"fixture-execution-1","admissionCursor":0,"serverEpoch":"fixture-epoch","clientAttemptId":"attempt-replay","operation":"sync","sequence":1,"kind":"started","stage":"sync_plan","percent":null,"log":null}`
	progress := `{"taskId":"task-replayed","libraryId":"library-replay","executionId":"fixture-execution-1","admissionCursor":0,"serverEpoch":"fixture-epoch","clientAttemptId":"attempt-replay","operation":"sync","sequence":2,"kind":"progress","stage":"sync_deploy","percent":42,"log":null}`
	cancelled := `{"taskId":"task-replayed","libraryId":"library-replay","executionId":"fixture-execution-1","admissionCursor":0,"serverEpoch":"fixture-epoch","clientAttemptId":"attempt-replay","operation":"sync","sequence":3,"kind":"completed","stage":"task_cancelled","percent":42,"log":null}`

	for _, tc := range []struct {
		name          string
		replay        []string
		active        int
		historyStatus string
	}{
		{name: "progress replay", replay: []string{started, progress}, active: 1},
		{name: "cancelled replay", replay: []string{started, progress, cancelled}, historyStatus: "cancelled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus := uiapp.NewEventBus()
			for _, encoded := range tc.replay {
				var event models.TaskProgressEvent
				if err := json.Unmarshal([]byte(encoded), &event); err != nil {
					t.Fatal(err)
				}
				if err := bus.PublishProgress(event); err != nil {
					t.Fatal(err)
				}
			}

			center, err := NewTaskCenter(bus, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			attempts := bus.SessionState().TaskAttempts()
			if len(attempts) != 1 {
				t.Fatalf("fresh replay attempts = %+v", attempts)
			}
			attempt := attempts[0]
			if attempt.ClientAttemptID != "attempt-replay" || attempt.ExecutionID != "fixture-execution-1" {
				t.Fatalf("replay did not preserve task identity: %+v", attempt)
			}
			if attempt.Sequence != uint32(len(tc.replay)) || attempt.Completed != (tc.historyStatus != "") {
				t.Fatalf("replayed attempt state = %+v", attempt)
			}
			if center.ActiveCount() != tc.active {
				t.Fatalf("active count = %d, want %d", center.ActiveCount(), tc.active)
			}
			if tc.historyStatus == "" {
				if len(center.History()) != 0 {
					t.Fatalf("active progress unexpectedly entered history: %+v", center.History())
				}
				return
			}
			history := center.History()
			if len(history) != 1 || history[0].TaskID != "task-replayed" || history[0].Status != tc.historyStatus {
				t.Fatalf("terminal replay history = %+v", history)
			}
		})
	}
}

func TestTaskCenterCompletesWithoutProgress(t *testing.T) {
	bus := uiapp.NewEventBus()
	center, err := NewTaskCenter(bus, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	center.Register("task-lost-progress", "library-1", models.TaskOperationCacheRebuild)
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "task-lost-progress", LibraryID: "library-1", Operation: models.TaskOperationCacheRebuild, Sequence: 4, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	center.ProcessPending()
	if center.ActiveCount() != 0 || len(center.History()) != 1 {
		t.Fatalf("completion did not clear task without earlier progress: active=%d history=%+v", center.ActiveCount(), center.History())
	}
}

func TestTaskCenterResetMarksUnresolvedUnknown(t *testing.T) {
	for _, reason := range []string{"server_restart", "subscriber_overflow"} {
		t.Run(reason, func(t *testing.T) {
			bus := uiapp.NewEventBus()
			center, err := NewTaskCenter(bus, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			initial, _ := json.Marshal(map[string]any{"reason": "server_restart", "epoch": "epoch-1"})
			if err := bus.PublishRaw(uiapp.EventReset, initial); err != nil {
				t.Fatal(err)
			}
			center.ProcessPending()
			center.Register("pending", "library-1", models.TaskOperationSync)
			data, _ := json.Marshal(map[string]any{"reason": reason, "epoch": "epoch-2"})
			if err := bus.PublishRaw(uiapp.EventReset, data); err != nil {
				t.Fatal(err)
			}
			center.ProcessPending()
			assertUnknownCleared(t, center, "pending")
		})
	}
}

func TestTaskCenterDrainsPreexistingResetBeforeTaskRegistration(t *testing.T) {
	bus := uiapp.NewEventBus()
	reset, err := json.Marshal(map[string]any{"reason": "server_restart", "epoch": "epoch-before-center"})
	if err != nil {
		t.Fatal(err)
	}
	if err := bus.PublishRaw(uiapp.EventReset, reset); err != nil {
		t.Fatal(err)
	}
	center, err := NewTaskCenter(bus, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	center.Register("after-reset", "library-1", models.TaskOperationSync)
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "after-reset", LibraryID: "library-1", Operation: models.TaskOperationSync, Sequence: 1, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	center.ProcessPending()
	history := center.History()
	if center.ActiveCount() != 0 || len(history) != 1 || history[0].TaskID != "after-reset" || history[0].Status != "success" {
		t.Fatalf("preexisting reset was applied to a later task: active=%d history=%+v", center.ActiveCount(), history)
	}
}

func TestTaskCenterReplayExpiryPreservesRetainedCompletion(t *testing.T) {
	bus := uiapp.NewEventBus()
	center, err := NewTaskCenter(bus, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	center.Register("evicted", "library-1", models.TaskOperationSync)
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "evicted", LibraryID: "library-1", Operation: models.TaskOperationSync, Sequence: 1, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4097; i++ {
		if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "unrelated", LibraryID: "library-1", Operation: models.TaskOperationSync, Sequence: uint32(i + 1), Kind: models.TaskProgressProgress}); err != nil {
			t.Fatal(err)
		}
	}
	if err := bus.Publish(uiapp.EventReset, map[string]any{"reason": "replay_expired"}); err != nil {
		t.Fatal(err)
	}
	center.ProcessPending()
	if center.ActiveCount() != 0 || len(center.History()) != 1 || center.History()[0].TaskID != "evicted" || center.History()[0].Status != "success" {
		t.Fatalf("retained completion was replaced by an unknown outcome: active=%d history=%+v", center.ActiveCount(), center.History())
	}
}

func TestTaskCenterLocalReplayExpiryProcessesRetainedCompletionFirst(t *testing.T) {
	f := testkit.NewFixture(t)
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	bus := uiapp.NewEventBus()
	center, err := NewTaskCenter(bus, nil, uiapp.NewDesktopBackend(f.App, bus))
	if err != nil {
		t.Fatal(err)
	}
	center.Register("retained-local-completion", *workspace.ActiveLibraryID, models.TaskOperationSync)
	center.Register("still-running", *workspace.ActiveLibraryID, models.TaskOperationSync)
	for i := 0; i < 4097; i++ {
		if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "unrelated", LibraryID: *workspace.ActiveLibraryID, Operation: models.TaskOperationSync, Sequence: uint32(i + 1), Kind: models.TaskProgressProgress}); err != nil {
			t.Fatal(err)
		}
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "retained-local-completion", LibraryID: *workspace.ActiveLibraryID, Operation: models.TaskOperationSync, Sequence: 1, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	if err := bus.Publish(uiapp.EventReset, map[string]any{"reason": "replay_expired", "epoch": "expired-epoch"}); err != nil {
		t.Fatal(err)
	}
	center.ProcessPending()
	if center.ActiveCount() != 0 {
		t.Fatalf("local expiry left active tasks: %d", center.ActiveCount())
	}
	history := center.History()
	wantStatus := map[string]string{"retained-local-completion": "success", "still-running": "unknown"}
	for id, status := range wantStatus {
		found := false
		for _, entry := range history {
			if entry.TaskID == id {
				found = true
				if entry.Status != status {
					t.Errorf("%s status=%q, want %q", id, entry.Status, status)
				}
			}
		}
		if !found {
			t.Errorf("missing %s outcome: %+v", id, history)
		}
	}
	current := bus.SessionState().Workspace()
	if current == nil || current.ActiveLibraryID == nil || *current.ActiveLibraryID != *workspace.ActiveLibraryID {
		t.Fatalf("local expiry did not recover authoritative workspace: %+v", current)
	}
}

func TestFailedWorkspaceRecoveryResolvesAdmissionFence(t *testing.T) {
	bus := uiapp.NewEventBus()
	center, err := NewTaskCenter(bus, nil, &recoveryFailureBackend{})
	if err != nil {
		t.Fatal(err)
	}
	center.refreshWorkspace()
	if err := bus.SessionState().WithTaskDispatch(func() error { return nil }); err != nil {
		t.Fatalf("failed checkpoint left task admission fenced: %v", err)
	}
}

type recoveryFailureBackend struct{ uiapp.Backend }

func (*recoveryFailureBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	return nil, errors.New("checkpoint unavailable")
}

func TestDelayedTaskCenterResetCannotReplaceNewerLiveWorkspace(t *testing.T) {
	bus := uiapp.NewEventBus()
	state := bus.SessionState()
	initialGeneration := state.BeginRecovery()
	initial := models.LibraryWorkspace{ServerEpoch: "epoch-a", WorkspaceRevision: 1, ActiveLibraryID: stringPointer("library-a")}
	if got := state.ApplyWorkspaceSnapshot(initialGeneration, initial); got != uiapp.SnapshotApplied {
		t.Fatalf("initial workspace result = %q", got)
	}
	center, err := NewTaskCenter(bus, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	live := models.LibraryWorkspace{ServerEpoch: "epoch-a", WorkspaceRevision: 2, ActiveLibraryID: stringPointer("library-b")}
	if err := bus.Publish(uiapp.EventReset, map[string]any{"reason": "server_restart", "epoch": "epoch-a", "workspace": live}); err != nil {
		t.Fatal(err)
	}
	oldReset, _ := json.Marshal(map[string]any{"reason": "server_restart", "epoch": "epoch-a", "workspace": initial})
	center.processEvent(uiapp.Event{Kind: uiapp.EventReset, Data: oldReset, Sequence: 1})
	if current := state.Workspace(); current == nil || current.ActiveLibraryID == nil || *current.ActiveLibraryID != "library-b" || current.WorkspaceRevision != 2 {
		t.Fatalf("delayed reset changed current workspace: %+v", current)
	}
}

func TestRetryIsRejectedWhenResetChangesActiveLibrary(t *testing.T) {
	f := testkit.NewFixture(t)
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	bus := uiapp.NewEventBus()
	state := bus.SessionState()
	generation := state.BeginRecovery()
	workspaceA := *workspace
	workspaceA.ServerEpoch = "epoch-a"
	workspaceA.WorkspaceRevision = 1
	if got := state.ApplyWorkspaceSnapshot(generation, workspaceA); got != uiapp.SnapshotApplied {
		t.Fatalf("initial workspace result = %q", got)
	}
	backend := uiapp.NewDesktopBackend(f.App, bus)
	center, err := NewTaskCenter(bus, nil, backend)
	if err != nil {
		t.Fatal(err)
	}
	libraryID := *workspaceA.ActiveLibraryID
	center.history = []logic.TaskHistoryEntry{{TaskID: "failed-cache", LibraryID: libraryID, Operation: "cache_rebuild", Status: "failure"}}
	admitted := make(chan struct{})
	release := make(chan struct{})
	center.beforeRetryDispatch = func() {
		close(admitted)
		<-release
	}
	result := make(chan error, 1)
	go func() { result <- center.Retry("failed-cache") }()
	<-admitted
	state.BeginRecovery()
	reset := workspaceA
	reset.WorkspaceRevision = 2
	reset.ActiveLibraryID = stringPointer("library-b")
	if err := bus.Publish(uiapp.EventReset, map[string]any{"reason": "server_restart", "epoch": "epoch-a", "workspace": reset}); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-result; err == nil {
		t.Fatal("retry dispatched for a library that is no longer active")
	}
	if attempts := state.TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("stale admitted retry was not reconciled before dispatch: %+v", attempts)
	}
}

type retryRecoveryFenceBackend struct {
	uiapp.Backend
	checkpointStarted chan struct{}
	dispatched        chan struct{}
}

func (b *retryRecoveryFenceBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	close(b.checkpointStarted)
	return &models.LibraryCheckpoint{Epoch: "recovery-epoch", VersionedWorkspace: models.LibraryWorkspace{ServerEpoch: "recovery-epoch", WorkspaceRevision: 1}}, nil
}

func (b *retryRecoveryFenceBackend) RebuildLibraryCache(models.RebuildLibraryCacheInput) (*models.OperationAccepted, error) {
	select {
	case <-b.checkpointStarted:
		return nil, errors.New("recovery crossed the retry dispatch fence")
	default:
	}
	close(b.dispatched)
	return &models.OperationAccepted{Accepted: false}, nil
}

func TestRetrySerializesFinalGenerationCheckWithDispatch(t *testing.T) {
	bus := uiapp.NewEventBus()
	backend := &retryRecoveryFenceBackend{checkpointStarted: make(chan struct{}), dispatched: make(chan struct{})}
	center, err := NewTaskCenter(bus, nil, backend)
	if err != nil {
		t.Fatal(err)
	}
	center.history = []logic.TaskHistoryEntry{{TaskID: "fenced-failure", LibraryID: "library-1", Operation: "cache_rebuild", Status: "failure"}}
	recoveryRequested := make(chan struct{})
	center.afterRetryCheck = func() {
		go func() {
			close(recoveryRequested)
			center.refreshWorkspace()
		}()
		<-recoveryRequested
	}
	if err := center.Retry("fenced-failure"); err == nil {
		t.Fatal("rejected backend retry returned nil")
	}
	select {
	case <-backend.dispatched:
	case <-time.After(time.Second):
		t.Fatal("retry backend dispatch did not run")
	}
	select {
	case <-backend.checkpointStarted:
	case <-time.After(time.Second):
		t.Fatal("recovery did not start after retry dispatch")
	}
}

func TestTaskCenterRetainsCompletionBeforeAuthoritativeReplayReset(t *testing.T) {
	bus := uiapp.NewEventBus()
	center, err := NewTaskCenter(bus, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	center.Register("retained-completion", "library-1", models.TaskOperationSync)
	for i := 0; i < 4097; i++ {
		if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "unrelated", LibraryID: "library-1", Operation: models.TaskOperationSync, Sequence: uint32(i + 1), Kind: models.TaskProgressProgress}); err != nil {
			t.Fatal(err)
		}
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "retained-completion", LibraryID: "library-1", Operation: models.TaskOperationSync, Sequence: 1, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	reset, err := json.Marshal(map[string]any{"reason": "replay_expired", "epoch": "server-epoch", "workspace": &models.LibraryWorkspace{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := bus.PublishRaw(uiapp.EventReset, reset); err != nil {
		t.Fatal(err)
	}
	events, _ := bus.EventsAfter(0)
	resetCount := 0
	for _, event := range events {
		if event.Kind == uiapp.EventReset {
			resetCount++
			var got struct {
				Epoch string `json:"epoch"`
			}
			if err := json.Unmarshal(event.Data, &got); err != nil {
				t.Fatal(err)
			}
			if got.Epoch != "server-epoch" {
				t.Fatalf("replay reset epoch = %q, want authoritative epoch", got.Epoch)
			}
		}
	}
	if resetCount != 1 {
		t.Fatalf("replay yielded %d resets, want one authoritative reset", resetCount)
	}

	center.ProcessPending()
	if center.ActiveCount() != 0 {
		t.Fatalf("active tasks after replay = %d", center.ActiveCount())
	}
	history := center.History()
	if len(history) != 1 || history[0].TaskID != "retained-completion" || history[0].Status != "success" {
		t.Fatalf("retained completion was lost or marked unknown: %+v", history)
	}
}

func assertUnknownCleared(t *testing.T, center *TaskCenter, taskID string) {
	t.Helper()
	if center.ActiveCount() != 0 {
		t.Fatalf("active count=%d", center.ActiveCount())
	}
	for _, entry := range center.History() {
		if entry.TaskID == taskID {
			if entry.Status != "unknown" {
				t.Fatalf("status=%q, want unknown", entry.Status)
			}
			return
		}
	}
	t.Fatalf("missing unknown history for %s: %+v", taskID, center.History())
}

func TestTaskHistoryReloadsFromStore(t *testing.T) {
	store := NewDesktopTaskHistoryStore(t.TempDir())
	bus := uiapp.NewEventBus()
	center, err := NewTaskCenter(bus, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	center.Register("persist-task", "library-1", models.TaskOperationSync)
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "persist-task", LibraryID: "library-1", Operation: models.TaskOperationSync, Sequence: 1, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskFailed}); err != nil {
		t.Fatal(err)
	}
	center.ProcessPending()
	restarted, err := NewTaskCenter(uiapp.NewEventBus(), store, nil)
	if err != nil {
		t.Fatal(err)
	}
	history := restarted.History()
	if len(history) != 1 || history[0].TaskID != "persist-task" || history[0].Status != "failure" {
		t.Fatalf("reloaded history = %+v", history)
	}
}

func TestTaskHistoryStorageIsBoundedAndSanitized(t *testing.T) {
	store := NewDesktopTaskHistoryStore(t.TempDir())
	entries := make([]logic.TaskHistoryEntry, 0, logic.TaskHistoryLimit+1)
	for i := 0; i < logic.TaskHistoryLimit+1; i++ {
		logs := make([]logic.TaskProgressLog, logic.TaskHistoryLogLimit+5)
		for j := range logs {
			logs[j] = logic.TaskProgressLog{Code: "task_failed", Message: "/home/user/private.zip"}
		}
		entries = append(entries, logic.TaskHistoryEntry{TaskID: "task-" + strconv.Itoa(i), LibraryID: "library-1", Timestamp: "2026-11-27T00:00:00.000Z", Operation: "sync", Status: "failure", LogTail: logs})
	}
	if err := store.Save(entries); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != logic.TaskHistoryLimit {
		t.Fatalf("loaded %d entries, want %d", len(loaded), logic.TaskHistoryLimit)
	}
	for _, entry := range loaded {
		if len(entry.LogTail) > logic.TaskHistoryLogLimit {
			t.Fatalf("loaded %d logs", len(entry.LogTail))
		}
		if len(entry.LogTail) != logic.TaskHistoryLogLimit {
			t.Fatalf("loaded %d logs, want %d", len(entry.LogTail), logic.TaskHistoryLogLimit)
		}
		for _, log := range entry.LogTail {
			if log.Message != "Operation failed" {
				t.Fatalf("unsafe log message survived: %q", log.Message)
			}
		}
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(store.path), filepath.Base(store.path)))
	if err != nil {
		t.Fatal(err)
	}
	if json.Valid(data) == false {
		t.Fatalf("store wrote invalid JSON: %s", data)
	}
	if string(data) == "" || strings.Contains(string(data), "/home/user/private.zip") {
		t.Fatalf("store persisted raw path: %s", data)
	}
}

func TestTaskRetryRunsThroughRealBackend(t *testing.T) {
	f := testkit.NewFixture(t)
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	libraryID := *workspace.ActiveLibraryID
	bus := uiapp.NewEventBus()
	center, err := NewTaskCenter(bus, NewDesktopTaskHistoryStore(t.TempDir()), uiapp.NewDesktopBackend(f.App, bus))
	if err != nil {
		t.Fatal(err)
	}
	f.App.Library.SetEventSenders(bus.PublishProgress, bus.PublishWorkspace)
	center.history = []logic.TaskHistoryEntry{{TaskID: "failed-cache", LibraryID: libraryID, Operation: "cache_rebuild", Status: "failure", Timestamp: "2026-11-27T00:00:00.000Z"}}
	if !center.CanRetry("failed-cache") {
		t.Fatal("idle failed cache rebuild should be retryable")
	}
	if err := center.Retry("failed-cache"); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if len(center.History()) != 0 {
		t.Fatalf("accepted retry left old outcome: %+v", center.History())
	}
	f.App.Library.Wait()
	center.ProcessPending()
	if center.ActiveCount() != 0 {
		t.Fatalf("retry task remains active: %d", center.ActiveCount())
	}
}

type gatedRetryBackend struct {
	uiapp.Backend
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *gatedRetryBackend) RebuildLibraryCache(input models.RebuildLibraryCacheInput) (*models.OperationAccepted, error) {
	b.once.Do(func() { close(b.started) })
	<-b.release
	return b.Backend.RebuildLibraryCache(input)
}

func TestTaskRetryAdmissionStaysVisibleUntilRealBackendAccepts(t *testing.T) {
	f := testkit.NewFixture(t)
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	bus := uiapp.NewEventBus()
	realBackend := uiapp.NewDesktopBackend(f.App, bus)
	f.App.Library.SetEventSenders(bus.PublishProgress, bus.PublishWorkspace)
	backend := &gatedRetryBackend{Backend: realBackend, started: make(chan struct{}), release: make(chan struct{})}
	center, err := NewTaskCenter(bus, nil, backend)
	if err != nil {
		t.Fatal(err)
	}
	center.history = []logic.TaskHistoryEntry{{TaskID: "gated-failure", LibraryID: *workspace.ActiveLibraryID, Operation: "cache_rebuild", Status: "failure"}}
	result := make(chan error, 1)
	go func() { result <- center.Retry("gated-failure") }()
	<-backend.started
	if count := center.ActiveCount(); count != 1 {
		t.Fatalf("admitted retry not visible while backend call is gated: active=%d", count)
	}
	close(backend.release)
	if err := <-result; err != nil {
		t.Fatalf("retry: %v", err)
	}
	f.App.Library.Wait()
	center.ProcessPending()
	if center.ActiveCount() != 0 {
		t.Fatalf("retry remains active after completion: %d", center.ActiveCount())
	}
}

func TestTaskRetryReconcilesDefiniteBackendRejection(t *testing.T) {
	bus := uiapp.NewEventBus()
	backend := &retryBackend{receipt: &models.OperationAccepted{Accepted: false}}
	center, err := NewTaskCenter(bus, nil, backend)
	if err != nil {
		t.Fatal(err)
	}
	center.history = []logic.TaskHistoryEntry{{TaskID: "failed-cache", LibraryID: "library-1", Operation: "cache_rebuild", Status: "failure"}}
	if err := center.Retry("failed-cache"); err == nil {
		t.Fatal("rejected retry returned nil error")
	}
	if center.ActiveCount() != 0 {
		t.Fatalf("definite rejection left phantom active task: %d", center.ActiveCount())
	}
	if len(bus.SessionState().TaskAttempts()) != 0 {
		t.Fatalf("definite rejection retained attempts: %+v", bus.SessionState().TaskAttempts())
	}
}

func TestTaskRetryMarksAmbiguousBackendFailureUnknown(t *testing.T) {
	bus := uiapp.NewEventBus()
	backend := &retryBackend{err: errors.New("connection lost after submit")}
	center, err := NewTaskCenter(bus, nil, backend)
	if err != nil {
		t.Fatal(err)
	}
	center.history = []logic.TaskHistoryEntry{{TaskID: "failed-cache", LibraryID: "library-1", Operation: "cache_rebuild", Status: "failure"}}
	if err := center.Retry("failed-cache"); err == nil {
		t.Fatal("ambiguous retry returned nil error")
	}
	attempts := bus.SessionState().TaskAttempts()
	if len(attempts) != 1 || !attempts[0].Unknown {
		t.Fatalf("ambiguous failure was not retained as unknown: %+v", attempts)
	}
	if center.ActiveCount() != 0 {
		t.Fatalf("unknown task counted as active: %d", center.ActiveCount())
	}
	if center.CanRetry("failed-cache") {
		t.Fatal("unknown attempt did not block an overlapping retry")
	}
}

type retryBackend struct {
	uiapp.Backend
	receipt *models.OperationAccepted
	err     error
}

func (b *retryBackend) RebuildLibraryCache(models.RebuildLibraryCacheInput) (*models.OperationAccepted, error) {
	return b.receipt, b.err
}

func TestFailedArchiveInstallCannotRetryWithoutReselection(t *testing.T) {
	f := testkit.NewFixture(t)
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	libraryID := *workspace.ActiveLibraryID
	bus := uiapp.NewEventBus()
	backend := uiapp.NewDesktopBackend(f.App, bus)
	f.App.Library.SetEventSenders(bus.PublishProgress, bus.PublishWorkspace)
	store := NewDesktopTaskHistoryStore(t.TempDir())
	center, err := NewTaskCenter(bus, store, backend)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.Env.Root, "private-archive.zip")
	center.Register("failed-install", libraryID, models.TaskOperationInstall)
	accepted, err := backend.InstallModArchives(models.InstallModArchivesInput{TaskID: "failed-install", LibraryID: libraryID, ArchivePaths: []string{path}})
	if err != nil || accepted == nil || !accepted.Accepted {
		t.Fatalf("install submission: accepted=%+v err=%v", accepted, err)
	}
	f.App.Library.Wait()
	center.ProcessPending()
	if center.CanRetry("failed-install") {
		t.Fatalf("failed archive exposed retry without a new file selection: history=%+v", center.History())
	}
	data, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), path) {
		t.Fatal("persisted history contains raw archive path")
	}
	if err := center.Retry("failed-install"); err == nil {
		t.Fatal("retry dispatched an archive install without a new upload")
	}
	if len(center.History()) != 1 || center.History()[0].TaskID != "failed-install" {
		t.Fatalf("unavailable retry changed failed history: %+v", center.History())
	}
}

func TestNonRetryableTaskOutcomeHasNoRetryAction(t *testing.T) {
	f := testkit.NewFixture(t)
	center, err := NewTaskCenter(uiapp.NewEventBus(), nil, uiapp.NewDesktopBackend(f.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	center.history = []logic.TaskHistoryEntry{{TaskID: "failed-sync", LibraryID: "library-1", Operation: "sync", Status: "failure", Timestamp: "2026-11-27T00:00:00.000Z"}}
	tester := ui.NewTester(center.View, 700, 600)
	if tester.HasText("Retry") {
		t.Fatalf("non-retryable outcome exposed retry action: %q", tester.Texts())
	}
}

func TestTaskCenterPopulatedReloadAndLogDisclosure(t *testing.T) {
	f := testkit.NewFixture(t)
	backend := uiapp.NewDesktopBackend(f.App, nil)
	workspace, err := backend.GetLibraryWorkspace()
	if err != nil || workspace == nil || len(workspace.Libraries) == 0 || workspace.Libraries[0].Summary == nil {
		t.Fatalf("fixture workspace missing library: %+v err=%v", workspace, err)
	}
	library := workspace.Libraries[0].Summary
	entries := []logic.TaskHistoryEntry{
		{
			TaskID: "fixture-import", LibraryID: library.ID, Timestamp: "2026-11-18T10:00:00.000Z",
			Operation: "install", Status: "success",
			LogTail: []logic.TaskProgressLog{{Level: "info", Code: "task_completed", Message: "Operation completed"}},
		},
		{
			TaskID: "fixture-sync", LibraryID: library.ID, Timestamp: "2026-11-18T10:01:00.000Z",
			Operation: "sync", Status: "partial_failure", Cause: "deployment",
			LogTail: []logic.TaskProgressLog{{Level: "warn", Code: "task_partial_failure", Message: "Operation completed with some failures"}},
		},
	}
	store := NewDesktopTaskHistoryStore(t.TempDir())
	raw, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	center, err := NewTaskCenter(uiapp.NewEventBus(), store, backend)
	if err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(center.View, 1000, 800)
	for _, want := range []string{"Library: " + library.Name, "Nov 18, 2026, 10:00 AM", "Completed", "Completed with errors", "Deployment failed. Check the game and library files.", "Show log (1)"} {
		if !tester.HasText(want) {
			t.Fatalf("missing %q in populated Task Center: %q", want, tester.Texts())
		}
	}
	if tester.HasText("Operation completed with some failures") {
		t.Fatalf("safe log leaked before disclosure: %q", tester.Texts())
	}
	if err := tester.Click("Toggle task log fixture-sync"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Warning: Operation completed with some failures") || !tester.HasText("Hide log (1)") {
		t.Fatalf("disclosure did not reveal the safe log: %q", tester.Texts())
	}
	restarted, err := NewTaskCenter(uiapp.NewEventBus(), store, backend)
	if err != nil {
		t.Fatal(err)
	}
	history := restarted.History()
	byID := make(map[string]logic.TaskHistoryEntry, len(history))
	for _, entry := range history {
		byID[entry.TaskID] = entry
	}
	if len(history) != 2 || byID["fixture-import"].Status != "success" || byID["fixture-sync"].Cause != "deployment" {
		t.Fatalf("reloaded populated history = %+v", history)
	}
}

func TestTaskCenterHistoryDetailLayout(t *testing.T) {
	f := testkit.NewFixture(t)
	backend := uiapp.NewDesktopBackend(f.App, nil)
	cfgDir := t.TempDir()
	store := NewDesktopTaskHistoryStore(cfgDir)
	entries := []logic.TaskHistoryEntry{
		{
			TaskID: "fixture-sync", LibraryID: "lib", Timestamp: "2026-11-18T10:01:00.000Z",
			Operation: "sync", Status: "partial_failure", Cause: "deployment",
			LogTail: []logic.TaskProgressLog{{Level: "warn", Code: "task_partial_failure", Message: "Operation completed with some failures"}},
		},
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	center, err := NewTaskCenter(uiapp.NewEventBus(), store, backend)
	if err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(center.View, 1000, 800)
	tester.Frame()
	stamp, ok := tester.Find("task.timestamp")
	if !ok {
		t.Fatalf("timestamp row missing: %q", tester.Texts())
	}
	status, ok := tester.Find("task.status")
	if !ok {
		t.Fatalf("status row missing: %q", tester.Texts())
	}
	if status.Y != stamp.Y || status.X <= stamp.X+stamp.W {
		t.Fatalf("timestamp and status are not on the same row: stamp=%+v status=%+v", stamp, status)
	}
	cause, ok := tester.Find("task.cause")
	if !ok || cause.Y <= status.Y {
		t.Fatalf("cause must follow the detail row: cause=%+v", cause)
	}
	summary, ok := tester.Find("Toggle task log fixture-sync")
	if !ok || summary.H != 18 || summary.W > 120 {
		t.Fatalf("log disclosure must be compact and single line: %+v", summary)
	}
	if !tester.HasText("▸ Show log (1)") {
		t.Fatalf("disclosure caret missing: %q", tester.Texts())
	}
	dismiss, ok := tester.Find("task.dismiss.fixture-sync")
	if !ok || dismiss.W != 28 || dismiss.H != 28 {
		t.Fatalf("dismiss control must be a 28px icon button: %+v", dismiss)
	}
	if err := tester.Click("Toggle task log fixture-sync"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	entry, _ := tester.Find("task-history.fixture-sync")
	logline, ok := tester.Find("task.logline.0")
	if !ok || logline.X < entry.X+16 || logline.Y <= summary.Y {
		t.Fatalf("expanded log line must be indented and below the disclosure: entry=%+v log=%+v", entry, logline)
	}
	if !tester.HasText("Warning: Operation completed with some failures") {
		t.Fatalf("safe level-prefixed log missing: %q", tester.Texts())
	}
	if err := tester.Click("Dismiss Sync for lib"); err == nil && len(center.History()) != 0 {
		t.Fatal("dismiss did not remove the entry")
	}
}

func TestTaskCenterExpandedHistoryReferenceHeight(t *testing.T) {
	entries := []logic.TaskHistoryEntry{{
		TaskID: "fixture-sync", LibraryID: "lib", Timestamp: "2026-11-18T10:01:00.000Z",
		Operation: "sync", Status: "partial_failure", Cause: "deployment",
		LogTail: []logic.TaskProgressLog{{Level: "warn", Code: "task_partial_failure", Message: "Operation completed with some failures"}},
	}}
	raw, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	// The reference panel is 371px wide at 1200 and 355px at 560. Wrap the
	// bare Task Center in that column so entry geometry matches the rooted
	// view without depending on the shell.
	for _, tc := range []struct{ width, panel int }{{1200, 371}, {560, 355}} {
		t.Run(strconv.Itoa(tc.width), func(t *testing.T) {
			store := NewDesktopTaskHistoryStore(t.TempDir())
			if err := os.WriteFile(store.path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			center, err := NewTaskCenter(uiapp.NewEventBus(), store, nil)
			if err != nil {
				t.Fatal(err)
			}
			view := func(c *ui.Context) {
				ui.Row(c).Width(float32(tc.panel)).Children(func() { center.View(c) })
			}
			tester := ui.NewTester(view, tc.width, 800)
			tester.Frame()
			collapsed, ok := tester.Find("task-history.fixture-sync")
			if !ok {
				t.Fatalf("collapsed entry missing: %q", tester.Texts())
			}
			control, ok := tester.AccessByRole(ui.RoleButton, "Toggle task log fixture-sync")
			if !ok || control.Bounds.W <= 0 || control.Bounds.H <= 0 {
				t.Fatalf("log disclosure is not keyboard reachable: %+v", control)
			}
			if err := tester.Click("Toggle task log fixture-sync"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			expanded, ok := tester.Find("task-history.fixture-sync")
			if !ok {
				t.Fatalf("expanded entry missing: %q", tester.Texts())
			}
			// Wails measures the expanded sync entry at 159px at both widths.
			// Allow a tester rounding margin; lock the disclosure's own pitch
			// so the added height comes from the wrapped log content.
			if expanded.H < 157 || expanded.H > 162 {
				t.Fatalf("expanded entry height = %v, want ~159: %+v", expanded.H, expanded)
			}
			if expanded.H-collapsed.H < 36 {
				t.Fatalf("disclosure did not add the wrapped log row: collapsed=%+v expanded=%+v", collapsed, expanded)
			}
			if !tester.HasText("Warning: Operation completed with some failures") {
				t.Fatalf("safe log missing after disclosure: %q", tester.Texts())
			}
			if len(center.History()) != 1 || center.History()[0].Cause != "deployment" {
				t.Fatalf("history changed by disclosure: %+v", center.History())
			}
		})
	}
}

func TestTaskCenterHistoryDetailTextFitsEntry(t *testing.T) {
	f := testkit.NewFixture(t)
	backend := uiapp.NewDesktopBackend(f.App, nil)
	store := NewDesktopTaskHistoryStore(t.TempDir())
	entries := []logic.TaskHistoryEntry{{
		TaskID: "fixture-sync", LibraryID: "lib", Timestamp: "2026-11-18T10:01:00.000Z",
		Operation: "sync", Status: "partial_failure", Cause: "deployment",
		LogTail: []logic.TaskProgressLog{{Level: "warn", Code: "task_partial_failure", Message: "Operation completed with some failures"}},
	}}
	raw, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	center, err := NewTaskCenter(uiapp.NewEventBus(), store, backend)
	if err != nil {
		t.Fatal(err)
	}
	wideCauseH := float32(0)
	for _, width := range []int{1200, 560} {
		tester := ui.NewTester(center.View, width, 800)
		tester.Frame()
		cause, ok := tester.Find("task.cause")
		if !ok {
			t.Fatalf("cause row missing at width %d: %q", width, tester.Texts())
		}
		if width == 1200 {
			wideCauseH = cause.H
		}
		causeText, ok := tester.Find("Deployment failed. Check the game and library files.")
		if !ok || causeText.X != cause.X || causeText.W > cause.W {
			t.Fatalf("cause text must stay inside the entry at width %d: row=%+v text=%+v", width, cause, causeText)
		}
		if tester.HasText("▸ Show log (1)") {
			if err := tester.Click("Toggle task log fixture-sync"); err != nil {
				t.Fatal(err)
			}
		}
		tester.Frame()
		logline, ok := tester.Find("task.logline.0")
		if !ok {
			t.Fatalf("log line missing at width %d: %q", width, tester.Texts())
		}
		logText, ok := tester.Find("Warning: Operation completed with some failures")
		if !ok || logText.X != logline.X || logText.W > logline.W {
			t.Fatalf("log text must stay inside the indented detail at width %d: row=%+v text=%+v", width, logline, logText)
		}
		if !tester.HasText("Warning: Operation completed with some failures") {
			t.Fatalf("safe log missing at width %d: %q", width, tester.Texts())
		}
		if len(center.History()) != 1 {
			t.Fatalf("history changed by disclosure at width %d: %+v", width, center.History())
		}
	}
	narrow := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Width(320).Children(func() { center.View(c) })
	}, 320, 800)
	narrow.Frame()
	cause, ok := narrow.Find("task.cause")
	if !ok || cause.H <= wideCauseH {
		t.Fatalf("cause did not wrap at a narrow entry width: wide=%v narrow=%+v", wideCauseH, cause)
	}
	logline, ok := narrow.Find("task.logline.0")
	if !ok || logline.H <= wideCauseH {
		t.Fatalf("safe log line did not wrap at a narrow entry width: narrow=%+v", logline)
	}
}
