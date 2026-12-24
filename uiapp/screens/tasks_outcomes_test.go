package screens

import (
	"fmt"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

func TestTaskCenterRecordsInterleavedAttemptOutcomes(t *testing.T) {
	bus := uiapp.NewEventBus()
	center := NewTaskCenter(bus, nil)
	t.Cleanup(center.Close)

	cases := []struct {
		operation models.TaskOperation
		stage     models.TaskProgressStage
		status    string
		code      string
		message   string
	}{
		{models.TaskOperationInstall, models.TaskStageTaskCompleted, "success", "task_completed", "Operation completed"},
		{models.TaskOperationInstall, models.TaskStageTaskPartialFailure, "partial_failure", "task_failed", "Operation failed"},
		{models.TaskOperationInstall, models.TaskStageTaskFailed, "failure", "task_failed", "Operation failed"},
		{models.TaskOperationInstall, "", "unknown", "task_failed", "Operation failed"},
		{models.TaskOperationSync, models.TaskStageTaskCancelled, "cancelled", "task_completed", "Operation completed"},
		{models.TaskOperationCacheRebuild, models.TaskStageTaskFailed, "failure", "task_failed", "Operation failed"},
	}
	events := make([]models.TaskProgressEvent, len(cases))
	publish := func(event models.TaskProgressEvent) {
		t.Helper()
		if err := bus.PublishProgress(event); err != nil {
			t.Fatal(err)
		}
	}
	for i, tc := range cases {
		taskID, libraryID := fmt.Sprintf("task-%d", i), fmt.Sprintf("library-%d", i)
		attemptID := center.Register(taskID, libraryID, tc.operation)
		if attemptID == "" {
			t.Fatalf("register %s", taskID)
		}
		events[i] = models.TaskProgressEvent{
			TaskID: taskID, LibraryID: libraryID, ClientAttemptID: attemptID, Operation: tc.operation,
			Sequence: 1, Kind: models.TaskProgressStarted, Stage: models.TaskStageTaskStarted,
			Log: &models.TaskProgressLog{Code: tc.code, Level: models.TaskLevelInfo, Message: "private fixture"},
		}
		publish(events[i])
	}
	for i := len(cases) - 1; i >= 0; i-- {
		event, tc := events[i], cases[i]
		if tc.stage == "" {
			if !bus.SessionState().MarkTaskAttemptUnknown(event.ClientAttemptID) {
				t.Fatalf("mark unknown: %s", event.TaskID)
			}
			continue
		}
		event.Kind, event.Stage, event.Sequence, event.Log = models.TaskProgressCompleted, tc.stage, 2, nil
		publish(event)
	}
	center.ProcessPending()
	history := center.History()
	if len(history) != len(cases) {
		t.Fatalf("history = %+v", history)
	}
	for _, row := range history {
		found := false
		for i, event := range events {
			if row.ClientAttemptID != event.ClientAttemptID {
				continue
			}
			tc := cases[i]
			if row.TaskID != event.TaskID || row.LibraryID != event.LibraryID ||
				row.Operation != logic.TaskOperation(tc.operation) || row.Status != tc.status ||
				len(row.LogTail) != 1 || row.LogTail[0].Message != tc.message {
				t.Fatalf("task %s: history = %+v; want %s, %s", event.TaskID, row, tc.status, tc.message)
			}
			found = true
			break
		}
		if !found {
			t.Fatalf("unexpected task: %+v", row)
		}
	}
}

func TestTaskCenterWorkspaceSyncOutcomeAllowsKnownCausesOnly(t *testing.T) {
	for _, cause := range []models.SyncCause{
		models.SyncCauseDiscovery, models.SyncCauseInitialPersistence, models.SyncCauseDeployment,
		models.SyncCauseFinalPersistence, models.SyncCauseDiskStateUncertain, "unrecognized",
	} {
		want := string(cause)
		if cause == "unrecognized" {
			want = ""
		}
		event := models.WorkspaceEvent{Type: models.WorkspaceEventSyncCompleted, Cause: cause}
		if outcome := workspaceTaskOutcome(event); outcome.cause != want {
			t.Errorf("cause %q: got %q, want %q", cause, outcome.cause, want)
		}
	}
}

func TestTaskArchiveOutcomeKeepsFailuresWithoutPrivatePaths(t *testing.T) {
	event := models.WorkspaceEvent{
		Type: models.WorkspaceEventModInstallCompleted,
		Failures: []models.ArchiveFailure{
			{ArchivePath: "/private/one/failure.zip", Error: models.Error{Code: models.ParseError}},
			{ArchivePath: `C:\private\two\failure.zip`, Error: models.Error{Code: models.IOError}},
		},
	}
	failures := workspaceTaskOutcome(event).archives
	if len(failures) != 2 ||
		failures[0] != (taskArchiveFailure{name: "failure.zip", code: models.ParseError}) ||
		failures[1] != (taskArchiveFailure{name: "failure.zip", code: models.IOError}) {
		t.Fatalf("archive failures = %+v", failures)
	}
}

func TestTaskSyncOutcomeShowsSafeConflictDetails(t *testing.T) {
	outcome := models.WorkspaceEvent{Type: models.WorkspaceEventSyncCompleted, LibraryID: "library", Failures: []models.ModFailure{
		{ModID: "a", RelativePath: "BepInEx/plugins/shared.dll", Error: models.Error{Code: models.SyncConflict}},
		{ModID: "b", RelativePath: "/private/game.dll", Error: models.Error{Code: models.SyncConflict}},
	}, Workspace: models.LibraryWorkspace{ModsByLibraryID: map[string][]models.ModSummary{"library": {{ID: "a", Name: "Mod A"}}}}}
	got := workspaceTaskOutcome(outcome).texts(locales.In("en"), true)
	if len(got) != 2 || got[0] != "Mod A: conflict at BepInEx/plugins/shared.dll" || got[1] != "b: deployment conflict" {
		t.Fatalf("details=%q", got)
	}
}
