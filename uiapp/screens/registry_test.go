package screens

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/logic"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type registryBackend struct {
	uiapp.Backend
	workspace   *models.LibraryWorkspace
	search      func(string, uint32, uint32, uint32) (*models.ForgeSearchResponse, error)
	searchCalls int
}

func (b *registryBackend) ForgeSearch(q string, mod, addon, per uint32) (*models.ForgeSearchResponse, error) {
	b.searchCalls++
	if b.search != nil {
		return b.search(q, mod, addon, per)
	}
	return emptyResponse("3.8.3"), nil
}
func (b *registryBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	return b.workspace, nil
}

func TestRegistryNoLibraryStateAndSearch(t *testing.T) {
	state := &RegistryState{Backend: &registryBackend{workspace: &models.LibraryWorkspace{Libraries: []models.LibraryEntry{}}}, Theme: uiapp.Light()}
	managed := false
	state.OnManageLibraries = func() { managed = true }
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	if !tester.HasText("No Active SPT Library") || !tester.HasText("Select or create an SPT library to browse compatible mods.") || !tester.HasText("Manage Libraries") {
		t.Fatalf("expected no-library action, got %q", tester.Texts())
	}
	if _, ok := tester.Access("Compass"); !ok {
		t.Fatal("centered compass icon is missing")
	}
	button, ok := tester.AccessByRole(ui.RoleButton, "Manage Libraries")
	if !ok || button.Bounds.W > 200 || button.Bounds.H > 48 {
		t.Fatalf("manage libraries button should be compact, got %+v (present=%v)", button.Bounds, ok)
	}
	icon, _ := tester.Access("Compass")
	title, _ := tester.Access("No Active SPT Library")
	helper, _ := tester.Access("Select or create an SPT library to browse compatible mods.")
	if icon.Bounds.H < 40 || title.Bounds.H < 16 || helper.Bounds.H < 13 || button.Bounds.W > 128 {
		t.Fatalf("empty state hierarchy/action should match the reference: icon=%+v title=%+v helper=%+v button=%+v", icon.Bounds, title.Bounds, helper.Bounds, button.Bounds)
	}
	if title.Bounds.Y < icon.Bounds.Y+icon.Bounds.H+8 || helper.Bounds.Y < title.Bounds.Y+title.Bounds.H+8 || button.Bounds.Y < helper.Bounds.Y+helper.Bounds.H+8 {
		t.Fatalf("empty state elements are too tightly spaced: icon=%+v title=%+v helper=%+v button=%+v", icon.Bounds, title.Bounds, helper.Bounds, button.Bounds)
	}
	if err := tester.Click("Manage Libraries"); err != nil {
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
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	if tester.HasText("No Active SPT Library") || !tester.HasText("No Registry results") {
		t.Fatalf("active library should show Registry even when library list is empty, got %q", tester.Texts())
	}
}

func TestRegistryStartsBrowseWithEmptyQuery(t *testing.T) {
	backend := &registryBackend{}
	state := registryState(backend)
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	if backend.searchCalls != 1 {
		t.Fatalf("initial empty-query browse calls=%d; want 1", backend.searchCalls)
	}
	waitForText(t, tester, "No Registry results")
}

func TestRegistryDetailUsesSideInspector(t *testing.T) {
	state := registryState(&registryBackend{})
	item := searchItem(models.ForgeKindMod, 7, "Result item")
	state.Results = &models.ForgeSearchResponse{Mods: models.ForgeSearchPage{Items: []models.ForgeSearchItem{item}, Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}}, Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}}}
	state.SelectedItem = &item
	state.Detail = &models.ForgeDetail{Name: "Inspector detail", Kind: models.ForgeKindMod, ID: 7}
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	var result ui.AccessInfo
	resultOK := false
	for _, node := range tester.AccessAll() {
		if node.Role == ui.RoleButton && strings.HasPrefix(node.Name, "Result item") {
			result, resultOK = node, true
			break
		}
	}
	detail, detailOK := tester.Access("Inspector detail")
	if !resultOK || !detailOK || detail.Bounds.X < result.Bounds.X+result.Bounds.W {
		t.Fatalf("expected detail inspector beside results: result=%+v (%v), detail=%+v (%v)", result.Bounds, resultOK, detail.Bounds, detailOK)
	}
}

func TestRegistryToolbarAndInspectorParity(t *testing.T) {
	state := registryState(&registryBackend{})
	state.Results = responseWithMod("Demo result")
	state.Detail = &models.ForgeDetail{Name: "Demo details"}
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 600, 650)
	for _, label := range []string{"Search Forge", "Sort Registry results", "Grid view", "List view", "Icons view", "Previous page", "Next page", "Close details"} {
		node, ok := tester.Access(label)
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
	if err := tester.Click("Icons view"); err != nil {
		t.Fatal(err)
	}
	item, ok := tester.AccessByRole(ui.RoleButton, "Demo result")
	if !ok || item.Bounds.W != 142 || item.Bounds.H != 142 {
		t.Fatalf("icon result has the wrong bounds: %+v (present=%v)", item.Bounds, ok)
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
	state.search(nil)
	<-oldStarted
	state.mu.Lock()
	state.Query = "new"
	state.Page = 1
	state.mu.Unlock()
	state.search(nil)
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
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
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
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	if backend.searchCalls != 0 {
		t.Fatalf("search ran before debounce: %d", backend.searchCalls)
	}
	time.Sleep(301 * time.Millisecond)
	tester.Frame()
	waitForText(t, tester, "No Registry results")
	if backend.searchCalls != 1 {
		t.Fatalf("debounced search calls=%d", backend.searchCalls)
	}
}

func TestRegistryConfirmationCancelsWhenLibraryChanges(t *testing.T) {
	called := false
	state := &RegistryState{PendingLibraryID: "old", Backend: &registryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: stringPointer("new")}}, SelectedVersion: &models.ForgeVersion{ID: 4}, ConfirmIncompatible: true}
	state.OnInstall = func(string, models.ForgeVersion) { called = true }
	state.ConfirmInstall(nil, state.Backend.(*registryBackend).workspace)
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
		{name: "known empty", response: emptyResponse("3.8.3"), want: "SPT 3.8.3"},
		{name: "unknown empty", response: emptyResponse(""), want: "SPT compatibility is unknown"},
		{name: "stale", response: &models.ForgeSearchResponse{SPTVersion: "3.8.3", Mods: models.ForgeSearchPage{Stale: true}, Addons: models.ForgeSearchPage{}}, want: "cached Registry results"},
		{name: "retry", err: os.ErrInvalid, want: "Retry"},
		{name: "offline", err: errors.New("network offline"), want: "Offline"},
		{name: "rate limit", err: errors.New("429 rate limit"), want: "rate limit reached"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &registryBackend{search: func(string, uint32, uint32, uint32) (*models.ForgeSearchResponse, error) { return tc.response, tc.err }}
			state := registryState(backend)
			if tc.name != "retry" {
				state.Results = tc.response
			}
			tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1100, 800)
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
	goodConstraint, badConstraint := "^3.0.0", ">=9.0.0"
	state.Versions = &models.ForgeVersionsPage{Kind: models.ForgeKindMod, ItemID: 5, Versions: []models.ForgeVersion{{Kind: models.ForgeKindMod, ItemID: 5, ID: 7, Version: "1.0.0", SPTVersionConstraint: &goodConstraint}, {Kind: models.ForgeKindMod, ItemID: 5, ID: 8, Version: "2.0.0", SPTVersionConstraint: &badConstraint}}}
	state.CompatibleOnly = true
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	if !tester.HasText("Install 1.0.0") || tester.HasText("Install 2.0.0") {
		t.Fatalf("compatibility filter failed: %q", tester.Texts())
	}
	state.CompatibleOnly = false
	tester.Frame()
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

func countResultButtons(tester *ui.Tester, name string) int {
	count := 0
	for _, node := range tester.AccessAll() {
		if node.Role == ui.RoleButton && node.Name == name {
			count++
		}
	}
	return count
}

func TestRegistryUnevenAllPagesDoNotDuplicateItems(t *testing.T) {
	a := searchItem(models.ForgeKindMod, 1, "Shared")
	b := searchItem(models.ForgeKindAddon, 2, "Addon")
	backend := &registryBackend{}
	state := registryState(backend)
	state.Results = &models.ForgeSearchResponse{Mods: models.ForgeSearchPage{Items: []models.ForgeSearchItem{a}, Pagination: models.ForgePageInfo{LastPage: uint32Pointer(3)}}, Addons: models.ForgeSearchPage{Items: []models.ForgeSearchItem{b, a}, Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}}}
	state.Page = 1
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	if countResultButtons(tester, "Shared") != 1 {
		t.Fatalf("duplicate combined result buttons: %+v", tester.AccessAll())
	}
	backend.search = func(_ string, mod, addon, _ uint32) (*models.ForgeSearchResponse, error) {
		if mod == 2 {
			return &models.ForgeSearchResponse{Mods: models.ForgeSearchPage{Items: []models.ForgeSearchItem{a}, Pagination: models.ForgePageInfo{LastPage: uint32Pointer(3)}}, Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}}}, nil
		}
		return state.Results, nil
	}
	if err := tester.Click("Next page"); err != nil {
		t.Fatal(err)
	}
	if countResultButtons(tester, "Shared") != 1 || countResultButtons(tester, "Addon") != 0 {
		t.Fatalf("uneven page produced incorrect result buttons: %+v", tester.AccessAll())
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
			tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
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

func TestRegistryActiveLibraryAndArchiveInstallUseRealBackend(t *testing.T) {
	f := testkit.NewFixture(t)
	backend := uiapp.NewDesktopBackend(f.App, nil)
	workspace, err := backend.GetLibraryWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	archive := f.WriteArchive("registry-real-install", "package.json")
	accepted, err := backend.InstallModArchives(models.InstallModArchivesInput{TaskID: "registry-test", LibraryID: *workspace.ActiveLibraryID, ArchivePaths: []string{archive}})
	if err != nil {
		t.Fatal(err)
	}
	if !accepted.Accepted {
		t.Fatal("backend rejected archive install")
	}
	f.App.Library.Wait()
	workspace, err = backend.GetLibraryWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	mods := workspace.ModsByLibraryID[*workspace.ActiveLibraryID]
	if len(mods) != 1 {
		t.Fatalf("workspace mods=%d", len(mods))
	}
	if mods[0].InstalledPath == nil {
		t.Fatal("installed path missing from workspace")
	}
	if _, err := os.Stat(filepath.Join(*mods[0].InstalledPath, "SPT", "user", "mods", "registry-real-install", "package.json")); err != nil {
		t.Fatalf("installed file missing on disk: %v", err)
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
	tester := ui.NewTester(func(c *ui.Context) {
		row := ui.Button(c, "Registry item")
		row.Children(func() {
			nested := ui.Button(c, "Nested action")
			if nested.Clicked() {
				nestedActivations++
			}
		})
		if row.Clicked() {
			rowActivations++
		}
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
func emptyResponse(spt string) *models.ForgeSearchResponse {
	return &models.ForgeSearchResponse{SPTVersion: spt, Mods: models.ForgeSearchPage{Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}}, Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}}}
}
func uint32Pointer(v uint32) *uint32 { return &v }
func TestRegistryResultLabelsUseItemInputs(t *testing.T) {
	teaser := "Synthetic record"
	cases := []struct {
		name   string
		item   models.ForgeSearchItem
		filter string
		want   string
		compat string
		absent string
	}{
		{
			name:   "mod with active library and no item compatibility data",
			item:   models.ForgeSearchItem{Kind: models.ForgeKindMod, ID: 1, Name: "Alpha", Teaser: &teaser},
			filter: "4.0.11",
			want:   "Synthetic record",
			compat: "Untested",
			absent: "SPT 4.0.11",
		},
		{
			name:   "addon with parent name",
			item:   models.ForgeSearchItem{Kind: models.ForgeKindAddon, ID: 2, Name: "Beta", ParentModName: ptr("Alpha")},
			filter: "4.0.11",
			want:   "Extends Alpha",
			compat: "Untested",
			absent: "Cannot verify",
		},
		{
			name:   "addon without parent name",
			item:   models.ForgeSearchItem{Kind: models.ForgeKindAddon, ID: 3, Name: "Gamma", Teaser: &teaser},
			filter: "4.0.11",
			want:   "Synthetic record",
			compat: "Untested",
			absent: "Extends",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := registryState(&registryBackend{})
			state.Backend.(*registryBackend).workspace.Libraries[0].Summary.SPTVersion = &tc.filter
			state.Results = &models.ForgeSearchResponse{SPTVersion: tc.filter}
			tester := ui.NewTester(func(c *ui.Context) {
				renderRegistryItems(c, state, []models.ForgeSearchItem{tc.item})
			}, 1000, 800)
			if !tester.HasText(tc.want) {
				t.Fatalf("missing %q in %q", tc.want, tester.Texts())
			}
			if !tester.HasText(tc.compat) {
				t.Fatalf("missing compatibility %q in %q", tc.compat, tester.Texts())
			}
			if tester.HasText(tc.absent) {
				t.Fatalf("unexpected %q in %q", tc.absent, tester.Texts())
			}
		})
	}
}

func searchItem(kind models.ForgeKind, id uint32, name string) models.ForgeSearchItem {
	return models.ForgeSearchItem{Kind: kind, ID: id, Name: name}
}
func ptr[T any](v T) *T { return &v }
func countText(texts []string, want string) int {
	n := 0
	for _, s := range texts {
		if s == want {
			n++
		}
	}
	return n
}

func waitForText(t *testing.T, tester *ui.Tester, want string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if tester.HasText(want) {
			return
		}
		time.Sleep(time.Millisecond)
		tester.Frame()
	}
	t.Fatalf("%q did not appear; texts=%q", want, tester.Texts())
}

func stringPointer(value string) *string { return &value }

func TestRegistryAddonInspectorParityDetails(t *testing.T) {
	parentGUID := "com.example.visual.alpha"
	constraint := "*"
	detailURL := "http://127.0.0.1:9099/api/v0/addon/201"
	parentURL := "http://127.0.0.1:9099/api/v0/mod/101"
	workspace := &models.LibraryWorkspace{
		ActiveLibraryID: stringPointer("lib"),
		Libraries:       []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{ID: "lib", Name: "Demo Library", SPTVersion: stringPointer("4.0.11")})},
		ModsByLibraryID: map[string][]models.ModSummary{"lib": {{ID: "local-1", LibraryID: "lib", Name: "ExampleServerMod", Version: stringPointer("1.0.0"), Source: ptr(models.ModSourceLocal)}}},
		Settings:        config.DefaultSettings(),
	}
	backend := &registryBackend{workspace: workspace}
	state := registryState(backend)
	state.Backend.(*registryBackend).workspace = workspace
	item := models.ForgeSearchItem{
		Kind: models.ForgeKindAddon, ID: 201, Name: "Beta Visual Addon",
		ParentModID: uint32Pointer(101), ParentModGUID: &parentGUID, ParentModName: stringPointer("Alpha Visual Mod"),
		ModVersionConstraint: &constraint, IsDetached: ptr(false),
	}
	state.SelectedItem = &item
	state.Detail = &models.ForgeDetail{
		Kind: models.ForgeKindAddon, ID: 201, Name: "Beta Visual Addon", DetailURL: &detailURL,
		Parent:               &models.ForgeAddonParent{ID: 101, GUID: parentGUID, Name: "Alpha Visual Mod", DetailURL: &parentURL},
		ModVersionConstraint: &constraint, IsDetached: ptr(false),
	}
	state.Versions = &models.ForgeVersionsPage{
		Kind: models.ForgeKindAddon, ItemID: 201,
		Versions:   []models.ForgeVersion{{Kind: models.ForgeKindAddon, ItemID: 201, ID: 501, Version: "1.0.0", Description: stringPointer("Synthetic version"), SPTVersionConstraint: stringPointer("4.0.11"), ContentLength: 1024}},
		Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)},
	}
	state.Results = emptyResponse("4.0.11")
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	for _, label := range []string{
		"registry.parent.panel", "registry.parent.heading", "registry.parent.require", "registry.parent.status",
		"registry.match.panel", "registry.match.heading", "registry.match.description", "registry.match.select",
		"registry.archive.note", "registry.versions.heading", "registry.version.count", "registry.version.row.0",
		"registry.version.constraint.0", "registry.version.description.0", "Install 1.0.0",
	} {
		if _, ok := tester.Find(label); !ok {
			t.Errorf("inspector detail %q missing: %q", label, tester.Texts())
		}
	}
	for _, text := range []string{
		"Parent Mod Requirement", "Required parent is not installed", "Requires: Alpha Visual Mod (*)",
		"Extends Alpha Visual Mod", "MATCH EXISTING INSTALL", "Choose a local mod to record its Forge identity and version.",
		"Archive structure and safety are verified locally upon download.", "VERSIONS & COMPATIBILITY", "1 version(s)",
		"v1.0.0", "Latest", "1 KB", "SPT 4.0.11", "Synthetic version",
	} {
		if !tester.HasText(text) {
			t.Errorf("inspector text %q missing: %q", text, tester.Texts())
		}
	}
}
