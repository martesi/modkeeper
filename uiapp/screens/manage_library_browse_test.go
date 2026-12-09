//go:build !js

package screens

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestManageLibraryBrowseShowsBreadcrumbsAndDirectoryList(t *testing.T) {
	fixture := testkit.NewFixture(t)
	browseRoot := filepath.Join(fixture.Env.Root, "browse-root")
	childPath := filepath.Join(browseRoot, "Game files")
	if err := os.MkdirAll(childPath, 0o700); err != nil {
		t.Fatal(err)
	}
	backend := uiapp.NewDesktopBackend(fixture.App, nil)
	entries, err := backend.ListDirectory(browseRoot)
	if err != nil {
		t.Fatal(err)
	}
	state := NewManageLibraryState()
	state.Adding = true
	state.BrowsePath, state.browsePathDraft = browseRoot, browseRoot
	state.BrowseEntries = entries
	open := true
	tester := ui.NewTester(func(c *ui.Context) {
		ManageLibraryDialog(c, backend, uiapp.Light(), &open, state)
	}, 900, 700)

	breadcrumb, found := tester.AccessByRole(ui.RoleButton, "Browse path "+browseRoot)
	if !found || breadcrumb.Bounds.W <= 0 || breadcrumb.Bounds.H <= 0 {
		t.Fatalf("current directory breadcrumb is missing: bounds=%+v found=%t", breadcrumb.Bounds, found)
	}
	list, found := tester.Find("manage.directory-list")
	if !found || list.W < 400 || list.H <= 0 || list.H > 192 {
		t.Fatalf("directory list must be full-width and capped at 192px: bounds=%+v found=%t", list, found)
	}
	entry, found := tester.AccessByRole(ui.RoleButton, "Open directory Game files")
	if !found || entry.Bounds.W < 400 || entry.Bounds.H < 28 {
		t.Fatalf("directory entry must render as a full-width selectable row: bounds=%+v found=%t", entry.Bounds, found)
	}
	if _, found := tester.AccessByRole(ui.RoleButton, "Select this directory"); !found {
		t.Fatal("explicit directory confirmation action is missing")
	}
	parentPath := filepath.Dir(browseRoot)
	if err := tester.Click("Browse path " + parentPath); err != nil {
		t.Fatalf("click parent breadcrumb: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		state.mu.Lock()
		path, loading := state.BrowsePath, state.BrowseLoading
		state.mu.Unlock()
		if path == parentPath && !loading {
			break
		}
		time.Sleep(time.Millisecond)
	}
	state.mu.Lock()
	gotPath := state.BrowsePath
	state.mu.Unlock()
	if gotPath != parentPath {
		t.Fatalf("breadcrumb navigation path=%q, want %q", gotPath, parentPath)
	}
	if err := tester.Click("Select this directory"); err != nil {
		t.Fatalf("confirm current directory: %v", err)
	}
	state.mu.Lock()
	selectedPath := state.GameRoot
	state.mu.Unlock()
	if selectedPath != parentPath {
		t.Fatalf("selected game path=%q, want %q", selectedPath, parentPath)
	}
}

func TestManageLibraryConfirmsOnlyTheLoadedDirectory(t *testing.T) {
	fixture := testkit.NewFixture(t)
	browseRoot := filepath.Join(fixture.Env.Root, "browse")
	destination := filepath.Join(browseRoot, "Other game")
	if err := os.MkdirAll(destination, 0o700); err != nil {
		t.Fatal(err)
	}
	backend := uiapp.NewDesktopBackend(fixture.App, nil)
	entries, err := backend.ListDirectory(browseRoot)
	if err != nil {
		t.Fatal(err)
	}
	state := NewManageLibraryState()
	state.Adding = true
	state.BrowsePath, state.browsePathDraft = browseRoot, browseRoot
	state.BrowseEntries = entries
	open := true
	tester := ui.NewTester(func(c *ui.Context) {
		ManageLibraryDialog(c, backend, uiapp.Light(), &open, state)
	}, 560, 878)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
	}
	click("Directory path")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Key(0, ui.KeyBackspace)
	if input, found := tester.AccessByRole(ui.RoleTextField, "Directory path"); !found || input.Value != "" {
		t.Fatalf("empty directory draft must remain editable: %+v, found=%t", input, found)
	}
	tester.Type(destination)
	if input, found := tester.AccessByRole(ui.RoleTextField, "Directory path"); !found || input.Value != destination {
		t.Fatalf("directory draft = %+v, found=%t, want %q", input, found, destination)
	}
	if _, found := tester.AccessByRole(ui.RoleButton, "Browse path "+browseRoot); !found {
		t.Fatal("typing changed the loaded directory breadcrumb before Go to path")
	}
	if selectButton, found := tester.AccessByRole(ui.RoleButton, "Select this directory"); !found || !selectButton.Disabled {
		t.Fatalf("confirm must stay disabled until the typed path is loaded: %+v, found=%t", selectButton, found)
	}
	click("Go to path")
	deadline := time.Now().Add(3 * time.Second)
	for {
		tester.Frame()
		_, current := tester.AccessByRole(ui.RoleButton, "Browse path "+destination)
		selectButton, found := tester.AccessByRole(ui.RoleButton, "Select this directory")
		if current && found && !selectButton.Disabled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("picker did not load %q: breadcrumb=%t, confirm=%+v, found=%t", destination, current, selectButton, found)
		}
		time.Sleep(time.Millisecond)
	}
	click("Select this directory")
	if field, ok := tester.AccessByRole(ui.RoleTextField, "Game path"); !ok || field.Value != destination {
		t.Fatalf("selected directory did not appear in Game path: %+v, found=%t, want %q", field, ok, destination)
	}
}

func TestManageLibraryCurrentBreadcrumbUsesSelectedTheme(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Current folder")
	for _, tc := range []struct {
		name  string
		theme uiapp.Theme
	}{{"light", uiapp.Light()}, {"dark", uiapp.Dark()}} {
		t.Run(tc.name, func(t *testing.T) {
			state := NewManageLibraryState()
			state.Adding = true
			state.BrowsePath, state.browsePathDraft = path, path
			backend := &libraryBackend{}
			open := true
			theme := uiapp.MKMyGoTheme(tc.theme)
			tester := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(theme)
				ManageLibraryDialog(c, backend, tc.theme, &open, state)
			}, 900, 700)

			label := "Browse path " + path
			crumb, ok := tester.AccessByRole(ui.RoleButton, label)
			if !ok || !crumb.Focusable || crumb.Bounds.W < 8 {
				t.Fatalf("current breadcrumb is not keyboard accessible: %+v, found=%t", crumb, ok)
			}
			bounds := crumb.Bounds
			pixel := tester.Image().RGBAAt(int(bounds.X)+3, int(bounds.Y+bounds.H/2))
			if pixel.R != theme.Accent.R || pixel.G != theme.Accent.G || pixel.B != theme.Accent.B {
				t.Fatalf("selected background = %v, want theme accent %v", pixel, theme.Accent)
			}
			for range 24 {
				if tester.Focused(label) {
					break
				}
				tester.Key(0, ui.KeyTab)
			}
			if !tester.Focused(label) {
				t.Fatal("Tab did not reach the current breadcrumb")
			}
			tester.Key(0, ui.KeyEnter)
			if !tester.Focused(label) || state.BrowsePath != path || state.GameRoot != "" || state.BrowseLoading {
				t.Fatal("activating the current breadcrumb must keep focus and leave the folder unconfirmed")
			}
		})
	}
}
