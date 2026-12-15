package uiapp

import (
	"testing"

	"github.com/martes/modkeeper/backend/models"
)

func TestSessionProgressKeepsAttemptIdentityAndTerminalState(t *testing.T) {
	bus := NewEventBus()
	state := bus.SessionState()
	attempt, err := state.BeginTask("task", "library", models.TaskOperationSync)
	if err != nil {
		t.Fatal(err)
	}
	event := models.TaskProgressEvent{
		TaskID: attempt.TaskID, LibraryID: attempt.LibraryID, ClientAttemptID: attempt.ClientAttemptID,
		Operation: attempt.Operation, Kind: models.TaskProgressProgress, Stage: models.TaskStageSyncDeploy, Sequence: 2,
	}
	publish := func(event models.TaskProgressEvent) {
		t.Helper()
		if err := bus.PublishProgress(event); err != nil {
			t.Fatal(err)
		}
	}
	require := func(stage models.TaskProgressStage, sequence uint32, completed bool) {
		t.Helper()
		all := state.TaskAttempts()
		if len(all) != 1 || all[0].ClientAttemptID != attempt.ClientAttemptID ||
			all[0].Stage != stage || all[0].Sequence != sequence || all[0].Completed != completed {
			t.Fatalf("attempts = %+v; want %s sequence %d completed=%t", all, stage, sequence, completed)
		}
	}
	publish(event)
	wrongLibrary := event
	wrongLibrary.LibraryID, wrongLibrary.Sequence, wrongLibrary.Stage = "other", 3, models.TaskStageTaskFailed
	publish(wrongLibrary)
	stale := event
	stale.Sequence, stale.Stage = 1, models.TaskStageSyncPlan
	publish(stale)
	require(models.TaskStageSyncDeploy, 2, false)
	event.Kind, event.Stage = models.TaskProgressCompleted, models.TaskStageTaskCompleted
	publish(event) // A terminal update is accepted at the current sequence.
	event.Sequence, event.Stage = 3, models.TaskStageTaskFailed
	publish(event)
	require(models.TaskStageTaskCompleted, 2, true)
}
