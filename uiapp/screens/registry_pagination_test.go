package screens

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
)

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
	state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, backend.workspace)
	bindRegistryTestResultsScope(state)
	state.Page = 1
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	if countResultButtons(tester, "Shared") != 1 {
		t.Fatalf("duplicate combined result buttons: %+v", tester.AccessAll())
	}
	backend.search = func(_ string, mod, addon, _ uint32) (*models.ForgeSearchResponse, error) {
		if mod != 2 || addon != 1 {
			t.Errorf("uneven shared page requested Forge pages mod=%d add-on=%d; want mod=2 add-on=1", mod, addon)
		}
		if mod == 2 {
			return &models.ForgeSearchResponse{
				Mods:   models.ForgeSearchPage{Items: []models.ForgeSearchItem{a}, Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: uint32Pointer(3)}},
				Addons: models.ForgeSearchPage{Items: []models.ForgeSearchItem{b, a}, Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(1)}},
			}, nil
		}
		return state.Results, nil
	}
	if err := tester.Click("Next page"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := state.WaitForAsyncWorkForTesting(ctx); err != nil {
		t.Fatalf("wait for uneven page response: %v", err)
	}
	tester.Frame()
	if countResultButtons(tester, "Shared") != 1 || countResultButtons(tester, "Addon") != 0 {
		t.Fatalf("uneven page produced incorrect result buttons: %+v", tester.AccessAll())
	}
}

func TestRegistrySearchClampsOnlyWithinMatchingScope(t *testing.T) {
	for _, tc := range []struct {
		name          string
		changeScope   func(*RegistryState, *registryBackend)
		wantModPage   uint32
		wantAddonPage uint32
	}{
		{name: "same scope", wantModPage: 2, wantAddonPage: 1},
		{
			name: "query changed",
			changeScope: func(state *RegistryState, _ *registryBackend) {
				state.Query = "new query"
			},
			wantModPage: 1, wantAddonPage: 1,
		},
		{
			name: "library changed",
			changeScope: func(_ *RegistryState, backend *registryBackend) {
				backend.workspace.ActiveLibraryID = stringPointer("other-library")
			},
			wantModPage: 1, wantAddonPage: 1,
		},
		{
			name: "Forge endpoint changed",
			changeScope: func(_ *RegistryState, backend *registryBackend) {
				backend.workspace.Settings.ForgeEndpoint = "http://127.0.0.1:12345"
			},
			wantModPage: 1, wantAddonPage: 1,
		},
		{
			name: "active SPT version changed",
			changeScope: func(_ *RegistryState, backend *registryBackend) {
				version := "4.0.11"
				backend.workspace.Libraries[0].Summary.SPTVersion = &version
			},
			wantModPage: 1, wantAddonPage: 1,
		},
		{
			name: "mod last page missing",
			changeScope: func(state *RegistryState, _ *registryBackend) {
				state.Results.Mods.Pagination.LastPage = nil
			},
			wantModPage: 2, wantAddonPage: 1,
		},
		{
			name: "mod last page zero",
			changeScope: func(state *RegistryState, _ *registryBackend) {
				state.Results.Mods.Pagination.LastPage = uint32Pointer(0)
			},
			wantModPage: 2, wantAddonPage: 1,
		},
		{
			name: "add-on last page missing",
			changeScope: func(state *RegistryState, _ *registryBackend) {
				state.Results.Addons.Pagination.LastPage = nil
			},
			wantModPage: 2, wantAddonPage: 2,
		},
		{
			name: "add-on last page zero",
			changeScope: func(state *RegistryState, _ *registryBackend) {
				state.Results.Addons.Pagination.LastPage = uint32Pointer(0)
			},
			wantModPage: 2, wantAddonPage: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &registryBackend{}
			state := registryState(backend)
			state.Query = "original query"
			state.Page = 2
			state.Results = &models.ForgeSearchResponse{
				Mods:   models.ForgeSearchPage{Pagination: models.ForgePageInfo{LastPage: uint32Pointer(2)}},
				Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}},
			}
			state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, backend.workspace)
			bindRegistryTestResultsScope(state)
			if tc.changeScope != nil {
				tc.changeScope(state, backend)
			}

			var gotModPage, gotAddonPage uint32
			backend.search = func(_ string, modPage, addonPage, _ uint32) (*models.ForgeSearchResponse, error) {
				gotModPage, gotAddonPage = modPage, addonPage
				return emptyResponse("3.8.3"), nil
			}
			state.search(nil)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := state.WaitForAsyncWorkForTesting(ctx); err != nil {
				t.Fatalf("wait for scoped Registry search: %v", err)
			}
			if gotModPage != tc.wantModPage || gotAddonPage != tc.wantAddonPage {
				t.Fatalf("Forge pages = mod %d add-on %d; want mod %d add-on %d", gotModPage, gotAddonPage, tc.wantModPage, tc.wantAddonPage)
			}
		})
	}
}

func TestRegistryUnknownLastPageMetadataDoesNotClampOrHideResults(t *testing.T) {
	for _, tc := range []struct {
		name string
		last *uint32
	}{
		{name: "missing", last: nil},
		{name: "zero", last: uint32Pointer(0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &registryBackend{}
			state := registryState(backend)
			state.Query = "metadata query"
			state.debounceQuery = state.Query
			state.Page = 2
			state.Results = &models.ForgeSearchResponse{
				Mods: models.ForgeSearchPage{
					Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 12, "Page two mod")},
					Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: tc.last},
				},
				Addons: models.ForgeSearchPage{
					Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindAddon, 34, "Page two add-on")},
					Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: tc.last},
				},
			}
			state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, backend.workspace)
			bindRegistryTestResultsScope(state)
			state.resultsPage, state.resultsModPage, state.resultsAddonPage = 2, 2, 2
			state.resultsPageKnown = true

			tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
			if state.Page != 2 || !tester.HasText("Page 2 of ?") || !tester.HasText("Page two mod") || !tester.HasText("Page two add-on") {
				t.Fatalf("unknown last-page metadata clamped or hid page 2: page=%d UI=%q", state.Page, tester.Texts())
			}
			next, ok := tester.AccessByRole(ui.RoleButton, "Next page")
			if !ok || next.Disabled {
				t.Fatalf("unknown last-page metadata disabled Next page: %+v (present=%v)", next, ok)
			}
		})
	}
}

func TestRegistryUnknownPageMetadataDoesNotReusePriorCategoryLimits(t *testing.T) {
	backend := &registryBackend{}
	state := registryState(backend)
	state.Query, state.debounceQuery = "unknown page limits", "unknown page limits"
	state.Results = &models.ForgeSearchResponse{
		Mods: models.ForgeSearchPage{
			Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 1, "Page one mod")},
			Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(3)},
		},
		Addons: models.ForgeSearchPage{
			Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindAddon, 9, "Page one add-on")},
			Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(1)},
		},
	}
	state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, backend.workspace)
	bindRegistryTestResultsScope(state)
	state.resultsPage, state.resultsModPage, state.resultsAddonPage = 1, 1, 1
	state.resultsPageKnown = true
	calls := make(chan [2]uint32, 2)
	backend.search = func(_ string, modPage, addonPage, _ uint32) (*models.ForgeSearchResponse, error) {
		calls <- [2]uint32{modPage, addonPage}
		modName := "Page two mod"
		modLastPage := (*uint32)(nil)
		addonLastPage := uint32Pointer(0)
		if modPage == 3 {
			modName = "Page three mod"
			modLastPage = uint32Pointer(0)
			addonLastPage = nil
		}
		return &models.ForgeSearchResponse{
			Mods: models.ForgeSearchPage{
				Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, modPage, modName)},
				Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(modPage), LastPage: modLastPage},
			},
			Addons: models.ForgeSearchPage{
				Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(addonPage), LastPage: addonLastPage},
			},
		}, nil
	}
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)

	if err := tester.Click("Next page"); err != nil {
		t.Fatal(err)
	}
	waitForRegistryAsync(t, state)
	tester.Frame()
	if got := <-calls; got != [2]uint32{2, 1} {
		t.Fatalf("second-page category requests = %v; want mod 2, add-on 1", got)
	}
	if !tester.HasText("Page 2 of ?") || !tester.HasText("Page two mod") || tester.HasText("Page one mod") || tester.HasText("Page one add-on") {
		t.Fatalf("unknown page metadata reused stale limits or rendered old items: %q", tester.Texts())
	}
	if state.Results.Mods.Pagination.LastPage != nil || state.Results.Addons.Pagination.LastPage == nil || *state.Results.Addons.Pagination.LastPage != 0 {
		t.Fatalf("unknown metadata was rewritten from stale category limits: mods=%+v addons=%+v", state.Results.Mods.Pagination, state.Results.Addons.Pagination)
	}
	if next, ok := tester.AccessByRole(ui.RoleButton, "Next page"); !ok || next.Disabled {
		t.Fatalf("unknown metadata disabled Next page: %+v (present=%v)", next, ok)
	}

	if err := tester.Click("Next page"); err != nil {
		t.Fatal(err)
	}
	waitForRegistryAsync(t, state)
	tester.Frame()
	if got := <-calls; got != [2]uint32{3, 3} {
		t.Fatalf("third-page category requests = %v; want mod 3, add-on 3 with unknown limits", got)
	}
	if !tester.HasText("Page 3 of ?") || !tester.HasText("Page three mod") || tester.HasText("Page two mod") || tester.HasText("Page one add-on") {
		t.Fatalf("unknown page metadata reused stale limits or rendered the wrong items: %q", tester.Texts())
	}
	if next, ok := tester.AccessByRole(ui.RoleButton, "Next page"); !ok || next.Disabled {
		t.Fatalf("unknown third-page metadata disabled Next page: %+v (present=%v)", next, ok)
	}
}

func TestRegistryDoesNotRenderClampedCategoryWhenItsLastPageExpands(t *testing.T) {
	backend := &registryBackend{}
	state := registryState(backend)
	state.Query, state.debounceQuery = "expanded category metadata", "expanded category metadata"
	state.Results = &models.ForgeSearchResponse{
		Mods: models.ForgeSearchPage{
			Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 1, "Page one mod")},
			Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(3)},
		},
		Addons: models.ForgeSearchPage{
			Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindAddon, 9, "Page one add-on")},
			Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(1)},
		},
	}
	state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, backend.workspace)
	bindRegistryTestResultsScope(state)
	state.resultsPage, state.resultsModPage, state.resultsAddonPage = 1, 1, 1
	state.resultsPageKnown = true
	var requestedPages [][2]uint32
	backend.search = func(_ string, modPage, addonPage, _ uint32) (*models.ForgeSearchResponse, error) {
		requestedPages = append(requestedPages, [2]uint32{modPage, addonPage})
		if len(requestedPages) == 1 {
			if modPage != 2 || addonPage != 1 {
				t.Errorf("initial requested pages mod=%d add-on=%d; want mod=2 add-on=1", modPage, addonPage)
			}
			return &models.ForgeSearchResponse{
				Mods: models.ForgeSearchPage{
					Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 2, "Page two mod")},
					Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: uint32Pointer(3)},
				},
				Addons: models.ForgeSearchPage{
					Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindAddon, 9, "Expanded add-on page one")},
					Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(3)},
				},
			}, nil
		}
		if modPage != 2 || addonPage != 2 {
			t.Errorf("expanded requested pages mod=%d add-on=%d; want mod=2 add-on=2", modPage, addonPage)
		}
		return &models.ForgeSearchResponse{
			Mods: models.ForgeSearchPage{
				Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 2, "Page two mod")},
				Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: uint32Pointer(3)},
			},
			Addons: models.ForgeSearchPage{
				Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindAddon, 10, "Page two add-on")},
				Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: uint32Pointer(3)},
			},
		}, nil
	}
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	if err := tester.Click("Next page"); err != nil {
		t.Fatal(err)
	}
	waitForRegistryAsync(t, state)
	tester.Frame()
	if state.Results == nil || state.resultsAddonPage != 2 || len(requestedPages) != 2 || requestedPages[1] != [2]uint32{2, 2} ||
		!tester.HasText("Page two mod") || !tester.HasText("Page two add-on") || tester.HasText("Expanded add-on page one") {
		t.Fatalf("page 1 add-on data was rendered as shared page 2: request page=%d UI=%q results=%+v", state.resultsAddonPage, tester.Texts(), state.Results)
	}
}

func TestRegistryHidesMismatchedCurrentPageWhenLastPageIsUnknown(t *testing.T) {
	backend := &registryBackend{}
	state := registryState(backend)
	state.Query, state.debounceQuery = "unknown current page", "unknown current page"
	state.Results = &models.ForgeSearchResponse{
		Mods: models.ForgeSearchPage{
			Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 1, "Page one mod")},
			Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(3)},
		},
		Addons: models.ForgeSearchPage{
			Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindAddon, 9, "Page one add-on")},
			Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1)},
		},
	}
	state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, backend.workspace)
	bindRegistryTestResultsScope(state)
	state.resultsPage, state.resultsModPage, state.resultsAddonPage = 1, 1, 1
	state.resultsPageKnown = true
	backend.search = func(_ string, modPage, addonPage, _ uint32) (*models.ForgeSearchResponse, error) {
		if modPage != 2 || addonPage != 2 {
			t.Errorf("unknown-bound request pages mod=%d add-on=%d; want mod=2 add-on=2", modPage, addonPage)
		}
		return &models.ForgeSearchResponse{
			Mods: models.ForgeSearchPage{
				Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 2, "Page two mod")},
				Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: uint32Pointer(3)},
			},
			Addons: models.ForgeSearchPage{
				Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindAddon, 9, "Clamped add-on page one")},
				Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1)},
			},
		}, nil
	}
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	if err := tester.Click("Next page"); err != nil {
		t.Fatal(err)
	}
	waitForRegistryAsync(t, state)
	tester.Frame()
	if !tester.HasText("Page two mod") || tester.HasText("Clamped add-on page one") || state.resultsAddonPage != 2 {
		t.Fatalf("page-1 add-on response appeared on shared page 2 with unknown bounds: request=%d UI=%q", state.resultsAddonPage, tester.Texts())
	}
}

func TestRegistryClampsExpandedCategoryToFreshLastPage(t *testing.T) {
	backend := &registryBackend{}
	state := registryState(backend)
	state.Query, state.debounceQuery, state.Page = "partial category growth", "partial category growth", 5
	state.Results = &models.ForgeSearchResponse{
		Mods: models.ForgeSearchPage{
			Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 5, "Page five mod")},
			Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(5), LastPage: uint32Pointer(6)},
		},
		Addons: models.ForgeSearchPage{
			Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindAddon, 1, "Page one add-on")},
			Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(1)},
		},
	}
	state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, backend.workspace)
	bindRegistryTestResultsScope(state)
	state.resultsPage, state.resultsModPage, state.resultsAddonPage = 5, 5, 1
	state.resultsPageKnown = true
	var requestedPages [][2]uint32
	backend.search = func(_ string, modPage, addonPage, _ uint32) (*models.ForgeSearchResponse, error) {
		requestedPages = append(requestedPages, [2]uint32{modPage, addonPage})
		if len(requestedPages) == 1 {
			if modPage != 5 || addonPage != 1 {
				t.Errorf("partial-growth request pages mod=%d add-on=%d; want mod=5 add-on=1", modPage, addonPage)
			}
			return &models.ForgeSearchResponse{
				Mods: models.ForgeSearchPage{
					Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 5, "Page five mod")},
					Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(5), LastPage: uint32Pointer(6)},
				},
				Addons: models.ForgeSearchPage{
					Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindAddon, 1, "Expanded add-on page one")},
					Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(2)},
				},
			}, nil
		}
		if modPage != 5 || addonPage != 2 {
			t.Errorf("bounded partial-growth request pages mod=%d add-on=%d; want mod=5 add-on=2", modPage, addonPage)
		}
		return &models.ForgeSearchResponse{
			Mods: models.ForgeSearchPage{
				Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 5, "Page five mod")},
				Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(5), LastPage: uint32Pointer(6)},
			},
			Addons: models.ForgeSearchPage{
				Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindAddon, 2, "Page two add-on")},
				Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: uint32Pointer(2)},
			},
		}, nil
	}
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	state.search(nil)
	waitForRegistryAsync(t, state)
	tester.Frame()
	if len(requestedPages) != 2 || requestedPages[1] != [2]uint32{5, 2} || state.resultsAddonPage != 2 ||
		!tester.HasText("Page 5 of 6") || !tester.HasText("Page five mod") || tester.HasText("Expanded add-on page one") || tester.HasText("Page two add-on") {
		t.Fatalf("partial category growth was not clamped and hidden on shared page 5: calls=%v page=%d UI=%q", requestedPages, state.resultsAddonPage, tester.Texts())
	}
}
