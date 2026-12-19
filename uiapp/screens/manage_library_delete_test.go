package screens

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

type deleteLibraryBackend struct {
	*libraryBackend
	calls  chan models.DeleteLibraryInput
	result chan error
}

func (b *deleteLibraryBackend) DeleteLibrary(in models.DeleteLibraryInput) (*models.LibraryWorkspace, error) {
	b.calls <- in
	return nil, <-b.result
}

func TestManageLibraryDeletePopover(t *testing.T) {
	for _, size := range [][2]float32{{1280, 800}, {800, 400}, {560, 600}} {
		id := "lib"
		b := &deleteLibraryBackend{libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, Libraries: []models.LibraryEntry{
			models.SummaryEntry(models.LibrarySummary{ID: id, Name: "Main", GameRoot: "/games/SPT", LibraryRoot: "/games/SPT/.mod_keeper", TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy}),
			models.SummaryEntry(models.LibrarySummary{ID: "other", Name: "Other"}),
		}}}, calls: make(chan models.DeleteLibraryInput, 3), result: make(chan error, 2)}
		s := NewManageLibraryState()
		draft := "New name"
		s.NameDrafts = map[string]*string{id: &draft}
		completed := make(chan error, 2)
		s.SetAsyncCompletionHookForTesting(func(_ string, err error) { completed <- err })
		open := true
		tt := ui.NewTester(func() { ManageLibraryDialog(b, uiapp.Light(), &open, s) }, size[0], size[1])
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
		}
		finish := func(err error) {
			t.Helper()
			b.result <- err
			select {
			case <-completed:
			case <-time.After(time.Second):
				t.Fatal("missing completion")
			}
			tt.Frame()
			tt.Frame()
		}
		const trigger = "Delete Library Main"
		const submit = "Confirm library deletion"
		const files = "Delete library files"
		click(trigger)
		if !tt.Focused("Cancel library deletion") || !tt.HasText("Rename Main") {
			t.Fatalf("%v: focus or details lost", size)
		}
		click(files)
		tt.Key(0, ui.KeyEscape)
		if !open || !tt.Focused(trigger) || tt.HasText(submit) {
			t.Fatalf("%v: Escape did not return to Delete", size)
		}
		click(trigger)
		click(files)
		click("Other")
		if tt.HasText(submit) || !tt.HasText("Rename Other") {
			t.Fatal("tab switch kept old confirmation")
		}
		click("Main")
		click(trigger)
		if box, ok := tt.AccessByRole(ui.RoleCheckBox, files); !ok || box.Checked {
			t.Fatal("file deletion must reset")
		}
		click(files)
		click(submit)
		if button, ok := tt.AccessByRole(ui.RoleButton, "Deleting…"); !ok || !button.Disabled || !button.Busy || !tt.HasText("Deleting…") {
			t.Fatalf("%v: Delete did not enter disabled loading state: %+v", size, button)
		}
		if button, ok := tt.AccessByRole(ui.RoleButton, "Cancel library deletion"); !ok || !button.Disabled {
			t.Fatalf("%v: Cancel remained available during deletion", size)
		}
		tt.Key(0, ui.KeyEscape)
		if !tt.HasText("Deleting…") {
			t.Fatal("in-flight request dismissed")
		}
		_ = tt.Click("Cancel library deletion")
		_ = tt.Click("Deleting…")
		select {
		case in := <-b.calls:
			if in.LibraryID != id || !in.DeleteFiles {
				t.Fatalf("unexpected request %+v", in)
			}
		case <-time.After(time.Second):
			t.Fatal("delete request missing")
		}
		finish(errors.New("File locked"))
		alert, ok := tt.AccessByRole(ui.RoleAlert, "Couldn’t remove library")
		if !ok || tt.HasText(submit) || !tt.HasText("File locked") ||
			alert.Bounds.X+alert.Bounds.W < size[0]-20 || alert.Bounds.Y+alert.Bounds.H < size[1]-20 ||
			!open || !tt.HasText("Rename Main") || tt.HasText("Retry") || draft != "New name" {
			t.Fatalf("%v: wrong result after failure: alert=%+v", size, alert.Bounds)
		}
		click("Dismiss error notification")
		if tt.HasText(submit) || tt.HasText("Dismiss error notification") || !tt.Focused(trigger) {
			t.Fatalf("%v: dismissal changed the confirmation or failed to return focus", size)
		}
		click(trigger)
		if box, ok := tt.AccessByRole(ui.RoleCheckBox, files); !ok || box.Checked {
			t.Fatal("fresh confirmation retained the prior file choice")
		}
		click(files)
		click(submit)
		finish(nil)
		if len(b.calls) != 1 || !(<-b.calls).DeleteFiles || tt.HasText(submit) || tt.HasText("Dismiss error notification") {
			t.Fatal("duplicate request, missing explicit opt-in, or stale confirmation/error")
		}
	}
}
