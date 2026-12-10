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

func TestManageLibraryNarrowFooterFollowsPolicy(t *testing.T) {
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
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), s) }, 560, 1600)
	save, saveOK := tester.AccessByRole(ui.RoleButton, "Save deployment policy")
	rebuild, rebuildOK := tester.AccessByRole(ui.RoleButton, "Rebuild Cache")
	gap := rebuild.Bounds.Y - (save.Bounds.Y + save.Bounds.H)
	t.Logf("narrow footer gap = %.1f px", gap)
	if !saveOK || !rebuildOK || gap < 0 || gap > 160 {
		t.Fatalf("narrow footer gap = %.1f px (save=%+v, rebuild=%+v); expected visible footer geometry", gap, save.Bounds, rebuild.Bounds)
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
