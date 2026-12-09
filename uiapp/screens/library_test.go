package screens

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/logic"
)

type lifecycleBackend struct {
	uiapp.Backend
}

func (*lifecycleBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	workspace := models.LibraryWorkspace{ServerEpoch: "epoch", WorkspaceRevision: 1}
	return &models.LibraryCheckpoint{Epoch: "epoch", VersionedWorkspace: workspace}, nil
}
func (*lifecycleBackend) SyncMods(models.SyncModsInput) (*models.OperationAccepted, error) {
	return &models.OperationAccepted{Accepted: true, ExecutionID: "sync-execution"}, nil
}
func (*lifecycleBackend) RebuildLibraryCache(models.RebuildLibraryCacheInput) (*models.OperationAccepted, error) {
	return &models.OperationAccepted{Accepted: true, ExecutionID: "cache-execution"}, nil
}
func (*lifecycleBackend) ForgeDownloadVersion(models.ForgeDownloadVersionInput) (*models.OperationAccepted, error) {
	return &models.OperationAccepted{Accepted: true, ExecutionID: "forge-execution"}, nil
}

type libraryBackend struct {
	mu                         sync.Mutex
	workspace                  *models.LibraryWorkspace
	actions                    []models.BulkUpdateModsInput
	createCalls, activateCalls int
	deletions                  []models.DeleteLibraryInput
	openedPaths                []string
	installInput               models.InstallModArchivesInput
}

func (b *libraryBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	data, _ := json.Marshal(b.workspace)
	var snapshot models.LibraryWorkspace
	_ = json.Unmarshal(data, &snapshot)
	return &snapshot, nil
}
func (b *libraryBackend) BulkUpdateMods(in models.BulkUpdateModsInput) (*models.LibraryWorkspace, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.actions = append(b.actions, in)
	for i := range b.workspace.ModsByLibraryID[in.LibraryID] {
		m := &b.workspace.ModsByLibraryID[in.LibraryID][i]
		for _, id := range in.ModIDs {
			if m.ID == id {
				m.IsEnabled = in.Action == models.BulkActionEnable
			}
		}
	}
	data, _ := json.Marshal(b.workspace)
	var snapshot models.LibraryWorkspace
	_ = json.Unmarshal(data, &snapshot)
	return &snapshot, nil
}
func (b *libraryBackend) CreateLibrary(input models.CreateLibraryInput) (*models.LibraryWorkspace, error) {
	b.createCalls++
	id := "created-library"
	b.workspace.Libraries = append(b.workspace.Libraries, models.SummaryEntry(models.LibrarySummary{ID: id, Name: input.GameRoot, GameRoot: input.GameRoot, LibraryRoot: "/tmp/library"}))
	return b.workspace, nil
}
func (b *libraryBackend) ActivateLibrary(in models.ActivateLibraryInput) (*models.LibraryWorkspace, error) {
	b.activateCalls++
	b.workspace.ActiveLibraryID = &in.LibraryID
	return b.workspace, nil
}
func (b *libraryBackend) RenameLibrary(models.RenameLibraryInput) (*models.LibraryWorkspace, error) {
	return b.workspace, nil
}
func (b *libraryBackend) DeleteLibrary(in models.DeleteLibraryInput) (*models.LibraryWorkspace, error) {
	b.deletions = append(b.deletions, in)
	return b.workspace, nil
}
func (b *libraryBackend) SyncMods(models.SyncModsInput) (*models.OperationAccepted, error) {
	return &models.OperationAccepted{Accepted: true}, nil
}
func (b *libraryBackend) InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	b.installInput = input
	return &models.OperationAccepted{Accepted: true, ExecutionID: "drop-execution", ClientAttemptID: input.ClientAttemptID}, nil
}
func (b *libraryBackend) SetDeploymentPolicy(models.SetDeploymentPolicyInput) (*models.LibraryWorkspace, error) {
	return b.workspace, nil
}
func (b *libraryBackend) RebuildLibraryCache(models.RebuildLibraryCacheInput) (*models.OperationAccepted, error) {
	return &models.OperationAccepted{Accepted: true}, nil
}
func (b *libraryBackend) OpenPath(path string) error {
	b.openedPaths = append(b.openedPaths, path)
	return nil
}

func TestLibraryEmptyState(t *testing.T) {
	b := &libraryBackend{workspace: &models.LibraryWorkspace{Libraries: []models.LibraryEntry{}, ModsByLibraryID: map[string][]models.ModSummary{}}}
	theme := uiapp.Light()
	tester := ui.NewTester(func(c *ui.Context) { LibraryView(c, b, theme) }, 800, 600)
	if !tester.HasText("Activate a library") {
		t.Fatalf("expected empty library prompt, got %q", tester.Texts())
	}
	if !tester.HasText("Create or select a modding profile to start managing installed mods.") {
		t.Fatalf("missing empty-state helper text: %q", tester.Texts())
	}
	manageActions := 0
	for _, text := range tester.Texts() {
		if text == "Manage libraries" {
			manageActions++
		}
		if text == "Import archives" || text == "Sync" {
			t.Errorf("unexpected empty-state action %q", text)
		}
	}
	if manageActions != 1 {
		t.Fatalf("manage actions = %d, want exactly one: %q", manageActions, tester.Texts())
	}
	title, ok := tester.Find("Activate a library")
	if !ok {
		t.Fatal("empty-state title was not rendered")
	}
	if title.H < theme.FontBody || title.H >= theme.FontHeading {
		t.Errorf("empty-state title height = %v; want body-sized (theme body %v, heading %v)", title.H, theme.FontBody, theme.FontHeading)
	}
	fontSize, titleColor := libraryEmptyTitleStyle(theme)
	wantColor := ui.Color{R: uint8(theme.MutedForeground >> 24), G: uint8(theme.MutedForeground >> 16), B: uint8(theme.MutedForeground >> 8), A: uint8(theme.MutedForeground)}
	if fontSize != theme.FontBody || titleColor != wantColor {
		t.Errorf("empty-state title style = size %v color %+v; want body size %v and muted foreground %+v", fontSize, titleColor, theme.FontBody, wantColor)
	}
	button, ok := tester.Find("Manage libraries")
	if !ok || button.W > 180 || button.W < 100 {
		t.Fatalf("Manage libraries button bounds = %+v, found=%v; want compact width", button, ok)
	}
}

func TestLibraryEmptyStateFitsButtonLabel(t *testing.T) {
	const label = "Manage libraries"
	backend := &libraryBackend{workspace: &models.LibraryWorkspace{}}
	theme := uiapp.Light()
	myGoTheme := uiapp.MKMyGoTheme(theme)
	myGoTheme.FontSize = 20
	var labelWidth float32
	tester := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(myGoTheme)
		labelWidth, _ = c.MeasureText(0, ui.Span{Text: label})
		LibraryView(c, backend, theme)
	}, 1200, 800)
	button, ok := tester.Find(label)
	if !ok || button.W+1 < labelWidth {
		t.Fatalf("%q label bounds = %+v, found=%v; want room for %.1f px of text", label, button, ok, labelWidth)
	}
}

func TestLibraryModListUsesAvailableContentWidth(t *testing.T) {
	b := populatedBackend()
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().FillHeight().Children(func() {
			LibraryViewWithState(c, b, uiapp.Light(), NewLibraryState(), nil, nil)
		})
	}, 1000, 700)
	list, ok := tester.Find("Mod list")
	if !ok || list.W < 900 {
		t.Fatalf("mod list bounds = %+v, found=%v; want nearly full 1000px content width", list, ok)
	}
}
func TestLibraryPopulatedViewsKeepModControlsCompact(t *testing.T) {
	const name = "ExampleServerMod"
	for _, tc := range []struct {
		view, title string
		avatar      float32
	}{
		{"grid", name, 48},
		{"list", name, 24},
		{"icons", name, 64},
	} {
		t.Run(tc.view, func(t *testing.T) {
			id := "lib"
			b := &libraryBackend{workspace: &models.LibraryWorkspace{
				ActiveLibraryID: &id,
				ModsByLibraryID: map[string][]models.ModSummary{id: {
					{ID: "mod", LibraryID: id, Name: name, Type: models.ModTypeServer},
				}},
			}}
			state := NewLibraryState()
			state.View = tc.view
			tester := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).FillWidth().FillHeight().Children(func() {
					LibraryViewWithState(c, b, uiapp.Light(), state, nil, nil)
				})
			}, 960, 700)

			title, found := tester.Find(tc.title)
			check, checkFound := tester.AccessByRole(ui.RoleCheckBox, "Select "+name)
			on, switchFound := tester.AccessByRole(ui.RoleSwitch, "Enabled: "+name)
			if !found || title.W < 85 {
				t.Fatalf("mod title bounds = %+v, found=%v; want room for mod name", title, found)
			}
			avatar, avatarFound := tester.Find("avatar." + name)
			if !avatarFound || avatar.W != tc.avatar || avatar.H != tc.avatar {
				t.Fatalf("avatar bounds = %+v, found=%v; want %.0fx%.0f", avatar, avatarFound, tc.avatar, tc.avatar)
			}
			if !checkFound || !switchFound || !check.Focusable || !on.Focusable ||
				check.Bounds.W < 16 || check.Bounds.W > 32 || on.Bounds.W < 32 || on.Bounds.W > 48 {
				t.Fatalf("want compact, focusable named controls, got check=%+v switch=%+v", check, on)
			}
			if tc.view == "list" {
				kind, found := tester.Find("server")
				if !found || kind.W < 80 || kind.W > 120 || kind.H > 24 {
					t.Fatalf("list type column = %+v, found=%v; want a narrow separate column", kind, found)
				}
				if header, ok := tester.Find("mod-list-header"); !ok || header.H <= 0 {
					t.Fatal("list view must show the Name/Type/Enabled header")
				}
				nameHeader, _ := tester.Find("Name")
				typeHeader, _ := tester.Find("Type")
				statusHeader, _ := tester.Find("Enabled")
				if abs32(nameHeader.X-title.X) > 1 || abs32(typeHeader.X-kind.X) > 1 || abs32(statusHeader.X-on.Bounds.X+8) > 1 {
					t.Fatalf("list columns misaligned: name=%+v/%+v type=%+v/%+v status=%+v/%+v", nameHeader, title, typeHeader, kind, statusHeader, on.Bounds)
				}
			} else if _, found := tester.Find("mod-list-header"); found {
				t.Fatal("grid and icons views must not show the list header")
			}
			if tc.view == "grid" {
				kind, found := tester.Find("server")
				if !found || kind.W < 35 || kind.H > 24 {
					t.Fatalf("mod type bounds = %+v, found=%v; want one readable line", kind, found)
				}
			}
			if err := tester.Click("Select " + name); err != nil || !state.Selection["mod"] {
				t.Fatalf("select control did not select the mod: %v", err)
			}
		})
	}
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func TestLibraryOpensManageLibraryDialog(t *testing.T) {
	b := &libraryBackend{workspace: &models.LibraryWorkspace{Libraries: []models.LibraryEntry{}}}
	state := NewLibraryState()
	tester := ui.NewTester(func(c *ui.Context) { LibraryViewWithActions(c, b, uiapp.Light(), state, nil, nil, nil) }, 900, 700)
	if err := tester.Click("Manage libraries"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Add library"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Game path") {
		t.Fatalf("Manage Library dialog did not open: %q", tester.Texts())
	}
}
func TestLibraryActiveEmptyHasImportAndSync(t *testing.T) {
	id := "lib"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, ModsByLibraryID: map[string][]models.ModSummary{id: {}}}}
	tester := ui.NewTester(func(c *ui.Context) { LibraryView(c, b, uiapp.Light()) }, 800, 600)
	if !tester.HasText("No mods installed") || !tester.HasText("Import archives") || !tester.HasText("Sync") {
		t.Fatalf("active empty state missing actions: %q", tester.Texts())
	}
}
func TestLibraryListScrollsToLaterMods(t *testing.T) {
	id := "lib"
	mods := make([]models.ModSummary, 0, 75)
	for i := 0; i < 75; i++ {
		mods = append(mods, models.ModSummary{ID: fmt.Sprintf("m%02d", i), LibraryID: id, Name: fmt.Sprintf("Mod %02d", i), Type: models.ModTypeBoth})
	}
	b := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, ModsByLibraryID: map[string][]models.ModSummary{id: mods}}}
	state := NewLibraryState()
	state.View = "list"
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().FillHeight().Children(func() { LibraryViewWithState(c, b, uiapp.Light(), state, nil, nil) })
	}, 800, 700)
	header, found := tester.Find("mod-list-header")
	if !found {
		t.Fatal("list header missing before scroll")
	}
	tester.Scroll(400, 500, 0, 5000)
	tester.Frame()
	if after, found := tester.Find("mod-list-header"); !found || after != header {
		t.Fatalf("header moved with the scrolling rows: before=%+v after=%+v", header, after)
	}
	if err := tester.Click("Select Mod 74"); err != nil {
		t.Fatalf("later list row was not reachable after scrolling: %v (%q)", err, tester.Texts())
	}
	if !state.Selection["m74"] {
		t.Fatal("scrolled row was not selected")
	}
}
func TestLibraryImportActionInvokesBrowserImportCallback(t *testing.T) {
	id := "lib"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, ModsByLibraryID: map[string][]models.ModSummary{id: {}}}}
	uploads, installs, syncs := 0, 0, 0
	tester := ui.NewTester(func(c *ui.Context) {
		LibraryViewWithState(c, b, uiapp.Light(), NewLibraryState(), func() {
			// The browser shell owns selection, upload, and install in this callback.
			uploads++
			installs++
		}, func() { syncs++ })
	}, 800, 600)
	if err := tester.Click("Import archives"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Sync"); err != nil {
		t.Fatal(err)
	}
	if uploads != 1 || installs != 1 || syncs != 1 {
		t.Fatalf("uploads=%d installs=%d syncs=%d", uploads, installs, syncs)
	}
}

func TestDroppedArchiveAdmissionRegistersAndAdoptsTask(t *testing.T) {
	id := "lib"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, ModsByLibraryID: map[string][]models.ModSummary{id: {}}}}
	state := uiapp.NewSessionState()
	err := InstallArchivesWithAdmission(state, b, models.InstallModArchivesInput{
		TaskID: "drop-test", LibraryID: id, ArchivePaths: []string{"/mods/drop.zip"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if b.installInput.ClientAttemptID == "" {
		t.Fatal("file-drop install omitted the session attempt token")
	}
	attempts := state.TaskAttempts()
	if len(attempts) != 1 || attempts[0].ClientAttemptID != b.installInput.ClientAttemptID || attempts[0].ExecutionID != "drop-execution" {
		t.Fatalf("file-drop task was not adopted: %+v", attempts)
	}
}

type archiveErrorBackend struct {
	archiveInstaller
	err error
}

func (b *archiveErrorBackend) InstallModArchives(models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	return nil, b.err
}

func TestDroppedArchiveLostResponseRetainsUnknownAndBlocksRetry(t *testing.T) {
	bus := uiapp.NewEventBus()
	state := bus.SessionState()
	err := errors.New("connection lost after submit")
	input := models.InstallModArchivesInput{TaskID: "lost-response", LibraryID: "lib"}
	if got := InstallArchivesWithAdmission(state, &archiveErrorBackend{err: err}, input); !errors.Is(got, err) {
		t.Fatalf("submission error=%v, want %v", got, err)
	}
	attempts := state.TaskAttempts()
	if len(attempts) != 1 || !attempts[0].Unknown || attempts[0].Completed {
		t.Fatalf("lost response did not retain an unknown attempt: %+v", attempts)
	}

	center, createErr := NewTaskCenter(bus, nil, &retryBackend{})
	if createErr != nil {
		t.Fatal(createErr)
	}
	center.history = []logic.TaskHistoryEntry{{TaskID: "failed-cache", LibraryID: "lib", Operation: "cache_rebuild", Status: "failure"}}
	if center.CanRetry("failed-cache") {
		t.Fatal("unknown archive attempt did not block an overlapping retry")
	}
	state.ForgetTaskAttempt(attempts[0].ClientAttemptID)
	if !center.CanRetry("failed-cache") {
		t.Fatal("retry remained blocked after the unknown attempt was reconciled")
	}
}

func TestDroppedArchiveDefiniteCodedRejectionRemovesAttempt(t *testing.T) {
	state := uiapp.NewSessionState()
	err := models.Fail(models.InvalidLibrary, "library no longer exists")
	input := models.InstallModArchivesInput{TaskID: "rejected", LibraryID: "lib"}
	if got := InstallArchivesWithAdmission(state, &archiveErrorBackend{err: err}, input); !errors.Is(got, err) {
		t.Fatalf("submission error=%v, want %v", got, err)
	}
	if attempts := state.TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("definite coded rejection retained an attempt: %+v", attempts)
	}
}

func TestLifecycleShutdownWaitsForSyncCacheAndForgeExecutions(t *testing.T) {
	bus := uiapp.NewEventBus()
	mux := http.NewServeMux()
	lifecycle := uiapp.RegisterHandlers(mux, &lifecycleBackend{}, bus)
	t.Cleanup(lifecycle.Stop)
	post := func(name string, input any) {
		t.Helper()
		body, err := json.Marshal(map[string]any{"name": name, "input": input})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/command", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Modkeeper-Request", "1")
		req.Header.Set("Origin", "http://example.com")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, req)
		if response.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", name, response.Code, response.Body)
		}
	}
	post(uiapp.CommandSyncMods, models.SyncModsInput{TaskID: "sync", LibraryID: "lib"})
	post(uiapp.CommandRebuildLibraryCache, models.RebuildLibraryCacheInput{TaskID: "cache", LibraryID: "lib"})
	post(uiapp.CommandForgeDownloadVersion, models.ForgeDownloadVersionInput{})
	stopped := make(chan struct{})
	go func() { lifecycle.Stop(); close(stopped) }()
	select {
	case <-stopped:
		t.Fatal("Stop returned while accepted sync, cache, and Forge work remained active")
	case <-time.After(25 * time.Millisecond):
	}
	for _, execution := range []struct {
		task, id string
	}{{"sync", "sync-execution"}, {"cache", "cache-execution"}, {"", "forge-execution"}} {
		if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: execution.task, ExecutionID: execution.id, Stage: models.TaskStageTaskCompleted}); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Stop did not return after all accepted work completed")
	}
}

func TestLibraryHiddenSelectionRemainsInBulkScope(t *testing.T) {
	state := NewLibraryState()
	state.Selection["hidden"] = true
	state.Selection["visible"] = true
	got := state.SelectedIDs()
	if len(got) != 2 {
		t.Fatalf("bulk IDs = %v, want hidden and visible selections", got)
	}
}

func populatedBackend() *libraryBackend {
	id := "lib"
	return &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{ID: id, Name: "Main"})}, ModsByLibraryID: map[string][]models.ModSummary{id: {{ID: "m1", LibraryID: id, Name: "Mod 2", Type: models.ModTypeClient, IsEnabled: true, UpdatedAt: "2025-01-02", InstalledAt: strPtr("2025-01-01")}, {ID: "m2", LibraryID: id, Name: "Mod 10", Type: models.ModTypeServer, IsEnabled: false, UpdatedAt: "2025-01-03", InstalledAt: strPtr("2025-01-02")}}}}}
}
func strPtr(v string) *string { return &v }

func TestLibraryControlsMatchOriginalOrder(t *testing.T) {
	b := populatedBackend()
	s := NewLibraryState()
	s.TitlebarSearch = true
	tester := ui.NewTester(func(c *ui.Context) {
		LibraryViewWithState(c, b, uiapp.Light(), s, func() {}, nil)
	}, 1200, 800)
	for _, names := range [][]string{
		{"Manage Library", "Sync", "Import archives"},
		{"Select all visible", "Sort", "Filter", "Mod type", "Bulk actions", "List view", "Grid view", "Icons view"},
	} {
		var x float32 = -1
		for _, name := range names {
			control, ok := tester.Find(name)
			if !ok || control.X <= x {
				t.Fatalf("%s: want control after x=%v, got %+v, found=%v", name, x, control, ok)
			}
			x = control.X
		}
	}
	if _, found := tester.Find("Search mods"); found {
		t.Fatal("Library duplicates the titlebar search")
	}
}

func TestLibrarySearchFiltersAndViewSwitch(t *testing.T) {
	b := populatedBackend()
	s := NewLibraryState()
	s.LibraryID = "lib"
	tester := ui.NewTester(func(c *ui.Context) { LibraryViewWithState(c, b, uiapp.Light(), s, nil, nil) }, 900, 700)
	if err := tester.Click("Search mods"); err != nil {
		t.Fatal(err)
	}
	tester.Type("Mod 10")
	tester.Frame()
	if !tester.HasText("Mod 10") || tester.HasText("Mod 2") {
		t.Fatalf("search failed: %q", tester.Texts())
	}
	s.Search = ""
	if err := tester.Click("Mod type"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Client mods"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("Mod 2") || tester.HasText("Mod 10") {
		t.Fatalf("client type filter failed: %q", tester.Texts())
	}
	if err := tester.Click("Mod type"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Server mods"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("Mod 10") || tester.HasText("Mod 2") {
		t.Fatalf("type filter failed: %q", tester.Texts())
	}
	s.Type = "all"
	if err := tester.Click("Filter"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Enabled only"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("Mod 2") || tester.HasText("Mod 10") {
		t.Fatalf("enabled filter failed: %q", tester.Texts())
	}
	s.Status = "all"
	if err := tester.Click("List view"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("Mod 2") {
		t.Fatalf("list view not rendered: %q", tester.Texts())
	}
	if err := tester.Click("Icons view"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("Mod 2") {
		t.Fatalf("icon view not rendered: %q", tester.Texts())
	}
	tester.Wheel(450, 350, 0, 600)
	tester.Frame()
}

func TestLibraryHiddenSelectionBulkScopeAndDeleteConfirmation(t *testing.T) {
	b := populatedBackend()
	s := NewLibraryState()
	s.LibraryID = "lib"
	s.Selection["m1"] = true
	s.Selection["m2"] = true
	s.Search = "Mod 2"
	tester := ui.NewTester(func(c *ui.Context) { LibraryViewWithState(c, b, uiapp.Light(), s, nil, nil) }, 900, 700)
	if !tester.HasText("1 hidden selections remain included in bulk actions") {
		t.Fatalf("hidden selection indication missing: %q", tester.Texts())
	}
	if err := tester.Click("Bulk actions"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Disable selected"); err != nil {
		t.Fatal(err)
	}
	waitForLibrary(t, func() bool { return len(b.actions) == 1 })
	if len(b.actions) != 1 || len(b.actions[0].ModIDs) != 2 {
		t.Fatalf("bulk action did not include hidden IDs: %+v", b.actions)
	}
	b.actions = nil
	if err := tester.Click("Bulk actions"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Delete selected"); err != nil {
		t.Fatal(err)
	}
	if len(b.actions) != 0 || !s.ConfirmDelete {
		t.Fatal("delete ran without confirmation")
	}
	if err := tester.Click("Confirm delete"); err != nil {
		t.Fatal(err)
	}
	waitForLibrary(t, func() bool { return len(b.actions) == 1 })
	if len(b.actions) != 1 || b.actions[0].Action != models.BulkActionDelete {
		t.Fatalf("confirmed delete missing: %+v", b.actions)
	}
}

func waitForLibrary(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for !ready() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !ready() {
		t.Fatal("library action did not complete")
	}
}

func TestLibrarySelectionSurvivesFilterAndPrunesRemovedMods(t *testing.T) {
	b := populatedBackend()
	s := NewLibraryState()
	s.LibraryID = "lib"
	tester := ui.NewTester(func(c *ui.Context) { LibraryViewWithState(c, b, uiapp.Light(), s, nil, nil) }, 900, 700)
	if err := tester.Click("Select Mod 2"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !s.Selection["m1"] {
		t.Fatal("visible selection did not stick")
	}
	s.Search = "Mod 10"
	tester.Frame()
	if !s.Selection["m1"] {
		t.Fatal("selection was lost when filtered out")
	}
	b.workspace.ModsByLibraryID["lib"] = b.workspace.ModsByLibraryID["lib"][1:]
	tester.Frame()
	if s.Selection["m1"] {
		t.Fatal("selection for removed mod was not pruned")
	}
	newID := "other"
	b.workspace.ActiveLibraryID = &newID
	b.workspace.ModsByLibraryID[newID] = nil
	tester.Frame()
	if len(s.Selection) != 0 {
		t.Fatalf("selection survived active library change: %v", s.Selection)
	}
}

func TestLibrarySingleModTogglePreservesBulkSelection(t *testing.T) {
	b := populatedBackend()
	s := NewLibraryState()
	s.LibraryID = "lib"
	s.Selection["m1"] = true
	tester := ui.NewTester(func(c *ui.Context) { LibraryViewWithState(c, b, uiapp.Light(), s, nil, nil) }, 900, 700)
	if err := tester.Click("Enabled: Mod 10"); err != nil {
		t.Fatal(err)
	}
	waitForLibrary(t, func() bool { return len(b.actions) == 1 })
	if !s.Selection["m1"] {
		t.Fatal("single-mod toggle cleared selection")
	}
	if len(b.actions) != 1 || len(b.actions[0].ModIDs) != 1 || b.actions[0].ModIDs[0] != "m2" {
		t.Fatalf("single toggle called wrong scope: %+v", b.actions)
	}
}

func TestLibraryMutationDoesNotHoldFrameStateLockDuringBackendCall(t *testing.T) {
	state := NewLibraryState()
	entered, release := make(chan struct{}), make(chan struct{})
	go func() {
		asyncLibraryMutation(nil, state, "test", func() error {
			close(entered)
			<-release
			return errors.New("expected backend failure")
		})
	}()
	<-entered
	if !state.mu.TryLock() {
		close(release)
		t.Fatal("library frame-state mutex is held during backend call")
	}
	state.mu.Unlock()
	close(release)
	deadline := time.Now().Add(time.Second)
	for {
		state.mu.Lock()
		message := state.Error
		state.mu.Unlock()
		if message == "expected backend failure" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("mutation error = %q", message)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestLibraryVisibleSelectAllMixedStateAndNaturalSort(t *testing.T) {
	b := populatedBackend()
	s := NewLibraryState()
	s.LibraryID = "lib"
	s.Selection["m1"] = true
	tester := ui.NewTester(func(c *ui.Context) { LibraryViewWithState(c, b, uiapp.Light(), s, nil, nil) }, 900, 700)
	check, ok := tester.AccessByRole(ui.RoleCheckBox, "Select all visible")
	if !ok || !check.Mixed {
		t.Fatalf("select all should be mixed: %+v", check)
	}
	if got := naturalCmp("Mod 2", "Mod 10"); got >= 0 {
		t.Fatalf("natural name comparison = %d, want Mod 2 before Mod 10", got)
	}
	if !lessMod(models.ModSummary{Name: "New", UpdatedAt: "2025-01-01"}, models.ModSummary{Name: "Old", UpdatedAt: "2024-01-01"}, "updated-desc") {
		t.Fatal("date sort did not place newer mods first")
	}
	if err := tester.Click("Select all visible"); err != nil {
		t.Fatal(err)
	}
	if !s.Selection["m1"] || !s.Selection["m2"] {
		t.Fatalf("select all did not select visible IDs: %v", s.Selection)
	}
}

func TestLibraryViewControlsExposeSelectedState(t *testing.T) {
	id := "lib"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, ModsByLibraryID: map[string][]models.ModSummary{id: {{ID: "mod", LibraryID: id, Name: "Example Mod", Type: models.ModTypeClient}}}}}
	state := NewLibraryState()
	state.View = "list"
	tester := ui.NewTester(func(c *ui.Context) { LibraryViewWithState(c, b, uiapp.Light(), state, nil, nil) }, 1200, 800)
	findSelected := func(name string) (ui.AccessInfo, bool) {
		for _, node := range tester.AccessAll() {
			if node.Name == name {
				return node, true
			}
		}
		return ui.AccessInfo{}, false
	}
	list, ok := findSelected("List view")
	if !ok || !list.Checked {
		t.Fatalf("List view should start checked: %+v found=%v", list, ok)
	}
	if err := tester.Click("Grid view"); err != nil {
		t.Fatal(err)
	}
	grid, ok := findSelected("Grid view")
	list, listOK := findSelected("List view")
	if !ok || !grid.Checked || !listOK || list.Checked {
		t.Fatalf("view selection did not follow click: grid=%+v list=%+v", grid, list)
	}
}

func TestLibraryLocateFocusesModRow(t *testing.T) {
	id := "lib"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, ModsByLibraryID: map[string][]models.ModSummary{id: {{ID: "mod", LibraryID: id, Name: "Example Mod", Type: models.ModTypeClient}}}}}
	state := NewLibraryState()
	state.View = "list"
	state.LocateModID = "mod"
	tester := ui.NewTester(func(c *ui.Context) { LibraryViewWithState(c, b, uiapp.Light(), state, nil, nil) }, 1200, 800)
	if state.LocateModID != "" {
		t.Fatal("locate request was not consumed")
	}
	tester.Frame()
	if !tester.Focused("mod.mod") {
		t.Fatalf("located mod row did not take focus: %q", tester.Texts())
	}
}
