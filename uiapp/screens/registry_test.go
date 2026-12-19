package screens

import (
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

type registryBackend struct {
	uiapp.Backend
	workspace   *models.LibraryWorkspace
	search      func(string, uint32, uint32, uint32) (*models.ForgeSearchResponse, error)
	searchCalls atomic.Int32
}

func (b *registryBackend) ForgeSearch(q string, mod, addon, per uint32) (*models.ForgeSearchResponse, error) {
	b.searchCalls.Add(1)
	if b.search != nil {
		return b.search(q, mod, addon, per)
	}
	return emptyResponse("3.8.3"), nil
}
func (b *registryBackend) ForgeSearchForScope(q string, mod, addon, per uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	scope, known := registrySearchScopeFor(q, b.workspace)
	if !known || scope.libraryID != libraryID || scope.sptVersion != sptVersion || scope.endpoint != endpoint {
		return nil, true, errors.New("Registry test backend received a mismatched scope")
	}
	response, err := b.ForgeSearch(q, mod, addon, per)
	if err == nil && response != nil && response.ScopeToken == "" {
		response.ScopeToken = "registry-test-scope-token"
	}
	return response, true, err
}
func (b *registryBackend) RefreshForgeSearchForScope(q string, per uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	return b.ForgeSearchForScope(q, 1, 1, per, libraryID, sptVersion, endpoint, token, browseSPT...)
}

func (b *registryBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	return b.workspace, nil
}

func TestRegistryNoLibraryStateAndSearch(t *testing.T) {
	state := &RegistryState{Backend: &registryBackend{workspace: &models.LibraryWorkspace{Libraries: []models.LibraryEntry{}}}, Theme: uiapp.Light()}
	managed := false
	state.OnManageLibraries = func() { managed = true }
	tester := ui.NewTester(func() { registryPageForTest(state) }, 1000, 800)
	if !tester.HasText("No Active SPT Library") || !tester.HasText("Select or create an SPT library to browse compatible mods.") || !tester.HasText(locales.RegistryEmptyManageLibraries()) {
		t.Fatalf("expected no-library action, got %q", tester.Texts())
	}
	if _, ok := tester.AccessNamed("Compass"); !ok {
		t.Fatal("centered compass icon is missing")
	}
	button, ok := tester.AccessByRole(ui.RoleButton, locales.RegistryEmptyManageLibraries())
	if !ok || button.Bounds.W > 200 || button.Bounds.H > 48 {
		t.Fatalf("manage libraries button should be compact, got %+v (present=%v)", button.Bounds, ok)
	}
	icon, _ := tester.AccessNamed("Compass")
	title, _ := tester.AccessNamed("No Active SPT Library")
	helper, _ := tester.AccessNamed("Select or create an SPT library to browse compatible mods.")
	if icon.Bounds.H < 40 || title.Bounds.H < 16 || helper.Bounds.H < 13 || button.Bounds.W > 128 {
		t.Fatalf("empty state hierarchy/action should match the reference: icon=%+v title=%+v helper=%+v button=%+v", icon.Bounds, title.Bounds, helper.Bounds, button.Bounds)
	}
	if title.Bounds.Y < icon.Bounds.Y+icon.Bounds.H+8 || helper.Bounds.Y < title.Bounds.Y+title.Bounds.H+8 || button.Bounds.Y < helper.Bounds.Y+helper.Bounds.H+8 {
		t.Fatalf("empty state elements are too tightly spaced: icon=%+v title=%+v helper=%+v button=%+v", icon.Bounds, title.Bounds, helper.Bounds, button.Bounds)
	}
	if err := tester.Click(locales.RegistryEmptyManageLibraries()); err != nil {
		t.Fatal(err)
	}
	if !managed {
		t.Fatal("Manage Libraries action did not fire")
	}
}

func TestRegistryActiveLibraryGatesEmptyState(t *testing.T) {
	state := registryState(&registryBackend{})
	state.Backend.(*registryBackend).workspace = &models.LibraryWorkspace{ActiveLibraryID: stringPointer("active"), Libraries: nil}
	state.Results = emptyResponse("3.8.3")
	bindRegistryTestResultsScope(state)
	tester := ui.NewTester(func() { registryPageForTest(state) }, 1000, 800)
	if tester.HasText("No Active SPT Library") || !tester.HasText("No Registry results") {
		t.Fatalf("active library should show Registry even when library list is empty, got %q", tester.Texts())
	}
}

func TestRegistryStartsBrowseWithEmptyQuery(t *testing.T) {
	backend := &registryBackend{}
	state := registryState(backend)
	tester := ui.NewTester(func() { registryPageForTest(state) }, 1000, 800)
	// The empty-query browse runs in the background. Wait for the rendered
	// response before checking how many requests it made.
	waitForText(t, tester, "No Registry results")
	if calls := backend.searchCalls.Load(); calls != 1 {
		t.Fatalf("initial empty-query browse calls=%d; want 1", calls)
	}
}

func TestRegistryDetailOverlaysResults(t *testing.T) {
	state := registryState(&registryBackend{})
	item := searchItem(models.ForgeKindMod, 7, "Result item")
	state.Results = &models.ForgeSearchResponse{Mods: models.ForgeSearchPage{Items: []models.ForgeSearchItem{item}, Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}}, Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}}}
	bindRegistryTestResultsScope(state)
	tester := ui.NewTester(func() { registryPageForTest(state) }, 1000, 800)
	before, beforeOK := tester.AccessByRole(ui.RoleButton, "Result item")
	if !beforeOK || before.Disabled {
		t.Fatalf("result absent or disabled before opening details: %+v", before)
	}
	state.change(func() {
		state.SelectedItem = &item
		state.Detail = &models.ForgeDetail{Name: "Inspector detail", Kind: models.ForgeKindMod, ID: 7}
	})
	tester.Advance(200 * time.Millisecond)
	result, resultOK := tester.AccessByRole(ui.RoleButton, "Result item")
	dialog, ok := tester.AccessByRole(ui.RoleDialog, "Registry details")
	if !resultOK || !result.Disabled || !ok || dialog.Bounds != (ui.Rect{X: 540, W: 460, H: 800}) ||
		!tester.HasText("Inspector detail") || result.Bounds != before.Bounds || result.Bounds.X+result.Bounds.W <= dialog.Bounds.X {
		t.Fatalf("expected dialog over an unchanged, disabled result: before=%+v result=%+v dialog=%+v", before, result, dialog)
	}
}

func TestRegistryToolbarAndInspectorParity(t *testing.T) {
	state := registryState(&registryBackend{})
	state.Results = responseWithMod("Demo result")
	bindRegistryTestResultsScope(state)
	state.Detail = &models.ForgeDetail{Name: "Demo details"}
	tester := ui.NewTester(func() { registryShellForTest(state) }, 600, 650)
	for _, label := range []string{"Search Forge", "Sort Registry results", "Grid view", "List view", "Previous page", "Next page", "Close details"} {
		node, ok := tester.AccessNamed(label)
		if !ok || node.Bounds.X < 0 || node.Bounds.X+node.Bounds.W > 600 {
			t.Errorf("%s missing or outside the window: %+v", label, node.Bounds)
		}
	}
	if err := tester.Click("Close details"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Demo result") || tester.HasText("Demo details") {
		t.Fatalf("close should restore results, got %q", tester.Texts())
	}
	if err := tester.Click("Grid view"); err != nil {
		t.Fatal(err)
	}
	item, ok := tester.AccessByRole(ui.RoleButton, "Demo result")
	install, installOK := tester.AccessByRole(ui.RoleButton, "Install Demo result")
	if !ok || !installOK || item.Bounds.W <= 0 || item.Bounds.H <= 0 ||
		item.Bounds.X+item.Bounds.W > install.Bounds.X || item.Bounds.Center().Y != install.Bounds.Center().Y ||
		install.Bounds.X+install.Bounds.W > 600 {
		t.Fatalf("grid card header does not fit: title=%+v install=%+v", item.Bounds, install.Bounds)
	}
}

func TestRegistrySearchDebounces(t *testing.T) {
	state := &RegistryState{Query: "first"}
	now := time.Now()
	state.ScheduleSearch(state.Query, now)
	state.ScheduleSearch("second", now.Add(100*time.Millisecond))
	if state.SearchDue(now.Add(250 * time.Millisecond)) {
		t.Fatal("search fired before debounce interval")
	}
	if !state.SearchDue(now.Add(401 * time.Millisecond)) {
		t.Fatal("search did not fire after debounce interval")
	}
}

func TestRegistryDelayedOlderSearchCannotReplaceNewerQuery(t *testing.T) {
	oldStarted, releaseOld := make(chan struct{}), make(chan struct{})
	newReturned := make(chan struct{})
	backend := &registryBackend{search: func(q string, _, _, _ uint32) (*models.ForgeSearchResponse, error) {
		if q == "old" {
			close(oldStarted)
			<-releaseOld
			return responseWithMod("old result"), nil
		}
		close(newReturned)
		return responseWithMod("new result"), nil
	}}
	state := registryState(backend)
	state.mu.Lock()
	state.Query = "old"
	state.mu.Unlock()
	state.search()
	<-oldStarted
	state.mu.Lock()
	state.Query = "new"
	state.Page = 1
	state.mu.Unlock()
	state.search()
	<-newReturned
	for i := 0; i < 100; i++ {
		state.mu.Lock()
		ready := state.Results != nil && len(state.Results.Mods.Items) > 0 && state.Results.Mods.Items[0].Name == "new result"
		state.mu.Unlock()
		if ready {
			break
		}
		time.Sleep(time.Millisecond)
	}
	close(releaseOld)
	time.Sleep(10 * time.Millisecond)
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.Results == nil || len(state.Results.Mods.Items) == 0 || state.Results.Mods.Items[0].Name != "new result" {
		t.Fatalf("stale search replaced latest results: %+v", state.Results)
	}
}

func TestRegistrySetQueryDuringHeldProductionRootSearch(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	backend := &registryBackend{search: func(q string, _, _, _ uint32) (*models.ForgeSearchResponse, error) {
		if q == "held" {
			close(started)
			<-release
			return responseWithMod("stale"), nil
		}
		return responseWithMod("current"), nil
	}}
	state := registryState(backend)
	state.SetQuery("held")
	tester := ui.NewTester(func() { registryPageForTest(state) }, 1000, 800)
	// Initial browse is immediate, so schedule a held query through the setter.
	state.SetQuery("held")
	time.Sleep(301 * time.Millisecond)
	tester.Frame()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("held production-root search did not start")
	}
	state.SetQuery("current")
	close(release)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		state.mu.Lock()
		current := state.Results != nil && len(state.Results.Mods.Items) > 0 && state.Results.Mods.Items[0].Name == "current"
		state.mu.Unlock()
		if current {
			return
		}
		tester.Frame()
		time.Sleep(time.Millisecond)
	}
	t.Fatal("held search response replaced the latest synchronized query")
}

func responseWithMod(name string) *models.ForgeSearchResponse {
	return &models.ForgeSearchResponse{Mods: models.ForgeSearchPage{Items: []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 1, name)}, Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}}, Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}}}
}

func TestRegistryTesterDebouncesSearch(t *testing.T) {
	backend := &registryBackend{}
	state := registryState(backend)
	state.Query = "query"
	tester := ui.NewTester(func() { registryPageForTest(state) }, 1000, 800)
	if calls := backend.searchCalls.Load(); calls != 0 {
		t.Fatalf("search ran before debounce: %d", calls)
	}
	time.Sleep(301 * time.Millisecond)
	tester.Frame()
	waitForText(t, tester, "No Registry results")
	if calls := backend.searchCalls.Load(); calls != 1 {
		t.Fatalf("debounced search calls=%d", calls)
	}
}

func TestRegistryConfirmationCancelsWhenLibraryChanges(t *testing.T) {
	called := false
	state := &RegistryState{PendingLibraryID: "old", Backend: &registryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: stringPointer("new")}}, SelectedVersion: &models.ForgeVersion{ID: 4}, ConfirmIncompatible: true}
	state.OnInstall = func(string, models.ForgeVersion) { called = true }
	state.ConfirmInstall(state.Backend.(*registryBackend).workspace)
	if called {
		t.Fatal("confirmation installed into a different active library")
	}
}

func TestRegistryTesterFlows(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response *models.ForgeSearchResponse
		err      error
		want     string
	}{
		{name: "known empty", response: emptyResponse("3.8.3"), want: "No matching mods were found for SPT 3.8.3."},
		{name: "unknown empty", response: emptyResponse(""), want: "No results found."},
		{name: "stale", response: &models.ForgeSearchResponse{SPTVersion: "3.8.3", Mods: models.ForgeSearchPage{Stale: true}, Addons: models.ForgeSearchPage{}}, want: "cached Registry results"},
		{name: "retry", err: os.ErrInvalid, want: "Retry"},
		{name: "offline", err: errors.New("network offline"), want: "Offline"},
		{name: "rate limit", err: errors.New("429 rate limit"), want: "rate limit reached"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &registryBackend{search: func(string, uint32, uint32, uint32) (*models.ForgeSearchResponse, error) { return tc.response, tc.err }}
			state := registryState(backend)
			if tc.name == "known empty" {
				state.Kind = "Mods"
			}
			if tc.name != "retry" {
				state.Results = tc.response
				bindRegistryTestResultsScope(state)
			}
			tester := ui.NewTester(func() { registryPageForTest(state) }, 1100, 800)
			if tc.err != nil {
				waitForText(t, tester, tc.want)
			}
			if !tester.HasText(tc.want) {
				t.Fatalf("expected %q, rendered %q", tc.want, tester.Texts())
			}
		})
	}
}

func TestRegistryVersionFilteringAndWarningConfirmation(t *testing.T) {
	backend := &registryBackend{}
	state := registryState(backend)
	state.Backend.(*registryBackend).workspace.Libraries = []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{ID: "lib", Name: "Test", SPTVersion: stringPointer("3.8.3")})}
	state.Detail = &models.ForgeDetail{Name: "Sample", Kind: models.ForgeKindMod, ID: 5}
	state.SelectedItem = ptr(searchItem(models.ForgeKindMod, 5, "Sample"))
	state.Results = emptyResponse("3.8.3")
	bindRegistryTestResultsScope(state)
	goodConstraint, badConstraint := "^3.0.0", ">=9.0.0"
	state.Versions = &models.ForgeVersionsPage{Kind: models.ForgeKindMod, ItemID: 5, Versions: []models.ForgeVersion{{Kind: models.ForgeKindMod, ItemID: 5, ID: 7, Version: "1.0.0", SPTVersionConstraint: &goodConstraint}, {Kind: models.ForgeKindMod, ItemID: 5, ID: 8, Version: "2.0.0", SPTVersionConstraint: &badConstraint}}}
	state.CompatibleOnly = true
	tester := ui.NewTester(func() { registryPageForTest(state) }, 1000, 800)
	if err := tester.Click(locales.RegistryDetailChooseVersion()); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("Install 1.0.0") || tester.HasText("Install 2.0.0") {
		t.Fatalf("compatibility filter failed: %q", tester.Texts())
	}
	if err := tester.Click(locales.RegistryDetailCompatibleOnly()); err != nil {
		t.Fatal(err)
	}
	if !tester.Focused(locales.RegistryDetailCompatibleOnly()) {
		t.Fatal("filter remount stole focus")
	}
	state.Refresh()
	tester.Frame()
	if !tester.Focused(locales.RegistryDetailCompatibleOnly()) {
		t.Fatal("background refresh stole focus")
	}
	for _, action := range []string{"escape", "scrim", "cancel"} {
		if err := tester.Click("Install 2.0.0"); err != nil {
			t.Fatal(err)
		}
		if !tester.HasText("Install anyway") {
			t.Fatal("missing warning")
		}
		switch action {
		case "escape":
			tester.Key(0, ui.KeyEscape)
		case "scrim":
			tester.ClickAt(ui.Point{X: 80, Y: 130})
		case "cancel":
			if err := tester.Click("Cancel"); err != nil {
				t.Fatal(err)
			}
		}
		tester.Frame()
		if tester.HasText("Install anyway") || state.SelectedVersion != nil || state.PendingLibraryID != "" || state.Detail == nil || !tester.Focused("Install 2.0.0") {
			t.Fatalf("%s should only cancel the warning and focus its trigger", action)
		}
	}
	if err := tester.Click("Install 2.0.0"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Install anyway") {
		t.Fatalf("incompatible version did not require confirmation: %q", tester.Texts())
	}
	type installCall struct {
		library string
		version models.ForgeVersion
	}
	installCalls := make(chan installCall, 1)
	state.OnInstall = func(library string, version models.ForgeVersion) {
		installCalls <- installCall{library: library, version: version}
	}
	if err := tester.Click("Install anyway"); err != nil {
		t.Fatal(err)
	}
	var call installCall
	select {
	case call = <-installCalls:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for confirmed install")
	}
	if call.library != "lib" {
		t.Fatalf("install library=%q; want %q", call.library, "lib")
	}
	if call.version.ID != 8 || call.version.Version != "2.0.0" {
		t.Fatalf("confirmation installed version=%+v; want ID=8, version=2.0.0", call.version)
	}
}

func TestRegistryInstallGating(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		stale, busy, installed bool
		want                   bool
	}{
		{name: "eligible", want: true}, {name: "stale", stale: true}, {name: "busy", busy: true}, {name: "installed", installed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := registryState(&registryBackend{})
			backend := state.Backend.(*registryBackend)
			state.SelectedItem = ptr(searchItem(models.ForgeKindMod, 5, "Sample"))
			state.Results = &models.ForgeSearchResponse{Mods: models.ForgeSearchPage{Stale: tc.stale, Items: []models.ForgeSearchItem{*state.SelectedItem}}, Addons: models.ForgeSearchPage{}}
			state.Detail = &models.ForgeDetail{Name: "Sample", Kind: models.ForgeKindMod, ID: 5}
			state.Versions = &models.ForgeVersionsPage{Kind: models.ForgeKindMod, ItemID: 5, Versions: []models.ForgeVersion{{Kind: models.ForgeKindMod, ItemID: 5, ID: 7, Version: "1.0.0"}}}
			backend.workspace.ModsByLibraryID["lib"] = nil
			if tc.busy {
				state.BusyLibraryIDs = map[string]bool{"lib": true}
			}
			if tc.installed {
				id := uint64(5)
				ver := "1.0.0"
				backend.workspace.ModsByLibraryID["lib"] = []models.ModSummary{{ForgeID: &id, Version: &ver}}
			}
			calls := 0
			state.OnInstall = func(string, models.ForgeVersion) { calls++ }
			tester := ui.NewTester(func() { registryPageForTest(state) }, 1000, 800)
			if err := tester.Click(locales.RegistryDetailChooseVersion()); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			_ = tester.Click("Install 1.0.0")
			if tc.want {
				deadline := time.Now().Add(time.Second)
				for calls == 0 && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
			}
			if (calls == 1) != tc.want {
				t.Fatalf("eligible=%v install calls=%d; texts=%q", tc.want, calls, tester.Texts())
			}
		})
	}
}

func TestRegistryParentRequirementMustBeVerifiedAndSatisfied(t *testing.T) {
	for _, tc := range []struct {
		name, version, constraint string
		present, want             bool
	}{{"missing", "", "^1.0.0", false, false}, {"no version", "", "^1.0.0", true, false}, {"empty constraint", "1.2.0", "", true, false}, {"compatible", "1.2.0", "^1.0.0", true, true}, {"mismatch", "2.1.0", "^1.0.0", true, false}} {
		t.Run(tc.name, func(t *testing.T) {
			state := registryState(&registryBackend{})
			backend := state.Backend.(*registryBackend)
			parentID := uint32(44)
			parentGUID := "parent.guid"
			constraint := tc.constraint
			detached := false
			state.SelectedItem = &models.ForgeSearchItem{Kind: models.ForgeKindAddon, ID: 2, Name: "Addon", ParentModID: &parentID, ParentModGUID: &parentGUID, ModVersionConstraint: &constraint, IsDetached: &detached}
			state.Results = emptyResponse("3.8.3")
			state.Versions = &models.ForgeVersionsPage{Kind: models.ForgeKindAddon, ItemID: 2}
			backend.workspace.ModsByLibraryID["lib"] = nil
			if tc.present {
				forgeID := uint64(parentID)
				guid := parentGUID
				ver := tc.version
				backend.workspace.ModsByLibraryID["lib"] = []models.ModSummary{{ForgeID: &forgeID, ForgeGUID: &guid, Version: &ver}}
			}
			if got := state.canInstall(models.ForgeVersion{Kind: models.ForgeKindAddon, ItemID: 2, ID: 3, Version: "1.0.0"}, backend.workspace); got != tc.want {
				t.Fatalf("canInstall=%v want %v", got, tc.want)
			}
		})
	}
}

func TestRegistryKeyboardActivationRejectsNestedButton(t *testing.T) {
	for _, tc := range []struct {
		key    string
		target bool
		want   bool
	}{{"Enter", true, true}, {" ", true, true}, {"Enter", false, false}, {" ", false, false}} {
		if got := logic.ShouldActivateRegistryItem(tc.key, tc.target); got != tc.want {
			t.Errorf("key %q target %v: got %v", tc.key, tc.target, got)
		}
	}
	rowActivations, nestedActivations := 0, 0
	tester := ui.NewTester(func() {
		row := ui.Button("Registry item")
		row.Children(func() {
			nested := ui.Button("Nested action")
			nested.OnClick(func() {
				nestedActivations++
			})
		})
		row.OnClick(func() {
			rowActivations++
		})
	}, 600, 300)
	if err := tester.Click("Nested action"); err != nil {
		t.Fatal(err)
	}
	beforeKeyboard := nestedActivations
	tester.Key(0, ui.KeyEnter)
	if nestedActivations <= beforeKeyboard || rowActivations != 0 {
		t.Fatalf("nested keyboard activation leaked to row: nested=%d row=%d", nestedActivations, rowActivations)
	}
}

func registryState(backend *registryBackend) *RegistryState {
	workspace := &models.LibraryWorkspace{ActiveLibraryID: stringPointer("lib"), Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{ID: "lib", Name: "Test"})}, ModsByLibraryID: map[string][]models.ModSummary{"lib": {}}, Settings: config.DefaultSettings()}
	backend.workspace = workspace
	return &RegistryState{Backend: backend, Theme: uiapp.Light(), Kind: "All", Sort: "Relevance", View: "list", Page: 1}
}

func bindRegistryTestResultsScope(state *RegistryState) {
	if state == nil || state.Results == nil {
		return
	}
	if !state.resultsScopeKnown {
		workspace, generation, generationKnown, err := registryWorkspaceSnapshot(state.Backend)
		if err == nil {
			state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, workspace)
			state.resultsScopeGeneration, state.resultsScopeGenerationKnown = generation, generationKnown
		}
	}
	state.Results.ScopeToken = "registry-test-scope-token"
	state.resultsScopeToken = state.Results.ScopeToken
	state.observedSearchScope = state.resultsScope
	state.observedSearchScopeKnown = state.resultsScopeKnown
	state.observedScopeGeneration = state.resultsScopeGeneration
	state.observedScopeGenerationKnown = state.resultsScopeGenerationKnown
	state.searchScopeInitialized = true
}

func emptyResponse(spt string) *models.ForgeSearchResponse {
	return &models.ForgeSearchResponse{SPTVersion: spt, Mods: models.ForgeSearchPage{Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}}, Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}}}
}
func uint32Pointer(v uint32) *uint32 { return &v }
