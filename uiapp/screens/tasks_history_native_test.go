//go:build !js

package screens

import (
	"strconv"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestTaskCenterPopulatedHistoryAndLogDisclosure(t *testing.T) {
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
	center := NewTaskCenter(uiapp.NewEventBus(), backend)
	center.history = entries
	tester := ui.NewTester(center.View, 1000, 800)
	for _, want := range []string{"Library: " + library.Name, taskTimestampText(locales.In("en"), "2026-11-18T10:00:00Z"), "Completed", "Completed with errors", "Deployment failed. Check the game and library files.", "Show log (1)"} {
		if !tester.HasText(want) {
			t.Fatalf("missing %q in populated Task Center: %q", want, tester.Texts())
		}
	}
	if tester.HasText("Operation completed with some failures") {
		t.Fatalf("safe log leaked before disclosure: %q", tester.Texts())
	}
	if err := tester.Click("Toggle task log Sync · Library: " + library.Name); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Warning: Operation completed with some failures") || !tester.HasText("Hide log (1)") {
		t.Fatalf("disclosure did not reveal the safe log: %q", tester.Texts())
	}

}

func TestTaskCenterHistoryDetailLayout(t *testing.T) {
	f := testkit.NewFixture(t)
	backend := uiapp.NewDesktopBackend(f.App, nil)
	entries := []logic.TaskHistoryEntry{
		{
			TaskID: "fixture-sync", LibraryID: "lib", Timestamp: "2026-11-18T10:01:00.000Z",
			Operation: "sync", Status: "partial_failure", Cause: "deployment",
			LogTail: []logic.TaskProgressLog{{Level: "warn", Code: "task_partial_failure", Message: "Operation completed with some failures"}},
		},
	}
	center := NewTaskCenter(uiapp.NewEventBus(), backend)
	center.history = entries
	tester := ui.NewTester(center.View, 1000, 800)
	tester.Frame()
	stamp, ok := tester.Find(taskTimestampText(locales.In("en"), "2026-11-18T10:01:00Z"))
	if !ok {
		t.Fatalf("timestamp row missing: %q", tester.Texts())
	}
	status, ok := tester.Find("Completed with errors")
	if !ok {
		t.Fatalf("status row missing: %q", tester.Texts())
	}
	if status.Y != stamp.Y || status.X <= stamp.X+stamp.W {
		t.Fatalf("timestamp and status are not on the same row: stamp=%+v status=%+v", stamp, status)
	}
	cause, ok := taskHistoryTestBounds(tester, ui.RoleGroup, "Deployment failed. Check the game and library files.")
	if !ok || cause.Y <= status.Y {
		t.Fatalf("cause must follow the detail row: cause=%+v", cause)
	}
	summary, ok := tester.Find("Toggle task log Sync · Library: lib")
	if !ok || summary.H != 18 || summary.W > 120 {
		t.Fatalf("log disclosure must be compact and single line: %+v", summary)
	}
	if !tester.HasText("▸ Show log (1)") {
		t.Fatalf("disclosure caret missing: %q", tester.Texts())
	}
	dismiss, ok := taskHistoryTestBounds(tester, ui.RoleButton, "Dismiss Sync for lib")
	if !ok || dismiss.W != 28 || dismiss.H != 28 {
		t.Fatalf("dismiss control must be a 28px icon button: %+v", dismiss)
	}
	if err := tester.Click("Toggle task log Sync · Library: lib"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	entry, _ := taskHistoryTestBounds(tester, ui.RoleGroup, "Sync · Library: lib")
	logline, ok := taskHistoryTestBounds(tester, ui.RoleGroup, "Warning: Operation completed with some failures")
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

func TestTaskCenterHistoryDetailTextFitsEntry(t *testing.T) {
	f := testkit.NewFixture(t)
	backend := uiapp.NewDesktopBackend(f.App, nil)
	entries := []logic.TaskHistoryEntry{{
		TaskID: "fixture-sync", LibraryID: "lib", Timestamp: "2026-11-18T10:01:00.000Z",
		Operation: "sync", Status: "partial_failure", Cause: "deployment",
		LogTail: []logic.TaskProgressLog{{Level: "warn", Code: "task_partial_failure", Message: "Operation completed with some failures"}},
	}}
	center := NewTaskCenter(uiapp.NewEventBus(), backend)
	center.history = entries
	wideCauseH := float32(0)
	for _, width := range []int{1200, 560} {
		tester := ui.NewTester(center.View, float32(width), 800)
		tester.Frame()
		cause, ok := taskHistoryTestBounds(tester, ui.RoleGroup, "Deployment failed. Check the game and library files.")
		if !ok {
			t.Fatalf("cause row missing at width %d: %q", width, tester.Texts())
		}
		if width == 1200 {
			wideCauseH = cause.H
		}
		entry, ok := taskHistoryTestBounds(tester, ui.RoleGroup, "Sync · Library: lib")
		if !ok || cause.X < entry.X || cause.X+cause.W > entry.X+entry.W {
			t.Fatalf("cause text must stay inside the entry at width %d: row=%+v text=%+v", width, entry, cause)
		}
		if tester.HasText("▸ Show log (1)") {
			if err := tester.Click("Toggle task log Sync · Library: lib"); err != nil {
				t.Fatal(err)
			}
		}
		tester.Frame()
		logline, ok := taskHistoryTestBounds(tester, ui.RoleGroup, "Warning: Operation completed with some failures")
		if !ok {
			t.Fatalf("log line missing at width %d: %q", width, tester.Texts())
		}
		entry, ok = taskHistoryTestBounds(tester, ui.RoleGroup, "Sync · Library: lib")
		if !ok || logline.X < entry.X+16 || logline.X+logline.W > entry.X+entry.W {
			t.Fatalf("log text must stay inside the indented detail at width %d: row=%+v text=%+v", width, entry, logline)
		}
		if !tester.HasText("Warning: Operation completed with some failures") {
			t.Fatalf("safe log missing at width %d: %q", width, tester.Texts())
		}
		if len(center.History()) != 1 {
			t.Fatalf("history changed by disclosure at width %d: %+v", width, center.History())
		}
	}
	narrow := ui.NewTester(func() {
		ui.Row().Style(s.Width(320)).Children(func() { center.View() })
	}, 320, 800)
	narrow.Frame()
	cause, ok := taskHistoryTestBounds(narrow, ui.RoleGroup, "Deployment failed. Check the game and library files.")
	if !ok || cause.H <= wideCauseH {
		t.Fatalf("cause did not wrap at a narrow entry width: wide=%v narrow=%+v", wideCauseH, cause)
	}
	logline, ok := taskHistoryTestBounds(narrow, ui.RoleGroup, "Warning: Operation completed with some failures")
	if !ok || logline.H <= wideCauseH {
		t.Fatalf("safe log line did not wrap at a narrow entry width: narrow=%+v", logline)
	}
}

func TestTaskCenterRendersLiveWorkspaceFailureDetailsWithoutPrivatePaths(t *testing.T) {
	bus := uiapp.NewEventBus()
	center := NewTaskCenter(bus, nil)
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
	if !tester.HasText("broken.zip") || !tester.HasText("Could not read the archive") {
		t.Fatalf("live archive failure detail missing: %q", tester.Texts())
	}
	center.ProcessPending()
	if history := center.History(); len(history) != 1 || history[0].Status != "partial_failure" {
		t.Fatalf("partial outcome missing from history: %+v", history)
	}
	if tester.HasText("/private/uploads/broken.zip") || tester.HasText("ParseError") {
		t.Fatalf("live failure details exposed a private path or raw code: %q", tester.Texts())
	}
}

func TestTaskCenterRendersAndRetainsAllowlistedSyncCause(t *testing.T) {
	bus := uiapp.NewEventBus()
	center := NewTaskCenter(bus, nil)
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
	if !tester.HasText("Could not save the sync state. Check library storage.") {
		t.Fatalf("sync cause missing from live outcome: %q", tester.Texts())
	}
	if history := center.History(); len(history) != 1 || history[0].Cause != string(models.SyncCauseFinalPersistence) {
		t.Fatalf("allowlisted sync cause missing from history: %+v", history)
	}
}

func TestTaskCenterExpandedHistoryFitsPanel(t *testing.T) {
	entries := []logic.TaskHistoryEntry{{
		TaskID: "fixture-sync", LibraryID: "lib", Timestamp: "2026-11-18T10:01:00.000Z",
		Operation: "sync", Status: "partial_failure", Cause: "deployment",
		LogTail: []logic.TaskProgressLog{{Level: "warn", Code: "task_partial_failure", Message: "Operation completed with some failures"}},
	}}
	// The task workspace caps at 896px and otherwise uses the room left
	// after the collapsed rail and page margins.
	for _, tc := range []struct{ width, panel int }{{1280, 896}, {560, 472}} {
		t.Run(strconv.Itoa(tc.width), func(t *testing.T) {
			center := NewTaskCenter(uiapp.NewEventBus(), nil)
			center.history = entries
			view := func() {
				ui.Row().Style(s.Width(float32(tc.panel))).Children(func() { center.View() })
			}
			tester := ui.NewTester(view, float32(tc.width), 800)
			tester.Frame()
			collapsed, ok := taskHistoryTestBounds(tester, ui.RoleGroup, "Sync · Library: lib")
			if !ok {
				t.Fatalf("collapsed entry missing: %q", tester.Texts())
			}
			control, ok := tester.AccessByRole(ui.RoleButton, "Toggle task log Sync · Library: lib")
			if !ok || control.Bounds.W <= 0 || control.Bounds.H <= 0 {
				t.Fatalf("log disclosure is not keyboard reachable: %+v", control)
			}
			if err := tester.Click("Toggle task log Sync · Library: lib"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			expanded, ok := taskHistoryTestBounds(tester, ui.RoleGroup, "Sync · Library: lib")
			if !ok {
				t.Fatalf("expanded entry missing: %q", tester.Texts())
			}
			logline, ok := taskHistoryTestBounds(tester, ui.RoleGroup, "Warning: Operation completed with some failures")
			if !ok || logline.X < expanded.X || logline.X+logline.W > expanded.X+expanded.W ||
				logline.Y < control.Bounds.Y+control.Bounds.H || logline.Y+logline.H > expanded.Y+expanded.H {
				t.Fatalf("disclosed log is clipped or outside its entry: log=%+v expanded=%+v control=%+v", logline, expanded, control.Bounds)
			}
			if expanded.H <= collapsed.H || expanded.W != collapsed.W {
				t.Fatalf("disclosure did not expand its row in place: collapsed=%+v expanded=%+v", collapsed, expanded)
			}
			if !tester.HasText("Warning: Operation completed with some failures") {
				t.Fatalf("safe log missing after disclosure: %q", tester.Texts())
			}
			if !tester.Focused("Toggle task log Sync · Library: lib") {
				t.Fatal("expanding the log lost keyboard focus")
			}
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			closed, ok := taskHistoryTestBounds(tester, ui.RoleGroup, "Sync · Library: lib")
			if !ok || closed != collapsed || tester.HasText("Warning: Operation completed with some failures") {
				t.Fatalf("closing the disclosure did not restore the compact row: closed=%+v collapsed=%+v", closed, collapsed)
			}
			if len(center.History()) != 1 || center.History()[0].Cause != "deployment" {
				t.Fatalf("history changed by disclosure: %+v", center.History())
			}
		})
	}
}

func taskHistoryTestBounds(tester *ui.Tester, role ui.AccessRole, name string) (ui.Rect, bool) {
	node, ok := tester.AccessByRole(role, name)
	return node.Bounds, ok
}
