package screens

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

type asyncLibraryBackend struct {
	*libraryBackend
	mu   sync.Mutex
	done chan struct{}
	once sync.Once
}

type directoryLibraryBackend struct {
	*libraryBackend
	mu      sync.Mutex
	paths   []string
	started chan struct{}
	release chan struct{}
	entries []uiapp.DirectoryEntry
	listErr error
	homeErr error
}

func (b *directoryLibraryBackend) HomeDirectory() (string, error) {
	if b.homeErr != nil {
		return "", b.homeErr
	}
	return "/home/test", nil
}
func (b *directoryLibraryBackend) ListDirectory(path string) ([]uiapp.DirectoryEntry, error) {
	b.mu.Lock()
	b.paths = append(b.paths, path)
	b.mu.Unlock()
	if b.started != nil {
		select {
		case b.started <- struct{}{}:
		default:
		}
	}
	if b.release != nil {
		<-b.release
	}
	return b.entries, b.listErr
}

type sessionLibraryBackend struct {
	*libraryBackend
	state       *uiapp.SessionState
	rebuildCall chan struct{}
}

func (b *sessionLibraryBackend) SessionState() *uiapp.SessionState { return b.state }
func (b *sessionLibraryBackend) RebuildLibraryCache(models.RebuildLibraryCacheInput) (*models.OperationAccepted, error) {
	if b.rebuildCall != nil {
		b.rebuildCall <- struct{}{}
	}
	return &models.OperationAccepted{Accepted: true}, nil
}

func (b *asyncLibraryBackend) finish() { b.once.Do(func() { close(b.done) }) }
func (b *asyncLibraryBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	workspace, err := b.libraryBackend.GetLibraryWorkspace()
	if err != nil || workspace == nil {
		return workspace, err
	}
	data, err := json.Marshal(workspace)
	if err != nil {
		return nil, err
	}
	var copy models.LibraryWorkspace
	if err := json.Unmarshal(data, &copy); err != nil {
		return nil, err
	}
	return &copy, nil
}
func (b *asyncLibraryBackend) CreateLibrary(input models.CreateLibraryInput) (*models.LibraryWorkspace, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.libraryBackend.CreateLibrary(input)
}
func (b *asyncLibraryBackend) ActivateLibrary(input models.ActivateLibraryInput) (*models.LibraryWorkspace, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.finish()
	return b.libraryBackend.ActivateLibrary(input)
}
func (b *asyncLibraryBackend) DeleteLibrary(input models.DeleteLibraryInput) (*models.LibraryWorkspace, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.finish()
	return b.libraryBackend.DeleteLibrary(input)
}
func (b *asyncLibraryBackend) OpenPath(path string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.finish()
	return b.libraryBackend.OpenPath(path)
}

func TestManageLibraryShowsRegisteredLibrary(t *testing.T) {
	id := "lib"
	b := &asyncLibraryBackend{libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{ID: id, Name: "Main", GameRoot: "/game", LibraryRoot: "/mods"})}}}, done: make(chan struct{})}
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryView(c, b, uiapp.Light()) }, 800, 600)
	if !tester.HasText("Manage Library") || !tester.HasText("Main") {
		t.Fatalf("missing library management content: %q", tester.Texts())
	}
}

func TestManageLibraryCreateShowsLabelsAtNarrowWidth(t *testing.T) {
	b := &libraryBackend{workspace: &models.LibraryWorkspace{}}
	open := true
	state := NewManageLibraryState()
	const width = 560
	tester := ui.NewTester(func(c *ui.Context) {
		ManageLibraryDialog(c, b, uiapp.Light(), &open, state)
	}, 1200, 800)
	tester.SetSize(width, 600)
	closeButton, hasClose := tester.AccessByRole(ui.RoleButton, "Close manage library")
	if !hasClose || closeButton.Bounds.W <= 0 || closeButton.Bounds.H <= 0 || closeButton.Bounds.X < 0 || closeButton.Bounds.Y < 0 || closeButton.Bounds.X+closeButton.Bounds.W > width || closeButton.Bounds.Y+closeButton.Bounds.H > 600 {
		t.Errorf("close button must be fully inside the narrow viewport: bounds=%+v present=%t", closeButton.Bounds, hasClose)
	}
	if err := tester.Click("Add library"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Game path", "Library name"} {
		label, hasLabel := tester.Find(name)
		input, hasInput := tester.AccessByRole(ui.RoleTextField, name)
		if !hasLabel || !hasInput || label.H <= 0 || label.Y+label.H > input.Bounds.Y ||
			input.Bounds.X < 0 || input.Bounds.W <= 0 || input.Bounds.X+input.Bounds.W > width {
			t.Errorf("%s: visible label above a named input within the dialog; label=%+v present=%t, input=%+v present=%t",
				name, label, hasLabel, input.Bounds, hasInput)
		}
	}
	for _, name := range []string{"Browse game path", "Create library"} {
		button, ok := tester.AccessByRole(ui.RoleButton, name)
		if !ok || button.Bounds.W < 100 || button.Bounds.X < 0 || button.Bounds.X+button.Bounds.W > width {
			t.Errorf("%s button must fit in the dialog: bounds=%+v present=%t", name, button.Bounds, ok)
		}
	}
}

func TestManageLibraryCloseTargetIsUsableAtNarrowWidth(t *testing.T) {
	b := &libraryBackend{workspace: &models.LibraryWorkspace{}}
	open := true
	tester := ui.NewTester(func(c *ui.Context) {
		ManageLibraryDialog(c, b, uiapp.Light(), &open, NewManageLibraryState())
	}, 560, 600)
	closeButton, found := tester.AccessByRole(ui.RoleButton, "Close manage library")
	if !found || closeButton.Bounds.W < 32 || closeButton.Bounds.H < 32 ||
		closeButton.Bounds.X < 0 || closeButton.Bounds.Y < 0 ||
		closeButton.Bounds.X+closeButton.Bounds.W > 560 || closeButton.Bounds.Y+closeButton.Bounds.H > 600 {
		t.Fatalf("close target must be at least 32×32 and stay in the viewport: bounds=%+v found=%t", closeButton.Bounds, found)
	}
}

func TestManageLibraryCreateAndActivate(t *testing.T) {
	b := &asyncLibraryBackend{libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{Libraries: []models.LibraryEntry{}}}, done: make(chan struct{})}
	state := NewManageLibraryState()
	state.GameRoot = "/tmp/game"
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), state) }, 800, 700)
	if err := tester.Click("Add library"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Create library"); err != nil {
		t.Fatal(err)
	}
	<-b.done
	if b.createCalls != 1 || b.activateCalls != 1 {
		t.Fatalf("create=%d activate=%d; want one each", b.createCalls, b.activateCalls)
	}
}

func TestManageLibraryDeleteFilesResetsOnOpen(t *testing.T) {
	s := NewManageLibraryState()
	s.DeleteFiles = true
	s.ConfirmDelete = true
	s.Selected = "library-to-delete"
	s.Open()
	if s.DeleteFiles || s.ConfirmDelete || s.Selected != "" {
		t.Fatal("delete confirmation state was not reset on open")
	}
}

func TestManageLibraryUnreadableEntryRemoveIsNonDestructive(t *testing.T) {
	b := &asyncLibraryBackend{libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{Libraries: []models.LibraryEntry{models.StubEntry("/unreadable")}}}, done: make(chan struct{})}
	s := NewManageLibraryState()
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), s) }, 800, 700)
	if err := tester.Click("Remove entry /unreadable"); err != nil {
		t.Fatal(err)
	}
	<-b.done
	if len(b.deletions) != 1 || b.deletions[0].DeleteFiles {
		t.Fatalf("stub removal was destructive: %+v", b.deletions)
	}
}

func TestManageLibraryPolicyRequiresKnownIdleActiveLibrary(t *testing.T) {
	id := "lib"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{ID: id, Name: "Main", HostRuntime: "linux", TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy})}}}
	s := NewManageLibraryState()
	s.Busy = true
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), s) }, 900, 700)
	if save, ok := tester.AccessByRole(ui.RoleButton, "Save deployment policy"); !ok || !save.Disabled {
		t.Fatal("policy save available while library busy")
	}
}

func TestManageLibraryPolicyRemainsDisabledWhenUncertain(t *testing.T) {
	id := "lib"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{
		ActiveLibraryID: &id,
		Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{
			ID: id, Name: "Main", HostRuntime: "linux", TargetRuntime: models.TargetLinux,
			DeploymentMethod: models.DeploymentMethodCopy, PolicyUncertain: true,
		})},
	}}
	s := NewManageLibraryState()
	s.Idle = true
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), s) }, 900, 700)
	for _, label := range []string{"Target runtime", "Deployment method", "Save deployment policy"} {
		role := ui.RolePopUpButton
		if label == "Save deployment policy" {
			role = ui.RoleButton
		}
		control, ok := tester.AccessByRole(role, label)
		if !ok || !control.Disabled {
			t.Errorf("uncertain policy control %q = %+v, found=%t; want disabled", label, control, ok)
		}
	}
}

func TestManageLibraryPolicyUsesAuthoritativeSessionIdleState(t *testing.T) {
	id := "lib"
	workspace := &models.LibraryWorkspace{ActiveLibraryID: &id, Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{ID: id, Name: "Main", HostRuntime: "linux", TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy})}}
	for _, tc := range []struct {
		name       string
		activeTask bool
		wantIdle   bool
	}{
		{name: "idle session", wantIdle: true},
		{name: "active task", activeTask: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := uiapp.NewSessionState()
			if tc.activeTask {
				if _, err := state.BeginTask("task", id, models.TaskOperationSync); err != nil {
					t.Fatal(err)
				}
			}
			b := &sessionLibraryBackend{libraryBackend: &libraryBackend{workspace: workspace}, state: state, rebuildCall: make(chan struct{}, 1)}
			s := NewManageLibraryState()
			// These stale view flags deliberately disagree with the session.
			s.Idle = !tc.wantIdle
			s.Busy = !tc.wantIdle
			tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), s) }, 900, 700)
			if runtime, ok := tester.AccessByRole(ui.RolePopUpButton, "Target runtime"); !ok || runtime.Disabled == tc.wantIdle {
				t.Fatalf("runtime control = %+v, found=%t, want idle=%t", runtime, ok, tc.wantIdle)
			}
			err := tester.Click("Rebuild Cache")
			if tc.wantIdle {
				if err != nil {
					t.Fatal(err)
				}
				select {
				case <-b.rebuildCall:
				case <-time.After(time.Second):
					t.Fatal("idle session did not allow cache rebuild")
				}
			} else {
				select {
				case <-b.rebuildCall:
					t.Fatal("active session allowed cache rebuild")
				case <-time.After(10 * time.Millisecond):
				}
			}
		})
	}
}

func TestManageLibraryBrowseDoesNotBlockFrameAndSurfacesErrors(t *testing.T) {
	b := &directoryLibraryBackend{
		libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{Libraries: []models.LibraryEntry{}}},
		started:        make(chan struct{}, 1),
		release:        make(chan struct{}),
		listErr:        errors.New("directory unavailable"),
	}
	s := NewManageLibraryState()
	s.Adding = true
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), s) }, 900, 700)
	clicked := make(chan error, 1)
	go func() { clicked <- tester.Click("Browse game path") }()
	select {
	case err := <-clicked:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("directory read blocked the UI frame")
	}
	select {
	case <-b.started:
	case <-time.After(time.Second):
		t.Fatal("directory read did not start")
	}
	if !tester.HasText("Loading directory…") {
		t.Fatal("loading state was not rendered while the read was held")
	}
	close(b.release)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("directory unavailable") {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !tester.HasText("directory unavailable") {
		t.Fatal("directory error was not surfaced")
	}
}

func TestManageLibraryBrowseSupportsEnteredAndParentPaths(t *testing.T) {
	b := &directoryLibraryBackend{
		libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{Libraries: []models.LibraryEntry{}}},
		entries:        []uiapp.DirectoryEntry{{Name: "child", IsDir: true}},
	}
	s := NewManageLibraryState()
	s.Adding = true
	s.BrowsePath, s.browsePathDraft = "/absolute", "/absolute/entered"
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), s) }, 900, 700)
	if err := tester.Click("Go to path"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		s.mu.Lock()
		loading := s.BrowseLoading
		s.mu.Unlock()
		_, current := tester.AccessByRole(ui.RoleButton, "Browse path /absolute/entered")
		if current && !loading {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if err := tester.Click("Parent directory"); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		s.mu.Lock()
		loading := s.BrowseLoading
		s.mu.Unlock()
		_, current := tester.AccessByRole(ui.RoleButton, "Browse path /absolute")
		if current && !loading {
			break
		}
		time.Sleep(time.Millisecond)
	}
	b.mu.Lock()
	paths := append([]string(nil), b.paths...)
	b.mu.Unlock()
	if len(paths) < 2 || paths[0] != "/absolute/entered" || paths[1] != "/absolute" {
		t.Fatalf("directory paths=%v", paths)
	}
}

func TestManageLibraryBrowseSurfacesHomeDirectoryError(t *testing.T) {
	b := &directoryLibraryBackend{
		libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{Libraries: []models.LibraryEntry{}}},
		homeErr:        errors.New("home unavailable"),
	}
	s := NewManageLibraryState()
	s.Adding = true
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), s) }, 900, 700)
	if err := tester.Click("Browse game path"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("home unavailable") {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("home directory error was not surfaced")
}

func TestManageLibraryCopiesPath(t *testing.T) {
	id := "lib"
	b := &asyncLibraryBackend{libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{ID: id, Name: "Main", GameRoot: "/game", LibraryRoot: "/mods"})}}}, done: make(chan struct{})}
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), NewManageLibraryState()) }, 900, 700)
	if err := tester.Click("Copy game path Main"); err != nil {
		t.Fatal(err)
	}
	if tester.Clipboard() != "/game" {
		t.Fatalf("clipboard=%q", tester.Clipboard())
	}
}

func TestManageLibraryOpensPathWhenSupported(t *testing.T) {
	id := "lib"
	b := &asyncLibraryBackend{libraryBackend: &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{ID: id, Name: "Main", GameRoot: "/game", LibraryRoot: "/mods"})}}}, done: make(chan struct{})}
	s := NewManageLibraryState()
	s.SupportsOpenPath = true
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryViewWithState(c, b, uiapp.Light(), s) }, 900, 700)
	if err := tester.Click("Open library path Main"); err != nil {
		t.Fatal(err)
	}
	<-b.done
	if len(b.openedPaths) != 1 || b.openedPaths[0] != "/mods" {
		t.Fatalf("opened paths=%v", b.openedPaths)
	}
}

func TestManageLibraryProfilesShowOneDetailWithWailsMargins(t *testing.T) {
	const active = "main"
	id := active
	b := &libraryBackend{workspace: &models.LibraryWorkspace{
		ActiveLibraryID: &id,
		Libraries: []models.LibraryEntry{
			models.SummaryEntry(models.LibrarySummary{ID: "second", Name: "Second", GameRoot: "/second/game"}),
			models.SummaryEntry(models.LibrarySummary{ID: active, Name: "Main", GameRoot: "/main/game"}),
			models.StubEntry("/missing"),
		},
	}}
	open := true
	state := NewManageLibraryState()
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryDialog(c, b, uiapp.Light(), &open, state) }, 1200, 800)
	tab, ok := tester.AccessByRole(ui.RoleTab, "Main")
	if !ok || !tab.Selected || tester.HasText("Create library") || !tester.HasText("/main/game") || tester.HasText("/second/game") {
		t.Fatalf("active profile must be the only initial detail: %q", tester.Texts())
	}
	if err := tester.Click("Second"); err != nil {
		t.Fatal(err)
	}
	label, hasLabel := tester.Find("Library Identity")
	rename, hasRename := tester.AccessByRole(ui.RoleTextField, "Rename Second")
	if !hasLabel || !hasRename || rename.Bounds.X-label.X < 260 || tester.HasText("/main/game") || !tester.HasText("/second/game") || b.activateCalls != 0 {
		t.Fatalf("profile selection must show only its two-column detail without activation: label=%+v, rename=%+v, text=%q", label, rename.Bounds, tester.Texts())
	}
	tester.SetSize(560, 600)
	label, hasLabel = tester.Find("Library Identity")
	rename, hasRename = tester.AccessByRole(ui.RoleTextField, "Rename Second")
	if !hasLabel || !hasRename || rename.Bounds.Y < label.Y+label.H || rename.Bounds.X < 16 || rename.Bounds.X+rename.Bounds.W > 544 {
		t.Fatalf("narrow detail must stack within the margins: label=%+v, rename=%+v", label, rename.Bounds)
	}
	if err := tester.Click("Unreadable library"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Path unreachable") || !tester.HasText("/missing") || tester.HasText("Delete Library Second") {
		t.Fatalf("unreadable profile must show only its remove-only detail: %q", tester.Texts())
	}
}

func TestManageDialogNarrowGameRootFollowsLabelGroup(t *testing.T) {
	id := "main"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{
		ActiveLibraryID: &id,
		Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{
			ID: id, Name: "Main", GameRoot: "/main/game", LibraryRoot: "/main/mods",
		})},
	}}
	open := true
	tester := ui.NewTester(func(c *ui.Context) {
		ManageLibraryDialog(c, b, uiapp.Light(), &open, NewManageLibraryState())
	}, 560, 600)
	dialog, ok := tester.Find("manage-library.dialog")
	if !ok {
		t.Fatal("manage dialog not found")
	}
	gameRoot, ok := tester.Find("Game root")
	// Wails puts the label at y485 inside a dialog starting at y36. The
	// headless text metrics still differ from the browser's, so assert the
	// group offset rather than the renderer-specific text box size.
	if !ok || gameRoot.Y-dialog.Y < 415 || gameRoot.Y-dialog.Y > 455 {
		t.Fatalf("narrow Game root offset = %+v; want the Wails group band", gameRoot)
	}

	wide := ui.NewTester(func(c *ui.Context) {
		ManageLibraryDialog(c, b, uiapp.Light(), &open, NewManageLibraryState())
	}, 1200, 800)
	wideDialog, ok := wide.Find("manage-library.dialog")
	if !ok {
		t.Fatal("wide manage dialog not found")
	}
	wideGameRoot, ok := wide.Find("Game root")
	if !ok || wideGameRoot.Y-wideDialog.Y < 216 || wideGameRoot.Y-wideDialog.Y > 224 {
		t.Fatalf("wide Game root offset = %+v; want the proven two-column band", wideGameRoot)
	}
}

func TestManageDialogCloseButtonTarget(t *testing.T) {
	b := &libraryBackend{workspace: &models.LibraryWorkspace{}}
	open := true
	tester := ui.NewTester(func(c *ui.Context) { ManageLibraryDialog(c, b, uiapp.Light(), &open, NewManageLibraryState()) }, 1200, 800)
	assertManageDialogCloseTarget(t, tester)
	if err := tester.Click("Close manage library"); err != nil {
		t.Fatal(err)
	}
	if open {
		t.Fatal("close button did not dismiss the dialog")
	}
}

func TestManageDialogWideGeometryMatchesWailsGrouping(t *testing.T) {
	id := "main"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{
		ActiveLibraryID: &id,
		Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{
			ID: id, Name: "Main", GameRoot: "/main/game", LibraryRoot: "/main/mods",
		})},
	}}
	open := true
	tester := ui.NewTester(func(c *ui.Context) {
		ManageLibraryDialog(c, b, uiapp.Light(), &open, NewManageLibraryState())
	}, 1200, 800)
	dialog, ok := tester.Find("manage-library.dialog")
	if !ok || dialog.H < 610 || dialog.H > 622 {
		t.Fatalf("wide dialog height = %+v; want the Wails-grouped 613px band", dialog)
	}
	// Wails baselines relative to the dialog top: sections +153/+235/+318,
	// footer action +564. Headless text metrics differ by a few pixels.
	for name, want := range map[string]float32{
		"Library Identity":            153,
		"Installation Paths":          235,
		"Game Runtime and Deployment": 318,
	} {
		label, found := tester.Find(name)
		if !found || label.Y-dialog.Y < want-3 || label.Y-dialog.Y > want+3 {
			t.Errorf("%s offset = %v; want about %v below the dialog top", name, label.Y-dialog.Y, want)
		}
	}
	rebuild, ok := tester.AccessByRole(ui.RoleButton, "Rebuild Cache")
	if !ok || rebuild.Bounds.W != 140 || rebuild.Bounds.H != 32 {
		t.Fatalf("rebuild hit target = %+v; want 140x32", rebuild.Bounds)
	}
	if rebuild.Bounds.Y-dialog.Y < 557 || rebuild.Bounds.Y-dialog.Y > 573 {
		t.Errorf("footer action offset = %v; want about 564 below the dialog top", rebuild.Bounds.Y-dialog.Y)
	}
	assertManageDialogCloseTarget(t, tester)
}

func assertManageDialogCloseTarget(t *testing.T, tester *ui.Tester) {
	t.Helper()
	dialog, hasDialog := tester.Find("manage-library.dialog")
	closeButton, hasClose := tester.AccessByRole(ui.RoleButton, "Close manage library")
	box := closeButton.Bounds
	if !hasDialog || !hasClose || box.W != 32 || box.H != 32 ||
		box.X < dialog.X || box.Y < dialog.Y || box.X+box.W > dialog.X+dialog.W || box.Y+box.H > dialog.Y+dialog.H {
		t.Fatalf("close target = %+v found=%v, dialog = %+v found=%v; want 32x32 inside the dialog", box, hasClose, dialog, hasDialog)
	}
	// Expanding the click area must keep the glyph centered 24px from the
	// right edge and 22px from the top. Allow one pixel for the panel border.
	right := dialog.X + dialog.W - (box.X + box.W/2)
	top := box.Y + box.H/2 - dialog.Y
	if right < 23 || right > 25 || top < 21 || top > 23 {
		t.Errorf("close center inset = right %v, top %v; want about right 24, top 22", right, top)
	}
}
