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
	state.BrowsePath = browseRoot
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
