package screens

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/logic"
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
	if !tester.HasText("Sync · Planning sync") {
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
		{name: "forge install", operation: models.TaskOperationForgeInstall, progressOperation: models.TaskOperationForgeInstall, stage: models.TaskStageForgeDownload, label: "Download · Downloading"},
		{name: "sync", operation: models.TaskOperationSync, progressOperation: models.TaskOperationSync, stage: models.TaskStageSyncDeploy, label: "Sync · Deploying files", cancellable: true, wantCancel: true},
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
			if got := (tester.HasText("Cancel Sync") || tester.HasText("Cancel Download")); got != tc.wantCancel {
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
	if !tester.HasText("Cancel Sync") {
		t.Fatal("authoritative progress capability was not available before its accepted receipt")
	}
	if !bus.SessionState().AdoptReceipt(attempt.ClientAttemptID, models.OperationAccepted{
		Accepted: true, ExecutionID: "early-execution",
	}) {
		t.Fatal("legacy accepted receipt was not adopted")
	}
	tester.Frame()
	if !tester.HasText("Cancel Sync") {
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
			if got := (tester.HasText("Cancel Sync") || tester.HasText("Cancel Download")); got != tc.wantCancel {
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

type retryBackend struct {
	uiapp.Backend
	receipt *models.OperationAccepted
	err     error
}

func (b *retryBackend) RebuildLibraryCache(models.RebuildLibraryCacheInput) (*models.OperationAccepted, error) {
	return b.receipt, b.err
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
