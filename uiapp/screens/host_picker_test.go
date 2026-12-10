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

func TestHostPickerDialogKeepsActionsVisible(t *testing.T) {
	for _, size := range []struct{ width, height int }{{1280, 1024}, {560, 480}} {
		picker := &HostPicker{
			open: true, root: "/", directory: "home",
			selected: []string{"home/extra.zip"},
			entries:  []uiapp.DirectoryEntry{{Name: "extra.zip"}, {Name: "mods", IsDir: true}},
		}
		tester := ui.NewTester(func(c *ui.Context) { picker.View(c, uiapp.Light()) }, size.width, size.height)
		panel, found := tester.AccessByRole(ui.RoleDialog, "Add Mod")
		if !found || panel.Bounds.W != float32(min(640, size.width-48)) ||
			panel.Bounds.Y < 16 || panel.Bounds.Y+panel.Bounds.H > float32(size.height-16) {
			t.Fatalf("%+v: Add Mod panel bounds = %+v (found=%t)", size, panel.Bounds, found)
		}
		for _, label := range []string{"Close Add Mod", "Cancel", "Add 1 mod"} {
			action, ok := tester.AccessByRole(ui.RoleButton, label)
			if !ok || action.Offscreen || action.Bounds.W <= 0 || action.Bounds.H != 32 ||
				action.Bounds.X < panel.Bounds.X || action.Bounds.X+action.Bounds.W > panel.Bounds.X+panel.Bounds.W ||
				action.Bounds.Y < panel.Bounds.Y || action.Bounds.Y+action.Bounds.H > panel.Bounds.Y+panel.Bounds.H {
				t.Errorf("%+v: %s must stay inside the dialog; bounds=%+v (found=%t)", size, label, action.Bounds, ok)
			}
		}
	}
}

func TestHostPickerDisplayPath(t *testing.T) {
	for _, tc := range []struct{ root, relative, want string }{
		{"/", ".", "/"},
		{"/", "home/archive.zip", "/home/archive.zip"},
		{`C:\`, ".", `C:\`},
		{`C:\`, "mods/archive.zip", `C:\mods\archive.zip`},
	} {
		if got := hostPickerDisplayPath(tc.root, tc.relative); got != tc.want {
			t.Errorf("display path (%q, %q) = %q, want %q", tc.root, tc.relative, got, tc.want)
		}
	}
}
