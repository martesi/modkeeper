package screens

import (
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

type fixtureHostPicker struct {
	submitted chan models.InstallModArchivesInput
}

func (b fixtureHostPicker) ListHostImportDirectory(path string) (uiapp.HostImportDirectory, error) {
	if path == "" {
		path = "home"
	}
	return uiapp.HostImportDirectory{
		Available: true, Root: "/", Path: path,
		Entries: []uiapp.DirectoryEntry{{Name: "mods", IsDir: true}, {Name: "extra.zip"}},
	}, nil
}

func (b fixtureHostPicker) InstallHostModPaths(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	b.submitted <- input
	return &models.OperationAccepted{
		Accepted:        true,
		ClientAttemptID: input.ClientAttemptID, ExecutionID: "fixture-execution",
	}, nil
}

func TestHostPickerSubmitsFoldersAndArchivesAsPaths(t *testing.T) {
	backend := fixtureHostPicker{submitted: make(chan models.InstallModArchivesInput, 1)}
	picker := &HostPicker{Backend: backend, State: uiapp.NewEventBus().SessionState()}
	tester := ui.NewTester(func(c *ui.Context) {
		if ui.Button(c, "Add Mod").Clicked() {
			picker.Open("fixture-library", c.Invalidate)
		}
		picker.View(c, uiapp.Light())
	}, 1000, 800)
	click := func(label string) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for {
			tester.Frame()
			if button, ok := tester.AccessByRole(ui.RoleButton, label); ok && !button.Disabled {
				if err := tester.Click(label); err == nil {
					return
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("missing %q in %q", label, tester.Texts())
			}
			runtime.Gosched()
		}
	}
	click("Add Mod")
	click("Parent folder")
	click("Add mods")
	click("Add extra.zip")
	click("Add 2 mods")
	select {
	case got := <-backend.submitted:
		if got.LibraryID != "fixture-library" || !reflect.DeepEqual(got.ArchivePaths, []string{"mods", "extra.zip"}) {
			t.Fatalf("submitted paths = %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("picker did not submit host paths")
	}
}
