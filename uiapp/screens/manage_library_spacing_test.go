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
		// The MyGo panel includes its 1px border on both sides; 136px is the
		// measured empty state. The Wails reference is 134px and is documented
		// separately; this test guards clipping, not exact cross-renderer parity.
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
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), s) }, 560, 1600)
	for _, tc := range []struct {
		label string
		width float32
	}{{"Target runtime", 308}, {"Deployment method", 269}} {
		control, ok := tester.AccessByRole(ui.RolePopUpButton, tc.label)
		if !ok || control.Bounds.W < tc.width || control.Bounds.W > 512 {
			t.Errorf("%s width = %.1f, want between %.1f and 512 (found=%t)", tc.label, control.Bounds.W, tc.width, ok)
		}
		if ok && (control.Bounds.H < 24 || control.Bounds.H > 40) {
			t.Errorf("%s height = %.1f, want usable 24–40px control", tc.label, control.Bounds.H)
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
		// The headless tester's fallback font measures 2px shorter than the
		// browser font; the real browser gap is checked against Wails too.
		if !runtimeOK || !methodOK || gap < 30 || gap > 32 {
			t.Errorf("viewport %d: control gap = %.1f, want 30–32 (found=%t/%t)", width, gap, runtimeOK, methodOK)
		}
	}
}
