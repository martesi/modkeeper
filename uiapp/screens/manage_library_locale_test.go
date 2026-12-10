package screens

import (
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

type localePolicyBackend struct {
	*libraryBackend
	saved chan models.SetDeploymentPolicyInput
}

func (b *localePolicyBackend) SetDeploymentPolicy(input models.SetDeploymentPolicyInput) (*models.LibraryWorkspace, error) {
	b.saved <- input
	return b.workspace, nil
}

func TestManageLibraryChangesLocaleWithoutChangingPolicyValues(t *testing.T) {
	const id = "game"
	active := id
	backend := &localePolicyBackend{
		libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{
			ActiveLibraryID: &active,
			Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{
				ID: id, Name: "Fixture library", TargetRuntime: models.TargetWindows,
				DeploymentMethod: models.DeploymentMethodCopyFirst,
			})},
		}},
		saved: make(chan models.SetDeploymentPolicyInput, 1),
	}
	state := NewManageLibraryState()
	state.Idle = true
	tester := ui.NewTester(func(c *ui.Context) {
		ManageLibraryViewWithState(c, backend, uiapp.Light(), state)
	}, 1000, 900)
	tester.SetLocale("en")
	if runtime, ok := tester.AccessByRole(ui.RolePopUpButton, "Target runtime"); !ok || runtime.Value != "Windows" ||
		!tester.HasText("Manage Library") {
		t.Fatalf("missing English Manage Library and Windows control: %+v, found=%v", runtime, ok)
	}

	tester.SetLocale(i18n.PseudoAccents)
	translated := locales.In(i18n.PseudoAccents)
	if _, found := tester.Find(translated.LibraryManageFormA11y()); !found {
		t.Fatal("locale switch did not update the library form's accessible label")
	}
	runtimeLabel := translated.LibraryManageTargetRuntime()
	runtime, ok := tester.AccessByRole(ui.RolePopUpButton, runtimeLabel)
	if !ok || runtime.Value == "Windows" || runtime.Value != translated.LibraryManageWindowsRuntime() ||
		tester.HasText("Manage Library") || !tester.HasText(translated.LibraryManageDialogTitle()) ||
		!tester.HasText("Fixture library") {
		t.Fatalf("locale switch did not update the title and runtime labels or changed the library name: %+v, found=%v, text=%q", runtime, ok, tester.Texts())
	}
	if got := state.RuntimeDrafts[id]; got != string(models.TargetWindows) {
		t.Fatalf("locale switch changed the runtime value to %q", got)
	}
	if err := tester.Click(runtimeLabel); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	runtime, ok = tester.AccessByRole(ui.RolePopUpButton, runtimeLabel)
	if !ok || runtime.Expanded || runtime.Value != translated.LibraryManageLinuxRuntime() {
		t.Fatalf("keyboard did not select translated Linux: %+v, found=%v", runtime, ok)
	}
	if err := tester.Click(translated.LibraryManageSaveDeploymentPolicy()); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-backend.saved:
		if got.LibraryID != id || got.TargetRuntime != models.TargetLinux || got.DeploymentMethod != models.DeploymentMethodCopyFirst {
			t.Fatalf("backend received translated or changed values: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("saving the translated selection did not reach the backend")
	}
}
