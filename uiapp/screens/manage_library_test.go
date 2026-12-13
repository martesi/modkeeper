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
	tester := ui.NewTester(func() { ManageLibraryView(b, uiapp.Light()) }, 800, 600)
	if !tester.HasText("Manage Library") || !tester.HasText("Main") {
		t.Fatalf("missing library management content: %q", tester.Texts())
	}
}

func TestManageLibraryCreateShowsLabelsAtNarrowWidth(t *testing.T) {
	b := &libraryBackend{workspace: &models.LibraryWorkspace{}}
	open := true
	state := NewManageLibraryState()
	const width = 560
	tester := ui.NewTester(func() {
		ManageLibraryDialog(b, uiapp.Light(), &open, state)
	}, 1200, 800)
	tester.Resize(float32(width), float32(600))
	closeButton, hasClose := tester.AccessByRole(ui.RoleButton, "Close manage library")
	if !hasClose || closeButton.Bounds.W <= 0 || closeButton.Bounds.H <= 0 || closeButton.Bounds.X < 0 || closeButton.Bounds.Y < 0 || closeButton.Bounds.X+closeButton.Bounds.W > width || closeButton.Bounds.Y+closeButton.Bounds.H > 600 {
		t.Errorf("close button must be fully inside the narrow viewport: bounds=%+v present=%t", closeButton.Bounds, hasClose)
	}
	if tab, ok := tester.AccessByRole(ui.RoleTab, "Add library"); !ok || !tab.Selected ||
		!tester.HasText("Defaults to .mod_keeper under Game path") {
		t.Fatalf("New must open by default and show a read-only root preview: %q", tester.Texts())
	}
	paths, pathsOK := tester.Find("Installation Paths")
	gamePath, gamePathOK := tester.Find("Game path")
	root, rootOK := tester.Find("Default library root")
	name, nameOK := tester.Find("Name")
	if !pathsOK || !gamePathOK || !rootOK || !nameOK ||
		paths.Y >= gamePath.Y || gamePath.Y >= root.Y || root.Y >= name.Y ||
		paths.X != gamePath.X || gamePath.X != root.X || root.X != name.X {
		t.Fatalf("New fields must have common insets and path-first order: paths=%+v game=%+v root=%+v name=%+v", paths, gamePath, root, name)
	}
	if _, ok := tester.AccessByRole(ui.RoleTextField, "Default library root"); ok {
		t.Fatal("the default library root preview must not be editable")
	}
	if err := tester.Click("Game path"); err != nil {
		t.Fatal(err)
	}
	tester.Type("/path/to/game/")
	if !tester.HasText("/path/to/game/.mod_keeper") {
		t.Fatalf("root preview must follow the typed game path: %q", tester.Texts())
	}
	for _, name := range []string{"Game path", "Name"} {
		label, hasLabel := tester.AccessByRole(ui.RoleText, name)
		input, hasInput := tester.AccessByRole(ui.RoleTextField, name)
		if !hasLabel || !hasInput || label.Bounds.H <= 0 || label.Bounds.Y+label.Bounds.H > input.Bounds.Y ||
			input.Bounds.X < 0 || input.Bounds.W <= 0 || input.Bounds.X+input.Bounds.W > width {
			t.Errorf("%s: visible label above a named input within the dialog; label=%+v present=%t, input=%+v present=%t",
				name, label.Bounds, hasLabel, input.Bounds, hasInput)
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
	tester := ui.NewTester(func() {
		ManageLibraryDialog(b, uiapp.Light(), &open, NewManageLibraryState())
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
	tester := ui.NewTester(func() { ManageLibraryViewWithState(b, uiapp.Light(), state) }, 800, 700)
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
	tester := ui.NewTester(func() { ManageLibraryViewWithState(b, uiapp.Light(), s) }, 800, 700)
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
	tester := ui.NewTester(func() { ManageLibraryViewWithState(b, uiapp.Light(), s) }, 900, 700)
	if save, ok := tester.AccessByRole(ui.RoleButton, "Save"); !ok || !save.Disabled {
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
	tester := ui.NewTester(func() { ManageLibraryViewWithState(b, uiapp.Light(), s) }, 900, 700)
	for _, label := range []string{"Target runtime", "Deployment method", "Save"} {
		role := ui.RolePopUpButton
		if label == "Save" {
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
			tester := ui.NewTester(func() { ManageLibraryViewWithState(b, uiapp.Light(), s) }, 900, 700)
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
	tester := ui.NewTester(func() { ManageLibraryViewWithState(b, uiapp.Light(), s) }, 900, 700)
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
	s.Adding, s.webBrowseOpen = true, true
	s.BrowsePath, s.browsePathDraft = "/absolute", "/absolute/entered"
	tester := ui.NewTester(func() { ManageLibraryViewWithState(b, uiapp.Light(), s) }, 900, 700)
	if err := tester.Click("Game path"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		s.mu.Lock()
		loading := s.BrowseLoading
		s.mu.Unlock()
		field, current := tester.AccessByRole(ui.RoleTextField, "Game path")
		if current && field.Value == "/absolute/entered" && !loading {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if err := tester.Click("Parent folder"); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		s.mu.Lock()
		loading := s.BrowseLoading
		s.mu.Unlock()
		field, current := tester.AccessByRole(ui.RoleTextField, "Game path")
		if current && field.Value == "/absolute" && !loading {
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
	tester := ui.NewTester(func() { ManageLibraryViewWithState(b, uiapp.Light(), s) }, 900, 700)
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
	tester := ui.NewTester(func() { ManageLibraryViewWithState(b, uiapp.Light(), NewManageLibraryState()) }, 900, 700)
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
	tester := ui.NewTester(func() { ManageLibraryViewWithState(b, uiapp.Light(), s) }, 900, 700)
	if err := tester.Click("Open library path Main"); err != nil {
		t.Fatal(err)
	}
	<-b.done
	if len(b.openedPaths) != 1 || b.openedPaths[0] != "/mods" {
		t.Fatalf("opened paths=%v", b.openedPaths)
	}
}

func TestManageLibraryProfilesShowOneDetailWithinModal(t *testing.T) {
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
	tester := ui.NewTester(func() { ManageLibraryDialog(b, uiapp.Light(), &open, state) }, 1200, 800)
	tab, ok := tester.AccessByRole(ui.RoleTab, "Main")
	if !ok || !tab.Selected || tester.HasText("Create library") || !tester.HasText("/main/game") || tester.HasText("/second/game") {
		t.Fatalf("active profile must be the only initial detail: %q", tester.Texts())
	}
	if err := tester.Click("Second"); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{1200, 560} {
		tester.Resize(float32(width), float32(700))
		dialog, hasDialog := tester.Find("Manage Library dialog")
		label, hasLabel := tester.Find("Name")
		rename, hasRename := tester.AccessByRole(ui.RoleTextField, "Rename Second")
		if !hasDialog || !hasLabel || !hasRename || rename.Bounds.Y <= label.Y ||
			rename.Bounds.X < dialog.X+20 || rename.Bounds.X+rename.Bounds.W > dialog.X+dialog.W-20 ||
			tester.HasText("/main/game") || !tester.HasText("/second/game") || b.activateCalls != 0 {
			t.Fatalf("viewport %d: selected profile must show its contained, stacked detail without activation: label=%+v rename=%+v text=%q", width, label, rename.Bounds, tester.Texts())
		}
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
	tester := ui.NewTester(func() {
		ManageLibraryDialog(b, uiapp.Light(), &open, NewManageLibraryState())
	}, 560, 700)
	for _, width := range []int{560, 1200} {
		tester.Resize(float32(width), float32(700))
		dialog, found := tester.Find("Manage Library dialog")
		paths, pathsOK := tester.Find("Installation Paths")
		root, rootOK := tester.Find("Game path")
		name, nameOK := tester.Find("Name")
		if !found || !pathsOK || !rootOK || !nameOK || root.Y < paths.Y+paths.H || root.Y+root.H > name.Y ||
			root.X < dialog.X+20 || root.X+root.W > dialog.X+dialog.W-20 {
			t.Fatalf("viewport %d: expected game root within its group, between the paths and name headings: panel=%+v paths=%+v root=%+v name=%+v", width, dialog, paths, root, name)
		}
	}
}

func TestManageDialogCloseButtonTarget(t *testing.T) {
	b := &libraryBackend{workspace: &models.LibraryWorkspace{}}
	open := true
	tester := ui.NewTester(func() { ManageLibraryDialog(b, uiapp.Light(), &open, NewManageLibraryState()) }, 1200, 800)
	assertManageDialogCloseTarget(t, tester)
	if err := tester.Click("Close manage library"); err != nil {
		t.Fatal(err)
	}
	if open {
		t.Fatal("close button did not dismiss the dialog")
	}
}

func TestManageDialogWideGeometryMatchesStitchWidth(t *testing.T) {
	id := "main"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{
		ActiveLibraryID: &id,
		Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{
			ID: id, Name: "Main", GameRoot: "/main/game", LibraryRoot: "/main/mods",
		})},
	}}
	open := true
	tester := ui.NewTester(func() {
		ManageLibraryDialog(b, uiapp.Light(), &open, NewManageLibraryState())
	}, 1200, 800)
	dialog, ok := tester.Find("Manage Library dialog")
	if !ok || dialog.W != 640 || dialog.X != 280 || dialog.Y < 24 || dialog.Y+dialog.H > 776 {
		t.Fatalf("wide dialog bounds = %+v; want centered 640px panel within the viewport", dialog)
	}
	bottom := dialog.Y
	for _, name := range []string{"Manage Library", "Installation Paths", "Name", "Game Runtime and Deployment"} {
		label, found := tester.Find(name)
		if !found || label.Y < bottom || label.X < dialog.X+20 || label.X+label.W > dialog.X+dialog.W-20 {
			t.Errorf("%s bounds = %+v; want stacked text within the panel", name, label)
		}
		bottom = label.Y + label.H
	}
	rebuild, ok := tester.AccessByRole(ui.RoleButton, "Rebuild Cache")
	if !ok || rebuild.Bounds.W != 140 || rebuild.Bounds.H != 32 ||
		rebuild.Bounds.Y < bottom || rebuild.Bounds.Y+rebuild.Bounds.H > dialog.Y+dialog.H {
		t.Fatalf("rebuild target = %+v; want visible 140×32 footer action below the settings", rebuild.Bounds)
	}
	assertManageDialogCloseTarget(t, tester)
}

func assertManageDialogCloseTarget(t *testing.T, tester *ui.Tester) {
	t.Helper()
	dialog, hasDialog := tester.Find("Manage Library dialog")
	closeButton, hasClose := tester.AccessByRole(ui.RoleButton, "Close manage library")
	box := closeButton.Bounds
	if !hasDialog || !hasClose || box.W != 32 || box.H != 32 ||
		box.X < dialog.X || box.Y < dialog.Y || box.X+box.W > dialog.X+dialog.W || box.Y+box.H > dialog.Y+dialog.H {
		t.Fatalf("close target = %+v found=%v, dialog = %+v found=%v; want 32x32 inside the dialog", box, hasClose, dialog, hasDialog)
	}
	right := dialog.X + dialog.W - (box.X + box.W/2)
	top := box.Y + box.H/2 - dialog.Y
	if right < 32 || right > 34 || top < 30 || top > 32 {
		t.Errorf("close center inset = right %v, top %v; want about right 33, top 31", right, top)
	}
}

func TestManageLibraryTabsPreviewProfilesWithoutActivating(t *testing.T) {
	const beta = "Beta • Extremely long second installation name for checking wrapping"
	id := "alpha"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{
		ActiveLibraryID: &id,
		Libraries: []models.LibraryEntry{
			models.SummaryEntry(models.LibrarySummary{ID: id, Name: "Alpha", GameRoot: "/alpha"}),
			models.SummaryEntry(models.LibrarySummary{ID: "beta", Name: beta, GameRoot: "/beta"}),
			models.StubEntry("/unreadable"),
		},
	}}
	state := NewManageLibraryState()
	open := true
	tt := ui.NewTester(func() { ManageLibraryDialog(b, uiapp.MKLight(), &open, state) }, 440, 620)
	check := func(tab, detail string) {
		t.Helper()
		dialog, found := tt.Find("Manage Library dialog")
		selected := 0
		for _, n := range tt.AccessAll() {
			if n.Role != ui.RoleTab {
				continue
			}
			if n.Selected {
				selected++
			}
			if !found || n.Offscreen || n.Bounds.X < dialog.X || n.Bounds.X+n.Bounds.W > dialog.X+dialog.W {
				t.Fatalf("tab %s escaped the narrow dialog: %+v, dialog %+v", n.Name, n.Bounds, dialog)
			}
		}
		n, ok := tt.AccessByRole(ui.RoleTab, tab)
		if !ok || !n.Focused || !n.Selected || selected != 1 || !tt.HasText(detail) {
			t.Fatalf("expected just %q selected and focused, with %q: %+v, %q", tab, detail, n, tt.Texts())
		}
		if b.activateCalls != 0 || *b.workspace.ActiveLibraryID != "alpha" {
			t.Fatalf("navigating to %q changed the active library", tab)
		}
	}
	for range 12 {
		if tt.Focused("Alpha") {
			break
		}
		tt.Key(0, ui.KeyTab)
	}
	check("Alpha", "/alpha")
	tt.Key(0, ui.KeyRight)
	check(beta, "/beta")
	tt.Key(0, ui.KeyTab)
	if tt.Focused("Unreadable library") || tt.Focused("Add library") || tt.Focused(beta) {
		t.Fatal("the tab list should be one keyboard stop")
	}
	tt.Key(ui.Shift, ui.KeyTab)
	check(beta, "/beta")
	tt.Key(0, ui.KeyRight)
	check("Unreadable library", "/unreadable")
	tt.Key(0, ui.KeyEnd)
	check("Add library", "Create library")
	tt.Key(0, ui.KeyRight)
	check("Alpha", "/alpha")
	tt.Key(0, ui.KeyLeft)
	check("Add library", "Create library")
	tt.Key(0, ui.KeyHome)
	check("Alpha", "/alpha")
	if err := tt.Click(beta); err != nil {
		t.Fatal(err)
	}
	check(beta, "/beta")
	if err := tt.Click("Rename " + beta); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Draft name")
	if err := tt.Click("Alpha"); err != nil {
		t.Fatal(err)
	}
	check("Alpha", "/alpha")
	tt.Key(0, ui.KeyRight)
	check(beta, "/beta")
	if field, ok := tt.AccessByRole(ui.RoleTextField, "Rename "+beta); !ok || field.Value != "Draft name" {
		t.Fatalf("the local rename draft did not stay with the previewed profile: %+v", field)
	}
	tt.Key(0, ui.KeyEscape)
	if open || b.activateCalls != 0 {
		t.Fatal("Escape must close Manage without activation")
	}
}
