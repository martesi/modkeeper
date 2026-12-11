package screens

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

type partialSettingsBackend struct {
	*libraryBackend
	policyStarted chan models.SetDeploymentPolicyInput
	policyRelease <-chan struct{}
	failure       error
}

func (b *partialSettingsBackend) RenameLibrary(input models.RenameLibraryInput) (*models.LibraryWorkspace, error) {
	b.mu.Lock()
	for _, entry := range b.workspace.Libraries {
		if entry.Summary != nil && entry.Summary.ID == input.LibraryID {
			entry.Summary.Name = input.Name
			break
		}
	}
	b.mu.Unlock()
	return b.GetLibraryWorkspace()
}

func (b *partialSettingsBackend) SetDeploymentPolicy(input models.SetDeploymentPolicyInput) (*models.LibraryWorkspace, error) {
	b.policyStarted <- input
	<-b.policyRelease
	return nil, b.failure
}

func TestManageLibraryFooterSaveReportsPartialFailure(t *testing.T) {
	id := "main"
	release := make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	defer finish()
	policyErr := errors.New("policy storage unavailable")
	b := &partialSettingsBackend{
		libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{
			ActiveLibraryID: &id,
			Libraries: []models.LibraryEntry{
				models.SummaryEntry(models.LibrarySummary{ID: id, Name: "Main", TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy}),
				models.SummaryEntry(models.LibrarySummary{ID: "other", Name: "Other"}),
			},
		}},
		policyStarted: make(chan models.SetDeploymentPolicyInput, 1),
		policyRelease: release,
		failure:       policyErr,
	}
	state := NewManageLibraryState()
	state.Idle = true
	completed := make(chan error, 1)
	state.SetAsyncCompletionHookForTesting(func(operation string, err error) {
		if operation != "save-settings" {
			t.Errorf("unexpected operation %q", operation)
		}
		completed <- err
	})
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), state) }, 960, 720)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Rename Main")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("Renamed")
	click("Target runtime")
	tester.Key(0, ui.KeyHome)
	tester.Key(0, ui.KeyEnter)

	click("Other")
	if activate, ok := tester.AccessByRole(ui.RoleButton, "Activate"); !ok || !activate.Disabled {
		t.Fatalf("Activate must be disabled while a library has unsaved changes: %+v", activate)
	}
	click("Main")
	click("Save")
	select {
	case policy := <-b.policyStarted:
		if policy.LibraryID != id || policy.TargetRuntime != models.TargetWindows {
			t.Fatalf("Save sent an unexpected policy: %+v", policy)
		}
	case <-time.After(time.Second):
		t.Fatal("Save did not reach the settings backend")
	}
	workspace, err := b.GetLibraryWorkspace()
	if err != nil || workspace.Libraries[0].Summary.Name != "Renamed" {
		t.Fatalf("Save must persist the name before the policy: workspace=%+v err=%v", workspace, err)
	}
	tester.Frame()
	if save, ok := tester.AccessByRole(ui.RoleButton, "Saving…"); !ok || !save.Disabled {
		t.Fatalf("Save must block repeat submissions while pending: %+v", save)
	}
	click("Other")
	if activate, ok := tester.AccessByRole(ui.RoleButton, "Activate"); !ok || !activate.Disabled {
		t.Fatalf("Activate must be disabled while Save is in progress: %+v", activate)
	}
	finish()
	select {
	case err := <-completed:
		if !errors.Is(err, policyErr) {
			t.Fatalf("completion error = %v, want %v", err, policyErr)
		}
	case <-time.After(time.Second):
		t.Fatal("Save did not complete")
	}
	tester.Frame()
	if !tester.HasText("Name saved. Deployment policy not saved.") || !tester.HasText(policyErr.Error()) {
		t.Fatalf("Save must report the partial failure: %q", tester.Texts())
	}
	workspace, err = b.GetLibraryWorkspace()
	if err != nil || *workspace.ActiveLibraryID != id || workspace.Libraries[0].Summary.TargetRuntime != models.TargetLinux {
		t.Fatalf("Save must not change the active library or failed policy: workspace=%+v err=%v", workspace, err)
	}
}

func TestManageLibraryRefreshPreservesOnlyEditedSettings(t *testing.T) {
	id := "main"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{
		ActiveLibraryID: &id,
		Libraries: []models.LibraryEntry{
			models.SummaryEntry(models.LibrarySummary{ID: id, Name: "Main", TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy}),
			models.SummaryEntry(models.LibrarySummary{ID: "other", Name: "Other"}),
		},
	}}
	state := NewManageLibraryState()
	state.Idle = true
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), state) }, 960, 720)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	refresh := func(name string) {
		b.mu.Lock()
		b.workspace.Libraries[0].Summary.Name = name
		b.workspace.Libraries[0].Summary.TargetRuntime = models.TargetWindows
		b.workspace.Libraries[0].Summary.DeploymentMethod = models.DeploymentMethodLink
		b.mu.Unlock()
		tester.Frame()
	}
	click("Other")
	refresh("External edit")
	if activate, ok := tester.AccessByRole(ui.RoleButton, "Activate"); !ok || activate.Disabled {
		t.Fatalf("External changes must not create a local draft: %+v", activate)
	}
	click("External edit")
	for _, field := range []struct {
		role        ui.Role
		name, value string
	}{
		{ui.RoleTextField, "Rename External edit", "External edit"},
		{ui.RolePopUpButton, "Target runtime", "Windows"},
		{ui.RolePopUpButton, "Deployment method", "Symbolic link"},
	} {
		if control, ok := tester.AccessByRole(field.role, field.name); !ok || control.Value != field.value {
			t.Fatalf("Untouched %q must follow the saved snapshot: %+v", field.name, control)
		}
	}
	if save, ok := tester.AccessByRole(ui.RoleButton, "Save"); !ok || !save.Disabled {
		t.Fatalf("Save must remain disabled without local edits: %+v", save)
	}
	click("Rename External edit")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("My edit")
	click("Other")
	refresh("Second external edit")
	if activate, ok := tester.AccessByRole(ui.RoleButton, "Activate"); !ok || !activate.Disabled {
		t.Fatalf("A real local edit must still block activation: %+v", activate)
	}
	click("Second external edit")
	if name, ok := tester.AccessByRole(ui.RoleTextField, "Rename Second external edit"); !ok || name.Value != "My edit" {
		t.Fatalf("Refresh must keep an edited draft: %+v", name)
	}
}
