package uiapp

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
)

func TestSessionStateInitializationGenerationRejectsLateSnapshot(t *testing.T) {
	state := NewSessionState()
	initial := state.Generation()
	recovery := state.BeginRecovery()
	if got := state.ApplyWorkspaceSnapshot(initial, versionedWorkspace("old", 1)); got != SnapshotStale {
		t.Fatalf("late initialization snapshot = %q, want stale", got)
	}
	if got := state.ApplyWorkspaceSnapshot(recovery, versionedWorkspace("new", 1)); got != SnapshotApplied {
		t.Fatalf("recovery snapshot = %q, want applied", got)
	}
}

func TestSessionStateNewerSameEpochCheckpointSurvivesSettingsGeneration(t *testing.T) {
	state := NewSessionState()
	settingsGeneration := state.Generation()
	if got := state.ApplyWorkspaceSnapshot(settingsGeneration, versionedWorkspace("epoch", 1)); got != SnapshotApplied {
		t.Fatalf("initial snapshot = %q", got)
	}
	recoveryGeneration := state.BeginRecovery()
	if got := state.ApplyWorkspaceSnapshot(recoveryGeneration, versionedWorkspace("epoch", 2)); got != SnapshotApplied {
		t.Fatalf("reset snapshot = %q", got)
	}
	if got := state.ApplyWorkspaceSnapshot(settingsGeneration, versionedWorkspace("epoch", 3)); got != SnapshotApplied {
		t.Fatalf("newer same-epoch checkpoint = %q, want applied", got)
	}
	if got := state.Workspace().WorkspaceRevision; got != 3 {
		t.Fatalf("workspace revision = %d, want 3", got)
	}
}

func TestSessionStateDelayedFutureCursorResetCannotAuthorizeOldEpoch(t *testing.T) {
	bus := NewEventBus()
	state := bus.SessionState()
	initialGeneration := state.BeginRecovery()
	if got := state.ApplyWorkspaceSnapshot(initialGeneration, versionedWorkspace("epoch-a", 1)); got != SnapshotApplied {
		t.Fatalf("initial snapshot = %q", got)
	}
	recoveryGeneration := state.BeginRecovery()
	if got := state.ApplyWorkspaceSnapshot(recoveryGeneration, versionedWorkspace("epoch-b", 1)); got != SnapshotApplied {
		t.Fatalf("validated recovery snapshot = %q", got)
	}
	validatedGeneration := state.Generation()
	attempt, err := state.BeginTask("post-recovery", "library", models.TaskOperationSync)
	if err != nil {
		t.Fatal(err)
	}
	oldReset, err := json.Marshal(map[string]any{
		"reason": "future_cursor", "epoch": "epoch-a", "workspace": versionedWorkspace("epoch-a", 2),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := bus.PublishReplayRaw(EventReset, oldReset); err != nil {
		t.Fatal(err)
	}
	if got := state.Workspace().ServerEpoch; got != "epoch-b" {
		t.Fatalf("delayed replay changed epoch to %q", got)
	}
	if got := state.Generation(); got != validatedGeneration {
		t.Fatalf("delayed replay opened recovery generation %d, want %d", got, validatedGeneration)
	}
	for _, got := range state.TaskAttempts() {
		if got.ClientAttemptID == attempt.ClientAttemptID && got.Unknown {
			t.Fatal("delayed old-epoch reset marked a post-recovery attempt unknown")
		}
	}
}

func TestSessionStateReconcileSettingsUpdatesVersionedWorkspace(t *testing.T) {
	state := NewSessionState()
	generation := state.Generation()
	workspace := versionedWorkspace("epoch", 7)
	workspace.Settings.WarnIncompatibleForgeInstall = true
	if got := state.ApplyWorkspaceSnapshot(generation, workspace); got != SnapshotApplied {
		t.Fatalf("initial snapshot = %q", got)
	}

	savedSettings := config.DefaultSettings()
	savedSettings.WarnIncompatibleForgeInstall = false
	if !state.ReconcileSettings(savedSettings) {
		t.Fatal("settings were not reconciled into the cached workspace")
	}
	got := state.Workspace()
	if got.Settings.WarnIncompatibleForgeInstall {
		t.Fatal("workspace retained stale WarnIncompatibleForgeInstall setting")
	}
	if got.ServerEpoch != workspace.ServerEpoch || got.WorkspaceRevision != workspace.WorkspaceRevision {
		t.Fatalf("settings reconciliation changed workspace version: epoch=%q revision=%d", got.ServerEpoch, got.WorkspaceRevision)
	}
}

func TestSessionStateLaterAuthoritativeRevisionClearsSettingsPin(t *testing.T) {
	state := NewSessionState()
	generation := state.Generation()
	initial := versionedWorkspace("epoch", 7)
	initial.Settings.WarnIncompatibleForgeInstall = true
	if got := state.ApplyWorkspaceSnapshot(generation, initial); got != SnapshotApplied {
		t.Fatalf("initial snapshot = %q", got)
	}
	saved := versionedWorkspace("epoch", 8)
	saved.Settings = config.DefaultSettings()
	saved.Settings.WarnIncompatibleForgeInstall = false
	if got := state.ApplySettingsSnapshot(generation, saved); got != SnapshotApplied {
		t.Fatalf("authoritative save snapshot = %q", got)
	}
	late := versionedWorkspace("epoch", 10)
	late.Settings.WarnIncompatibleForgeInstall = true
	if got := state.ApplyWorkspaceSnapshot(generation-1, late); got != SnapshotApplied {
		t.Fatalf("newer delayed snapshot = %q", got)
	}
	if got := state.Workspace(); !got.Settings.WarnIncompatibleForgeInstall || got.WorkspaceRevision != 10 {
		t.Fatalf("later authoritative snapshot was not reconciled: %+v", got)
	}
}

func TestSessionStateEpochChangeClearsSettingsPin(t *testing.T) {
	state := NewSessionState()
	generation := state.Generation()
	if got := state.ApplyWorkspaceSnapshot(generation, versionedWorkspace("epoch-a", 1)); got != SnapshotApplied {
		t.Fatalf("initial workspace = %q", got)
	}
	saved := versionedWorkspace("epoch-a", 2)
	saved.Settings.Language = "en-US"
	if got := state.ApplySettingsSnapshot(generation, saved); got != SnapshotApplied {
		t.Fatalf("settings snapshot = %q", got)
	}
	recovery := state.BeginRecovery()
	newEpoch := versionedWorkspace("epoch-b", 1)
	newEpoch.Settings.Language = "fr-FR"
	if got := state.ApplyWorkspaceSnapshot(recovery, newEpoch); got != SnapshotApplied {
		t.Fatalf("new epoch workspace = %q", got)
	}
	if got := state.Workspace().Settings.Language; got != "fr-FR" {
		t.Fatalf("old epoch settings pin survived epoch change: %q", got)
	}
}

func TestSessionStateRecoveryAndDispatchShareFence(t *testing.T) {
	state := NewSessionState()
	dispatchEntered, releaseDispatch := make(chan struct{}), make(chan struct{})
	var dispatch sync.WaitGroup
	dispatch.Add(1)
	go func() {
		defer dispatch.Done()
		if err := state.WithTaskDispatch(func() error {
			close(dispatchEntered)
			<-releaseDispatch
			return nil
		}); err != nil {
			t.Errorf("dispatch: %v", err)
		}
	}()
	<-dispatchEntered
	recoveryStarted := make(chan struct{})
	recoveryDone := make(chan struct{})
	go func() {
		close(recoveryStarted)
		state.BeginRecovery()
		close(recoveryDone)
	}()
	<-recoveryStarted
	select {
	case <-recoveryDone:
		t.Fatal("recovery crossed an in-flight task dispatch")
	case <-time.After(20 * time.Millisecond):
	}
	close(releaseDispatch)
	dispatch.Wait()
	select {
	case <-recoveryDone:
	case <-time.After(time.Second):
		t.Fatal("recovery did not proceed after task dispatch")
	}
	if err := state.WithTaskDispatch(func() error { return nil }); err == nil {
		t.Fatal("task dispatch was admitted during recovery")
	}
}

func TestSessionStateFailedRecoveryCanResolveAdmission(t *testing.T) {
	state := NewSessionState()
	generation := state.BeginRecovery()
	state.ResolveRecovery(generation)
	if err := state.WithTaskDispatch(func() error { return nil }); err != nil {
		t.Fatalf("dispatch remained paused after recovery was resolved: %v", err)
	}
}

func TestUnknownAttemptRemainsFencedAcrossRefreshAndIsBusy(t *testing.T) {
	state := NewSessionState()
	attempt, err := state.BeginTask("ambiguous", "library", models.TaskOperationInstall)
	if err != nil {
		t.Fatal(err)
	}
	if !state.MarkTaskAttemptUnknown(attempt.ClientAttemptID) {
		t.Fatal("could not mark ambiguous attempt unknown")
	}
	generation := state.BeginRecovery()
	if generation == 0 {
		t.Fatal("recovery generation was not started")
	}
	if got := state.ApplyWorkspaceSnapshot(generation, versionedWorkspace("epoch", 1)); got != SnapshotApplied {
		t.Fatalf("refresh snapshot = %q", got)
	}
	if busy := state.BusyLibraries(); !busy["library"] {
		t.Fatal("unknown attempt was not reported as keeping its library busy")
	}
	if got := state.TaskAttempts(); len(got) != 1 || !got[0].Unknown {
		t.Fatalf("refresh cleared unknown-attempt fence: %+v", got)
	}
}

func TestSessionStateRegistryQuerySetter(t *testing.T) {
	state := NewSessionState()
	state.SetRegistryQuery("palette query")
	if got := state.RegistryQuery(); got != "palette query" {
		t.Fatalf("registry query = %q", got)
	}
}

func TestFutureCursorReplayAppliesRetainedCompletionBeforeReset(t *testing.T) {
	bus := NewEventBus()
	state := bus.SessionState()
	generation := state.BeginRecovery()
	if got := state.ApplyWorkspaceSnapshot(generation, versionedWorkspace("epoch", 1)); got != SnapshotApplied {
		t.Fatalf("initial snapshot = %q", got)
	}
	attempt, err := state.BeginTask("completed-before-checkpoint", "library", models.TaskOperationSync)
	if err != nil {
		t.Fatal(err)
	}
	if !state.AdoptReceipt(attempt.ClientAttemptID, models.OperationAccepted{Accepted: true, ExecutionID: "execution"}) {
		t.Fatal("could not adopt task receipt")
	}
	progress, err := json.Marshal(models.TaskProgressEvent{
		TaskID: "completed-before-checkpoint", ClientAttemptID: attempt.ClientAttemptID,
		ExecutionID: "execution", Stage: models.TaskStageTaskCompleted,
	})
	if err != nil {
		t.Fatal(err)
	}
	checkpointWorkspace := versionedWorkspace("epoch", 2)
	reset, err := json.Marshal(map[string]any{"reason": "future_cursor", "epoch": "epoch", "workspace": checkpointWorkspace})
	if err != nil {
		t.Fatal(err)
	}
	if err := publishReplay(bus, []apiEvent{{Kind: EventProgress, Data: progress, Cursor: 1}}, reset); err != nil {
		t.Fatal(err)
	}
	for _, got := range state.TaskAttempts() {
		if got.ClientAttemptID == attempt.ClientAttemptID {
			if !got.Completed || got.Unknown {
				t.Fatalf("retained completion was lost at future-cursor reset: %+v", got)
			}
			return
		}
	}
	t.Fatal("replayed completion attempt disappeared")
}

func TestSessionStateRecoveryGatesAdmissionAndUsesCapturedBoundary(t *testing.T) {
	state := NewSessionState()
	before, err := state.BeginTask("before", "library", models.TaskOperationSync)
	if err != nil {
		t.Fatal(err)
	}
	recovery := state.BeginRecovery()
	if _, err := state.BeginTask("during", "library", models.TaskOperationSync); err == nil {
		t.Fatal("task admission succeeded while recovery was pending")
	}
	if got := state.ApplyWorkspaceSnapshot(recovery, versionedWorkspace("epoch", 1)); got != SnapshotApplied {
		t.Fatalf("recovery snapshot = %q", got)
	}
	after, err := state.BeginTask("after", "library", models.TaskOperationSync)
	if err != nil {
		t.Fatal(err)
	}
	state.ApplyRetainedCompletions(nil, true)
	attempts := state.TaskAttempts()
	unknown := make(map[string]bool, len(attempts))
	for _, attempt := range attempts {
		unknown[attempt.ClientAttemptID] = attempt.Unknown
	}
	if !unknown[before.ClientAttemptID] {
		t.Fatal("attempt admitted before recovery was not reconciled as unknown")
	}
	if unknown[after.ClientAttemptID] {
		t.Fatal("attempt admitted after recovery was marked unknown")
	}
}

func TestWorkspaceAttemptCannotDispatchAfterRecoveryUnderSharedFence(t *testing.T) {
	state := NewSessionState()
	initial := versionedWorkspace("old-epoch", 1)
	active := "library"
	initial.ActiveLibraryID = &active
	if got := state.ApplyWorkspaceSnapshot(state.Generation(), initial); got != SnapshotApplied {
		t.Fatalf("initial workspace = %q", got)
	}
	generation := state.Generation()
	attempt, err := state.BeginTaskForWorkspace(generation, "retry", "library", models.TaskOperationCacheRebuild)
	if err != nil {
		t.Fatal(err)
	}
	recovery := state.BeginRecovery()
	if got := state.ApplyWorkspaceSnapshot(recovery, versionedWorkspace("new-epoch", 1)); got != SnapshotApplied {
		t.Fatalf("recovery snapshot = %q", got)
	}
	dispatched := false
	err = state.WithTaskDispatchForAttempt(attempt.ClientAttemptID, func() error {
		dispatched = true
		return nil
	})
	if err == nil || dispatched {
		t.Fatalf("stale retry was dispatched after recovery: err=%v dispatched=%v", err, dispatched)
	}
}

func TestSessionStateRejectsStaleAndConflictingEqualSnapshots(t *testing.T) {
	state := NewSessionState()
	generation := state.Generation()
	first := versionedWorkspace("epoch", 4)
	if got := state.ApplyWorkspaceSnapshot(generation, first); got != SnapshotApplied {
		t.Fatalf("initial snapshot = %q", got)
	}
	if got := state.ApplyWorkspaceSnapshot(generation, first); got != SnapshotDuplicate {
		t.Fatalf("identical snapshot = %q, want duplicate", got)
	}
	conflict := versionedWorkspace("epoch", 4)
	conflict.Settings.Language = "different"
	if got := state.ApplyWorkspaceSnapshot(generation, conflict); got != SnapshotInvalid {
		t.Fatalf("conflicting equal revision = %q, want invalid", got)
	}
	if got := state.ApplyWorkspaceSnapshot(generation, versionedWorkspace("epoch", 3)); got != SnapshotStale {
		t.Fatalf("lower revision = %q, want stale", got)
	}
	if got := state.ApplyWorkspaceSnapshot(generation, versionedWorkspace("new-epoch", 1)); got != SnapshotInvalid {
		t.Fatalf("unhandshaken epoch = %q, want invalid", got)
	}
	if state.Workspace().Settings.Language != first.Settings.Language {
		t.Fatal("rejected snapshot changed current workspace")
	}
	recovery := state.BeginRecovery()
	if got := state.ApplyWorkspaceSnapshot(recovery, versionedWorkspace("new-epoch", 1)); got != SnapshotApplied {
		t.Fatalf("recovered epoch = %q, want applied", got)
	}
}

func TestSessionStateAdmitsAndAdoptsReceipt(t *testing.T) {
	state := NewSessionState()
	attempt, err := state.BeginTask("task", "library", models.TaskOperationInstall)
	if err != nil {
		t.Fatal(err)
	}
	if attempt.ClientAttemptID == "" || !state.AdoptReceipt(attempt.ClientAttemptID, models.OperationAccepted{Accepted: true, ExecutionID: "server-execution"}) {
		t.Fatal("could not adopt server admission receipt")
	}
	if got := state.tasks[attempt.ClientAttemptID].ExecutionID; got != "server-execution" {
		t.Fatalf("execution ID = %q", got)
	}
	if !state.tasks[attempt.ClientAttemptID].ReceiptAdopted || state.tasks[attempt.ClientAttemptID].CancellationKnown {
		t.Fatalf("legacy receipt capability state = %+v, want adopted with capability unknown", state.tasks[attempt.ClientAttemptID])
	}
}

func TestRetainedCompletionIsAppliedBeforeUnknownMark(t *testing.T) {
	state := NewSessionState()
	attempt, err := state.BeginTask("done", "library", models.TaskOperationSync)
	if err != nil {
		t.Fatal(err)
	}
	state.AdoptReceipt(attempt.ClientAttemptID, models.OperationAccepted{Accepted: true, ExecutionID: "execution"})
	eventData, _ := json.Marshal(models.TaskProgressEvent{TaskID: "done", ExecutionID: "execution", Stage: models.TaskStageTaskCompleted})
	state.ApplyRetainedCompletions([]Event{{Kind: EventProgress, Data: eventData}}, true)
	got := state.tasks[attempt.ClientAttemptID]
	if !got.Completed || got.Unknown {
		t.Fatalf("retained completion state = %#v", got)
	}
}

func versionedWorkspace(epoch string, revision uint64) models.LibraryWorkspace {
	return models.LibraryWorkspace{
		ServerEpoch: epoch, WorkspaceRevision: revision,
		Libraries: []models.LibraryEntry{}, ModsByLibraryID: map[string][]models.ModSummary{},
		ToolsByLibraryID: map[string][]models.ToolSummary{},
	}
}

func TestForgeRetryTargetAndCancellationBoundarySurviveLateReceipt(t *testing.T) {
	state := NewSessionState()
	attempt, err := state.BeginTask("forge", "library", models.TaskOperationForgeInstall)
	if err != nil {
		t.Fatal(err)
	}
	input := models.ForgeDownloadVersionInput{
		TaskID: "forge", LibraryID: "library", Kind: models.ForgeKindAddon, ItemID: 17, VersionID: 29,
	}
	if !state.bindForgeTaskTarget(attempt.ClientAttemptID, input) {
		t.Fatal("binding original Forge target failed")
	}
	wrong := input
	wrong.ItemID = 19
	if state.bindForgeTaskTarget(attempt.ClientAttemptID, wrong) {
		t.Fatal("a reused attempt changed its retry target")
	}
	stopped := false
	progress := models.TaskProgressEvent{
		TaskID: input.TaskID, LibraryID: input.LibraryID, ClientAttemptID: attempt.ClientAttemptID,
		ExecutionID: "download-execution", Operation: models.TaskOperationForgeInstall,
		Sequence: 10, Stage: models.TaskStageForgeInstall, Cancellable: &stopped,
	}
	state.applyProgressLocked(progress)
	initial := true
	if !state.AdoptReceipt(attempt.ClientAttemptID, models.OperationAccepted{
		Accepted: true, ExecutionID: progress.ExecutionID, Cancellable: &initial,
	}) {
		t.Fatal("late receipt not adopted")
	}
	if got := state.TaskAttempts()[0]; !got.CancellationKnown || got.Cancellable {
		t.Fatalf("admission receipt re-enabled unsafe cancellation: %+v", got)
	}
	progress.Sequence++
	progress.Stage = models.TaskStageTaskFailed
	state.applyProgressLocked(progress)
	retry, ok := state.ForgeRetryInput(attempt.ClientAttemptID)
	if !ok || retry.TaskID != "" || retry.ClientAttemptID != "" || retry.LibraryID != input.LibraryID ||
		retry.Kind != input.Kind || retry.ItemID != input.ItemID || retry.VersionID != input.VersionID ||
		retry.RetryOfClientAttemptID != attempt.ClientAttemptID {
		t.Fatalf("wrong retry target: %+v, eligible=%v", retry, ok)
	}

	fresh := NewSessionState()
	fresh.applyProgressLocked(progress)
	if _, ok := fresh.ForgeRetryInput(attempt.ClientAttemptID); ok {
		t.Fatal("replay into a fresh session invented a local Forge retry target")
	}
}
