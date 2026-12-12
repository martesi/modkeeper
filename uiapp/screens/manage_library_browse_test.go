//go:build !js

package screens

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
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
	state.Adding, state.webBrowseOpen = true, true
	state.BrowsePath, state.browsePathDraft = browseRoot, browseRoot
	state.BrowseEntries = entries
	open := true
	tester := ui.NewTester(func() {
		ManageLibraryDialog(backend, uiapp.Light(), &open, state)
	}, 900, 700)

	field, found := tester.AccessByRole(ui.RoleTextField, "Game path")
	if !found || field.Value != browseRoot || field.Bounds.W <= 0 {
		t.Fatalf("Game path did not show the loaded directory: %+v found=%t", field, found)
	}
	if _, duplicate := tester.AccessByRole(ui.RoleTextField, "Directory path"); duplicate {
		t.Fatal("the explorer must not add a second path field")
	}
	list, found := tester.Find("Directory list")
	if !found || list.W < 400 || list.H <= 0 || list.H > 194 {
		t.Fatalf("directory list must be full-width and capped at 194px: bounds=%+v found=%t", list, found)
	}
	entry, found := tester.AccessByRole(ui.RoleButton, "Open directory Game files")
	if !found || entry.Bounds.W < 400 || entry.Bounds.H < 28 {
		t.Fatalf("directory entry must render as a full-width selectable row: bounds=%+v found=%t", entry.Bounds, found)
	}
	parent, found := tester.AccessByRole(ui.RoleButton, "Parent folder")
	if !found || parent.Bounds.Y < list.Y || parent.Bounds.Y+parent.Bounds.H > entry.Bounds.Y || parent.Bounds.W < 400 {
		t.Fatalf("parent must be the first row inside the directory list: parent=%+v entry=%+v list=%+v found=%t", parent.Bounds, entry.Bounds, list, found)
	}
	if _, found := tester.AccessByRole(ui.RoleButton, "Select this directory"); !found {
		t.Fatal("explicit directory confirmation action is missing")
	}
	parentPath := filepath.Dir(browseRoot)
	if err := tester.Click("Parent folder"); err != nil {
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
	waitForBrowseState(t, tester, state, func(s *ManageLibraryState) bool { return s.GameRoot == parentPath })
	state.mu.Lock()
	selectedPath := state.GameRoot
	state.mu.Unlock()
	if selectedPath != parentPath {
		t.Fatalf("selected game path=%q, want %q", selectedPath, parentPath)
	}
}

func TestManageLibraryTypedPickerSeparatesNavigationAndSelection(t *testing.T) {
	fixture := testkit.NewFixture(t)
	destination := filepath.Join(fixture.Env.Root, "Other game")
	if err := os.MkdirAll(destination, 0o700); err != nil {
		t.Fatal(err)
	}
	state := NewManageLibraryState()
	state.Adding, state.GameRoot = true, fixture.Env.GameRoot
	backend := uiapp.NewDesktopBackend(fixture.App, nil)
	tester := ui.NewTester(func() {
		ManageLibraryViewWithState(backend, uiapp.Light(), state)
	}, 560, 878)

	typeManageGamePath(t, tester, destination)
	tester.Key(0, ui.KeyEnter)
	waitForBrowseState(t, tester, state, func(s *ManageLibraryState) bool {
		return s.webBrowseOpen && !s.BrowseLoading && s.BrowsePath == destination && s.GameRoot == fixture.Env.GameRoot
	})
	if _, found := tester.AccessByRole(ui.RoleButton, "Go to path"); found {
		t.Fatal("typed navigation retained the obsolete Go button")
	}
	typeManageGamePath(t, tester, filepath.Join(destination, "missing"))
	if err := tester.Click("Select this directory"); err != nil {
		t.Fatal(err)
	}
	waitForBrowseState(t, tester, state, func(s *ManageLibraryState) bool {
		return s.webBrowseOpen && !s.BrowseLoading && s.BrowseError != "" && s.GameRoot == fixture.Env.GameRoot
	})
	if create, ok := tester.AccessByRole(ui.RoleButton, "Create library"); !ok || !create.Disabled {
		t.Fatalf("invalid selection enabled creation: %+v", create)
	}
	typeManageGamePath(t, tester, destination)
	if err := tester.Click("Select this directory"); err != nil {
		t.Fatal(err)
	}
	waitForBrowseState(t, tester, state, func(s *ManageLibraryState) bool {
		return !s.webBrowseOpen && s.GameRoot == destination
	})
	if field, ok := tester.AccessByRole(ui.RoleTextField, "Game path"); !ok || field.Value != destination {
		t.Fatalf("selected directory did not appear in Game path: %+v, found=%t", field, ok)
	}
}

func TestManageLibraryIgnoresObsoleteDirectoryConfirmation(t *testing.T) {
	for _, action := range []string{"edit", "close Browse", "close Manage"} {
		t.Run(action, func(t *testing.T) {
			state := NewManageLibraryState()
			state.Adding, state.webBrowseOpen = true, true
			state.GameRoot, state.BrowsePath, state.browsePathDraft = "/confirmed", "/old", "/old"
			started, release := make(chan struct{}, 1), make(chan struct{})
			defer func() {
				select {
				case <-release:
				default:
					close(release)
				}
			}()
			contexts := make(chan context.Context, 1)
			backend := &observedManageDirectoryRead{
				directoryLibraryBackend: &directoryLibraryBackend{
					libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{}},
					started:        started, release: release,
				},
				contexts: contexts,
			}
			done := make(chan string, 1)
			state.SetAsyncCompletionHookForTesting(func(operation string, _ error) { done <- operation })
			open := true
			tester := ui.NewTester(func() {
				ManageLibraryDialog(backend, uiapp.Light(), &open, state)
			}, 800, 700)
			if err := tester.Click("Select this directory"); err != nil {
				t.Fatal(err)
			}
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("directory check did not start")
			}
			read := <-contexts
			if deadline, ok := read.Deadline(); !ok || time.Until(deadline) > webPickerReadTimeout {
				t.Fatal("Manage directory check has no bounded deadline")
			}
			switch action {
			case "edit":
				typeManageGamePath(t, tester, "/lat")
				if !tester.Focused("Game path") {
					t.Fatal("canceling a pending read must keep focus on the path being edited")
				}
				tester.Type("est")
			case "close Browse":
				if err := tester.Click("Browse game path"); err != nil {
					t.Fatal(err)
				}
			case "close Manage":
				tester.Key(0, ui.KeyEscape)
				if open {
					t.Fatal("Escape did not close Manage")
				}
			}
			select {
			case <-read.Done():
			case <-time.After(time.Second):
				t.Fatal("superseded Manage directory check was not canceled")
			}
			close(release)
			select {
			case operation := <-done:
				if operation != "select-directory" {
					t.Fatalf("unexpected completed operation: %q", operation)
				}
			case <-time.After(time.Second):
				t.Fatal("pending directory check did not finish")
			}
			state.mu.Lock()
			defer state.mu.Unlock()
			if state.GameRoot != "/confirmed" || state.BrowseLoading || state.webBrowseOpen != (action == "edit") {
				t.Fatalf("obsolete check changed the picked path or dialog state: path=%q open=%t loading=%t", state.GameRoot, state.webBrowseOpen, state.BrowseLoading)
			}
			if action == "edit" && state.browsePathDraft != "/latest" {
				t.Fatalf("obsolete check replaced the new draft: %q", state.browsePathDraft)
			}
		})
	}
}

type observedManageDirectoryRead struct {
	*directoryLibraryBackend
	contexts chan context.Context
}

func (b *observedManageDirectoryRead) ListDirectoryContext(ctx context.Context, path string) ([]uiapp.DirectoryEntry, error) {
	b.contexts <- ctx
	return b.ListDirectory(path) // Intentionally returns late to test the stale-result guard too.
}

func typeManageGamePath(t *testing.T, tester *ui.Tester, value string) {
	t.Helper()
	if err := tester.Click("Game path"); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type(value)
}

func waitForBrowseState(t *testing.T, tester *ui.Tester, state *ManageLibraryState, ready func(*ManageLibraryState) bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		state.mu.Lock()
		ok := ready(state)
		state.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("directory picker did not finish the requested transition: %q", tester.Texts())
}

func TestManageLibraryCloseBrowseKeepsConfirmedPath(t *testing.T) {
	fixture := testkit.NewFixture(t)
	browseRoot := filepath.Join(fixture.Env.Root, "current")
	confirmed := fixture.Env.GameRoot
	s := NewManageLibraryState()
	s.Adding, s.webBrowseOpen, s.GameRoot = true, true, confirmed
	s.BrowsePath, s.browsePathDraft = browseRoot, filepath.Join(browseRoot, "unconfirmed")
	backend := uiapp.NewDesktopBackend(fixture.App, nil)
	tester := ui.NewTester(func() {
		ManageLibraryViewWithState(backend, uiapp.Light(), s)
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
