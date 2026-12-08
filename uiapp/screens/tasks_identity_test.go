package screens

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestTaskCenterAttemptIdentitySurvivesReusedIDAndReplay(t *testing.T) {
	bus := uiapp.NewEventBus()
	store := NewDesktopTaskHistoryStore(t.TempDir())
	legacy := `[{"taskId":"reused","libraryId":"library-a","operation":"install","status":"success","timestamp":"2026-01-01","logTail":[]}]`
	if err := os.WriteFile(store.path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	center, err := NewTaskCenter(bus, store, nil)
	if err != nil {
		t.Fatal(err)
	}

	admit := func(library, execution string, operation models.TaskOperation) models.TaskProgressEvent {
		t.Helper()
		attempt := center.Register("reused", library, operation)
		if !bus.SessionState().AdoptReceipt(attempt, models.OperationAccepted{Accepted: true, ExecutionID: execution}) {
			t.Fatal("failed to adopt fixture receipt")
		}
		return models.TaskProgressEvent{
			TaskID: "reused", LibraryID: library, Operation: operation, ClientAttemptID: attempt,
			ExecutionID: execution, Kind: models.TaskProgressCompleted, Sequence: 2,
		}
	}
	publish := func(event models.TaskProgressEvent, replay bool) {
		t.Helper()
		data, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if replay {
			err = bus.PublishReplayRaw(uiapp.EventProgress, data)
		} else {
			err = bus.PublishProgress(event)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	archive := admit("library-a", "archive-execution", models.TaskOperationInstall)
	archive.Stage = models.TaskStageTaskPartialFailure
	archive.Log = &models.TaskProgressLog{Code: "task_partial_failure"}
	publish(archive, false)

	_ = admit("library-a", "next-archive-execution", models.TaskOperationInstall)
	forge := admit("library-a", "forge-execution", models.TaskOperationForgeInstall)
	forge.Stage = models.TaskStageTaskCompleted
	forge.Log = &models.TaskProgressLog{Code: "task_completed"}
	sync := admit("library-b", "sync-execution", models.TaskOperationSync)
	sync.Stage = models.TaskStageTaskFailed
	sync.Log = &models.TaskProgressLog{Code: "task_failed"}

	stale := archive
	stale.ClientAttemptID, stale.ExecutionID = "", ""
	publish(stale, true)
	misaddressed := forge
	misaddressed.LibraryID = sync.LibraryID
	publish(misaddressed, true)
	if center.ActiveCount() != 3 {
		t.Fatalf("ambiguous or misaddressed completion changed active attempts: %+v", bus.SessionState().TaskAttempts())
	}

	outcome := func(event models.WorkspaceEvent) {
		t.Helper()
		if err := bus.PublishWorkspace(event); err != nil {
			t.Fatal(err)
		}
	}
	outcome(models.WorkspaceEvent{
		Type: models.WorkspaceEventModInstallCompleted, TaskID: archive.TaskID, LibraryID: archive.LibraryID,
		ClientAttemptID: archive.ClientAttemptID, ExecutionID: archive.ExecutionID,
		Failures: []models.ArchiveFailure{{ArchivePath: "/private/first.zip", Error: models.Error{Code: "Corrupt"}}},
	})
	publish(forge, false)
	publish(sync, false)
	outcome(models.WorkspaceEvent{
		Type: models.WorkspaceEventSyncCompleted, TaskID: sync.TaskID, LibraryID: sync.LibraryID,
		ClientAttemptID: sync.ClientAttemptID, ExecutionID: sync.ExecutionID,
		Status: models.SyncFailure, Cause: models.SyncCauseDeployment,
	})

	wrong := archive
	wrong.Sequence++
	wrong.Stage, wrong.Log = models.TaskStageTaskFailed, sync.Log
	publish(wrong, true)
	publish(forge, true)
	history := center.History()
	if len(history) != 4 {
		t.Fatalf("history = %+v, want retained legacy and three attempts", history)
	}
	for _, entry := range history {
		switch entry.ClientAttemptID {
		case archive.ClientAttemptID:
			if entry.Status != "partial_failure" || entry.LogTail[0].Code != "task_partial_failure" || entry.Cause != "" {
				t.Fatalf("archive history changed by replay or another library: %+v", entry)
			}
		case forge.ClientAttemptID:
			if entry.Operation != "forge_install" || entry.Status != "success" || entry.Cause != "" {
				t.Fatalf("Forge history has the wrong operation or outcome: %+v", entry)
			}
		case sync.ClientAttemptID:
			if entry.Status != "failure" || entry.LibraryID != "library-b" || entry.Cause != string(models.SyncCauseDeployment) {
				t.Fatalf("sync cause or library was lost: %+v", entry)
			}
		case "":
			if entry.Operation != "install" || entry.LibraryID != "library-a" || entry.Status != "success" {
				t.Fatalf("legacy history changed: %+v", entry)
			}
		default:
			t.Fatalf("unexpected attempt: %+v", entry)
		}
	}

	tester := ui.NewTester(center.View, 900, 950)
	if !tester.HasText("Download · Library: library-a") {
		t.Fatalf("rendered history lacks Forge label: %q", tester.Texts())
	}
	labels := taskHistoryRowLabels(history)
	var archiveLabel string
	for i, entry := range history {
		if entry.ClientAttemptID == archive.ClientAttemptID {
			archiveLabel = labels[i]
			break
		}
	}
	if err := tester.Click("Toggle task log " + archiveLabel); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	var shownLogs []string
	for _, node := range tester.AccessAll() {
		if node.Role == ui.RoleGroup && strings.Contains(node.Name, "Operation completed") {
			shownLogs = append(shownLogs, node.Name)
		}
	}
	if len(shownLogs) != 1 || !strings.Contains(shownLogs[0], "some failures") {
		t.Fatalf("wrong attempt log opened: %q", tester.Texts())
	}
	// The two uploads have identical user-visible names. Use the exact rendered
	// archive row wrapper, whose button is bound to the stable attempt key.
	dismiss, found := tester.Find("task.dismiss." + archiveLabel)
	if !found {
		t.Fatalf("archive row dismiss not found: %q", tester.Texts())
	}
	tester.ClickAt(dismiss.X+dismiss.W/2, dismiss.Y+dismiss.H/2)
	tester.Frame()
	publish(archive, true)
	remaining := center.History()
	if len(remaining) != 3 {
		t.Fatalf("dismiss or replay affected the wrong rows: %+v", remaining)
	}
	for _, entry := range remaining {
		if entry.ClientAttemptID == archive.ClientAttemptID {
			t.Fatalf("dismissed attempt returned: %+v", remaining)
		}
	}
	reopened, err := NewTaskCenter(nil, store, nil)
	if err != nil || len(reopened.History()) != 3 {
		t.Fatalf("history did not survive restart: %v", err)
	}
	data, err := os.ReadFile(store.path)
	if err != nil || strings.Contains(string(data), "first.zip") {
		t.Fatalf("persisted history leaked private archive details: %s (%v)", data, err)
	}
}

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
