package screens

import (
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
)

func TestRegistryPageShrink404ProbesAndClampsToFreshLastPage(t *testing.T) {
	backend := &registryBackend{}
	state := registryState(backend)
	state.Query, state.debounceQuery, state.Page = "shrunk result set", "shrunk result set", 3
	state.Results = &models.ForgeSearchResponse{
		Mods:   models.ForgeSearchPage{Items: []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 3, "Old page three")}, Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(3), LastPage: uint32Pointer(3)}},
		Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(3), LastPage: uint32Pointer(3)}},
	}
	state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, backend.workspace)
	bindRegistryTestResultsScope(state)
	state.resultsPage, state.resultsModPage, state.resultsAddonPage = 3, 3, 3
	state.resultsPageKnown = true
	var requestedPages [][2]uint32
	backend.search = func(_ string, modPage, addonPage, _ uint32) (*models.ForgeSearchResponse, error) {
		requestedPages = append(requestedPages, [2]uint32{modPage, addonPage})
		switch len(requestedPages) {
		case 1:
			return nil, models.Fail(models.IOError, "Forge returned HTTP 404")
		case 2:
			if modPage != 1 || addonPage != 1 {
				t.Errorf("shrink metadata probe pages mod=%d add-on=%d; want 1,1", modPage, addonPage)
			}
			return &models.ForgeSearchResponse{
				Mods:   models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(2)}},
				Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(1)}},
			}, nil
		default:
			if modPage != 2 || addonPage != 1 {
				t.Errorf("recovered shrink request pages mod=%d add-on=%d; want 2,1", modPage, addonPage)
			}
			return &models.ForgeSearchResponse{
				Mods: models.ForgeSearchPage{
					Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 2, "Current page two")},
					Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: uint32Pointer(2)},
				},
				Addons: models.ForgeSearchPage{
					Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindAddon, 1, "Current page one add-on")},
					Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(1)},
				},
			}, nil
		}
	}
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	state.search(nil)
	waitForRegistryAsync(t, state)
	tester.Frame()
	if state.Page != 2 || state.Error != "" || len(requestedPages) != 3 || requestedPages[0] != [2]uint32{3, 3} ||
		requestedPages[1] != [2]uint32{1, 1} || requestedPages[2] != [2]uint32{2, 1} ||
		!tester.HasText("Page 2 of 2") || !tester.HasText("Current page two") || tester.HasText("Old page three") {
		t.Fatalf("shrunken Registry page did not recover to the fresh shared bound: page=%d error=%q calls=%v UI=%q", state.Page, state.Error, requestedPages, tester.Texts())
	}
}

func TestRegistry404WithoutConfirmingShrinkRemainsRetryable(t *testing.T) {
	backend := &registryBackend{}
	state := registryState(backend)
	state.Query, state.debounceQuery, state.Page = "arbitrary not found", "arbitrary not found", 3
	state.Results = &models.ForgeSearchResponse{
		Mods:   models.ForgeSearchPage{Items: []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 3, "Retained page three")}, Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(3), LastPage: uint32Pointer(3)}},
		Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(3), LastPage: uint32Pointer(3)}},
	}
	state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, backend.workspace)
	bindRegistryTestResultsScope(state)
	state.resultsPage, state.resultsModPage, state.resultsAddonPage = 3, 3, 3
	state.resultsPageKnown = true
	var requestedPages [][2]uint32
	backend.search = func(_ string, modPage, addonPage, _ uint32) (*models.ForgeSearchResponse, error) {
		requestedPages = append(requestedPages, [2]uint32{modPage, addonPage})
		if len(requestedPages) == 1 {
			return nil, models.Fail(models.IOError, "Forge returned HTTP 404")
		}
		if len(requestedPages) == 2 {
			return &models.ForgeSearchResponse{
				Mods:   models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(3)}},
				Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(3)}},
			}, nil
		}
		return &models.ForgeSearchResponse{
			Mods:   models.ForgeSearchPage{Items: []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 3, "Retried page three")}, Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(3), LastPage: uint32Pointer(3)}},
			Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(3), LastPage: uint32Pointer(3)}},
		}, nil
	}
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	state.search(nil)
	waitForRegistryAsync(t, state)
	tester.Frame()
	if state.Page != 3 || state.Error == "" || state.retryOperation != registryRetrySearch || !tester.HasText("Retry") || len(requestedPages) != 2 {
		t.Fatalf("unconfirmed HTTP 404 was mistaken for a page shrink: page=%d error=%q calls=%v UI=%q", state.Page, state.Error, requestedPages, tester.Texts())
	}
	if err := tester.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	waitForRegistryAsync(t, state)
	tester.Frame()
	if len(requestedPages) != 3 || requestedPages[2] != [2]uint32{3, 3} || state.Error != "" || !tester.HasText("Retried page three") {
		t.Fatalf("real page error retry did not repeat the requested page: calls=%v error=%q UI=%q", requestedPages, state.Error, tester.Texts())
	}
}

func TestRegistryPageShrinkProbePreservesItsForgeError(t *testing.T) {
	for _, tc := range []struct {
		name string
		code string
	}{
		{name: "rate limited", code: "Forge returned HTTP 429"},
		{name: "service unavailable", code: "Forge returned HTTP 503"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &registryBackend{}
			state := registryState(backend)
			state.Query, state.debounceQuery, state.Page = "probe failure", "probe failure", 3
			state.Results = &models.ForgeSearchResponse{
				ScopeToken: "previous-bounds-token",
				Mods: models.ForgeSearchPage{
					Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 3, "Previously visible page three")},
					Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(3), LastPage: uint32Pointer(3)},
				},
				Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(3), LastPage: uint32Pointer(3)}},
			}
			state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, backend.workspace)
			bindRegistryTestResultsScope(state)
			state.Results.ScopeToken = "previous-bounds-token"
			state.resultsScopeToken = "previous-bounds-token"
			var calls [][2]uint32
			backend.search = func(_ string, modPage, addonPage, _ uint32) (*models.ForgeSearchResponse, error) {
				calls = append(calls, [2]uint32{modPage, addonPage})
				if len(calls) == 1 {
					return nil, models.Fail(models.IOError, "Forge returned HTTP 404")
				}
				return nil, models.Fail(models.IOError, tc.code)
			}
			tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)

			state.search(nil)
			waitForRegistryAsync(t, state)
			tester.Frame()
			if len(calls) != 2 || calls[0] != [2]uint32{3, 3} || calls[1] != [2]uint32{1, 1} {
				t.Fatalf("page and probe requests = %v; want 3/3 followed by 1/1", calls)
			}
			if state.Error != models.Fail(models.IOError, tc.code).Error() || strings.Contains(state.Error, "404") || state.retryOperation != registryRetrySearch {
				t.Fatalf("probe failure was hidden by the original 404: error=%q retry=%d", state.Error, state.retryOperation)
			}
			if tc.code == "Forge returned HTTP 429" && state.RateLimitedUntil.IsZero() {
				t.Fatal("rate-limited scope probe did not preserve the rate-limit state")
			}
		})
	}
}

type registrySessionSnapshotBackend struct {
	*registryBackend
	mu              sync.Mutex
	scopeGeneration uint64
}

func (b *registrySessionSnapshotBackend) RegistrySearchSnapshot() (*models.LibraryWorkspace, uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.workspace, b.scopeGeneration
}

func (b *registrySessionSnapshotBackend) setScopeGeneration(generation uint64) {
	b.mu.Lock()
	b.scopeGeneration = generation
	b.mu.Unlock()
}
