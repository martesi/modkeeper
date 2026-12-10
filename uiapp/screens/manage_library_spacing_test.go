package screens

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestManageLibraryEmptyDialogHeight(t *testing.T) {
	b := &libraryBackend{workspace: &models.LibraryWorkspace{}}
	for _, width := range []int{560, 1408} {
		open := true
		s := NewManageLibraryState()
		tester := ui.NewTester(func(c *ui.Context) { ManageLibraryDialog(c, b, uiapp.Light(), &open, s) }, width, 878)
		dialog, found := tester.Find("manage-library.dialog")
		if !found || dialog.H > 136 {
			t.Errorf("viewport %d: empty dialog height = %.1f, want at most 136 (found=%t)", width, dialog.H, found)
		}
		add, found := tester.AccessByRole(ui.RoleButton, "Add library")
		if !found || add.Bounds.Y < dialog.Y || add.Bounds.Y+add.Bounds.H > dialog.Y+dialog.H {
			t.Errorf("viewport %d: Add library bounds %+v extend outside dialog %+v (found=%t)", width, add.Bounds, dialog, found)
		}
	}
}

func TestManageLibraryShortDialogKeepsFooterOutsideFormScroll(t *testing.T) {
	id := "main"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{
		ActiveLibraryID: &id,
		Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{
			ID: id, Name: "Main", HostRuntime: "linux", TargetRuntime: models.TargetLinux,
			DeploymentMethod: models.DeploymentMethodCopy,
		})},
	}}
	s := NewManageLibraryState()
	s.Idle = true
	open := true
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryDialog(c, b, uiapp.Light(), &open, s) }, 560, 400)
	body, bodyOK := tester.Find("manage-library.scroll")
	title, titleOK := tester.Find("Manage Library")
	tabs, tabsOK := tester.Find("Libraries")
	rebuild, rebuildOK := tester.AccessByRole(ui.RoleButton, "Rebuild Cache")
	policyBefore, policyBeforeOK := tester.AccessByRole(ui.RolePopUpButton, "Deployment method")
	if !bodyOK || !titleOK || !tabsOK || !rebuildOK || !policyBeforeOK ||
		title.Y+title.H > tabs.Y || tabs.Y+tabs.H > body.Y || rebuild.Bounds.Y < body.Y+body.H {
		t.Fatalf("expected fixed title, tabs and footer around the form scroll: title=%+v tabs=%+v body=%+v rebuild=%+v", title, tabs, body, rebuild)
	}
	tester.Scroll(body.X+body.W/2, body.Y+body.H/2, 0, 610)
	titleAfter, _ := tester.Find("Manage Library")
	tabsAfter, _ := tester.Find("Libraries")
	rebuildAfter, _ := tester.AccessByRole(ui.RoleButton, "Rebuild Cache")
	policyAfter, found := tester.AccessByRole(ui.RolePopUpButton, "Deployment method")
	if !found || policyAfter.Bounds.Y >= policyBefore.Bounds.Y || titleAfter != title || tabsAfter != tabs || rebuildAfter.Bounds != rebuild.Bounds {
		t.Fatalf("only the form must scroll: policy before=%+v after=%+v; rebuild before=%+v after=%+v", policyBefore.Bounds, policyAfter.Bounds, rebuild.Bounds, rebuildAfter.Bounds)
	}
}

func TestManageLibraryPolicyControlWidths(t *testing.T) {
	id := "main"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{
		ID: id, Name: "Main", HostRuntime: "linux", TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy,
	})}}}
	s := NewManageLibraryState()
	s.Idle = true
	open := true
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryDialog(c, b, uiapp.Light(), &open, s) }, 1280, 1024)
	for _, width := range []int{1280, 560} {
		tester.SetSize(width, 700)
		dialog, present := tester.Find("manage-library.dialog")
		if !present || dialog.W != float32(min(640, width-48)) {
			t.Fatalf("viewport %d: dialog width = %.1f (found=%t)", width, dialog.W, present)
		}
		for _, label := range []string{"Target runtime", "Deployment method"} {
			control, ok := tester.AccessByRole(ui.RolePopUpButton, label)
			left := control.Bounds.X - dialog.X
			right := dialog.X + dialog.W - (control.Bounds.X + control.Bounds.W)
			if !ok || left < 20 || left > 24 || right < 20 || right > 24 || control.Bounds.H != 32 {
				t.Errorf("viewport %d: %s bounds = %+v; want 32px-tall field within panel insets (found=%t)", width, label, control.Bounds, ok)
			}
		}
	}
}

func TestManageLibraryPolicyControlGap(t *testing.T) {
	id := "main"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{
		ID: id, Name: "Main", HostRuntime: "linux", TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy,
	})}}}
	for _, width := range []int{560, 1408} {
		s := NewManageLibraryState()
		s.Idle = true
		tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), s) }, width, 1600)
		runtime, runtimeOK := tester.AccessByRole(ui.RolePopUpButton, "Target runtime")
		method, methodOK := tester.AccessByRole(ui.RolePopUpButton, "Deployment method")
		gap := method.Bounds.Y - runtime.Bounds.Y - runtime.Bounds.H
		if !runtimeOK || !methodOK || gap < 20 || gap > 28 {
			t.Errorf("viewport %d: control gap = %.1f; want space for the next label (found=%t/%t)", width, gap, runtimeOK, methodOK)
		}
	}
}
