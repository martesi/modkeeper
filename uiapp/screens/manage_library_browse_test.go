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

func TestManageLibraryBrowseShowsOnePathAndDirectoryList(t *testing.T) {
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

	field, found := tester.AccessByRole(ui.RoleTextField, "Game path")
	if !found || field.Value != browseRoot || field.Bounds.W <= 0 {
		t.Fatalf("Game path did not show the loaded directory: %+v found=%t", field, found)
	}
	if _, duplicate := tester.AccessByRole(ui.RoleTextField, "Directory path"); duplicate {
		t.Fatal("the explorer must not add a second path field")
	}
	list, found := tester.Find("manage.directory-list")
	if !found || list.W < 400 || list.H <= 0 || list.H > 194 {
		t.Fatalf("directory list must be full-width and capped at 194px: bounds=%+v found=%t", list, found)
	}
	entry, found := tester.AccessByRole(ui.RoleButton, "Open directory Game files")
	if !found || entry.Bounds.W < 400 || entry.Bounds.H < 28 {
		t.Fatalf("directory entry must render as a full-width selectable row: bounds=%+v found=%t", entry.Bounds, found)
	}
	parent, found := tester.AccessByRole(ui.RoleButton, "Parent directory")
	if !found || parent.Bounds.Y < list.Y || parent.Bounds.Y+parent.Bounds.H > entry.Bounds.Y || parent.Bounds.W < 400 {
		t.Fatalf("parent must be the first row inside the directory list: parent=%+v entry=%+v list=%+v found=%t", parent.Bounds, entry.Bounds, list, found)
	}
	if _, found := tester.AccessByRole(ui.RoleButton, "Select this directory"); !found {
		t.Fatal("explicit directory confirmation action is missing")
	}
	parentPath := filepath.Dir(browseRoot)
	if err := tester.Click("Parent directory"); err != nil {
		t.Fatalf("click parent folder row: %v", err)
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
		t.Fatalf("parent navigation path=%q, want %q", gotPath, parentPath)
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
	click("Game path")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Key(0, ui.KeyBackspace)
	if input, found := tester.AccessByRole(ui.RoleTextField, "Game path"); !found || input.Value != "" {
		t.Fatalf("empty directory draft must remain editable: %+v, found=%t", input, found)
	}
	tester.Type(destination)
	if input, found := tester.AccessByRole(ui.RoleTextField, "Game path"); !found || input.Value != destination {
		t.Fatalf("directory draft = %+v, found=%t, want %q", input, found, destination)
	}
	state.mu.Lock()
	loaded := state.BrowsePath
	state.mu.Unlock()
	if loaded != browseRoot {
		t.Fatal("typing changed the loaded directory before submit")
	}
	if create, found := tester.AccessByRole(ui.RoleButton, "Create library"); !found || !create.Disabled {
		t.Fatalf("create must wait for directory selection: %+v, found=%t", create, found)
	}
	if selectButton, found := tester.AccessByRole(ui.RoleButton, "Select this directory"); !found || !selectButton.Disabled {
		t.Fatalf("confirm must stay disabled until the typed path is loaded: %+v, found=%t", selectButton, found)
	}
	tester.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(3 * time.Second)
	for {
		tester.Frame()
		field, current := tester.AccessByRole(ui.RoleTextField, "Game path")
		selectButton, found := tester.AccessByRole(ui.RoleButton, "Select this directory")
		if current && field.Value == destination && found && !selectButton.Disabled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("picker did not load %q: field=%t, confirm=%+v, found=%t", destination, current, selectButton, found)
		}
		time.Sleep(time.Millisecond)
	}
	click("Select this directory")
	if field, ok := tester.AccessByRole(ui.RoleTextField, "Game path"); !ok || field.Value != destination {
		t.Fatalf("selected directory did not appear in Game path: %+v, found=%t, want %q", field, ok, destination)
	}
}

func TestManageLibraryCloseBrowseKeepsConfirmedPath(t *testing.T) {
	fixture := testkit.NewFixture(t)
	browseRoot := filepath.Join(fixture.Env.Root, "current")
	confirmed := fixture.Env.GameRoot
	s := NewManageLibraryState()
	s.Adding, s.GameRoot = true, confirmed
	s.BrowsePath, s.browsePathDraft = browseRoot, filepath.Join(browseRoot, "unconfirmed")
	backend := uiapp.NewDesktopBackend(fixture.App, nil)
	tester := ui.NewTester(func(c *ui.Context) {
		ManageLibraryViewWithState(c, backend, uiapp.Light(), s)
	}, 900, 700)
	if err := tester.Click("Browse game path"); err != nil {
		t.Fatal(err)
	}
	gamePath, found := tester.AccessByRole(ui.RoleTextField, "Game path")
	if !found || gamePath.Value != confirmed || s.GameRoot != confirmed || s.BrowsePath != "" {
		t.Fatalf("closing Browse must return to the confirmed Game path: field=%+v, found=%t, path=%q, browse=%q", gamePath, found, s.GameRoot, s.BrowsePath)
	}
	if _, open := tester.AccessByRole(ui.RoleButton, "Select this directory"); open {
		t.Fatal("directory controls remained after closing Browse")
	}
}
