package screens

import (
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestTaskCenterLegacyCompletionBeforeReceiptAfterTaskIDReuse(t *testing.T) {
	bus := uiapp.NewEventBus()
	center, err := NewTaskCenter(bus, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	state := bus.SessionState()
	register := func() string {
		t.Helper()
		id := center.Register("reused", "library", models.TaskOperationInstall)
		if id == "" {
			t.Fatal("task admission failed")
		}
		return id
	}
	adopt := func(attempt, execution string) {
		t.Helper()
		if !state.AdoptReceipt(attempt, models.OperationAccepted{Accepted: true, ExecutionID: execution}) {
			t.Fatalf("receipt not adopted for execution %q", execution)
		}
	}
	complete := func(execution string, stage models.TaskProgressStage) {
		t.Helper()
		if err := bus.PublishProgress(models.TaskProgressEvent{
			TaskID: "reused", LibraryID: "library", Operation: models.TaskOperationInstall,
			ExecutionID: execution, Kind: models.TaskProgressCompleted, Stage: stage, Sequence: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}

	first := register()
	adopt(first, "first-execution")
	complete("first-execution", models.TaskStageTaskCompleted)

	second := register()
	complete("first-execution", models.TaskStageTaskCompleted) // Old replay.
	complete("", models.TaskStageTaskFailed)                   // Ambiguous.
	if center.ActiveCount() != 1 || len(center.History()) != 1 {
		t.Fatalf("replay or tokenless completion affected the pending attempt: active=%d history=%+v", center.ActiveCount(), center.History())
	}

	// Older servers can emit a completion with only their execution ID
	// while the reply carrying the receipt is still in flight.
	complete("second-execution", models.TaskStageTaskFailed)
	adopt(second, "second-execution")
	if center.ActiveCount() != 0 {
		t.Fatalf("legacy completion did not clear the second attempt: %+v", state.TaskAttempts())
	}
	got := make(map[string]string)
	for _, entry := range center.History() {
		got[entry.ClientAttemptID] = entry.Status
	}
	if len(center.History()) != 2 || got[first] != "success" || got[second] != "failure" {
		t.Fatalf("history did not preserve both exact outcomes: %+v", center.History())
	}
}
