package screens

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
)

func TestRegistryDiscardsSearchAndInspectorAfterObservedScopeGenerationChanges(t *testing.T) {
	base := &registryBackend{}
	backend := &registrySessionSnapshotBackend{registryBackend: base, scopeGeneration: 1}
	state := registryState(base)
	state.Backend = backend
	state.Query, state.debounceQuery, state.Page = "observed scope generation", "observed scope generation", 2
	state.Results = &models.ForgeSearchResponse{
		Mods: models.ForgeSearchPage{
			Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 2, "Old scope page two")},
			Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: uint32Pointer(3)},
		},
		Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: uint32Pointer(3)}},
	}
	state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, base.workspace)
	state.resultsScopeGeneration, state.resultsScopeGenerationKnown = 1, true
	bindRegistryTestResultsScope(state)
	state.resultsPage, state.resultsModPage, state.resultsAddonPage = 2, 2, 2
	state.resultsPageKnown = true
	selected := searchItem(models.ForgeKindMod, 2, "Old scope page two")
	state.SelectedItem = &selected
	state.Detail = &models.ForgeDetail{Kind: models.ForgeKindMod, ID: 2, Name: "Old scope inspector"}
	state.Versions = &models.ForgeVersionsPage{Kind: models.ForgeKindMod, ItemID: 2}

	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	var calls atomic.Int32
	base.search = func(_ string, modPage, addonPage, _ uint32) (*models.ForgeSearchResponse, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
			return &models.ForgeSearchResponse{Mods: models.ForgeSearchPage{
				Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 3, "Stale generation result")},
				Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(modPage), LastPage: uint32Pointer(3)},
			}}, nil
		}
		return &models.ForgeSearchResponse{
			Mods: models.ForgeSearchPage{
				Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 1, "Current A generation result")},
				Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(modPage), LastPage: uint32Pointer(1)},
			},
			Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(addonPage), LastPage: uint32Pointer(1)}},
		}, nil
	}
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	state.search(nil)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first Registry search did not start")
	}
	backend.setScopeGeneration(3) // the observed session scope changed away and back to A
	tester.Frame()
	if state.Page != 1 || state.Detail != nil || state.SelectedItem != nil ||
		state.Results != nil && (state.resultsPage != 1 || len(state.Results.Mods.Items) == 0 || state.Results.Mods.Items[0].Name != "Current A generation result") {
		t.Fatalf("scope generation change did not reset and refresh page data and inspector: page=%d results=%+v detail=%+v selected=%+v", state.Page, state.Results, state.Detail, state.SelectedItem)
	}
	releaseOnce.Do(func() { close(release) })
	waitForRegistryAsync(t, state)
	tester.Frame()
	if calls.Load() != 2 || state.Page != 1 || state.Results == nil || state.Results.Mods.Items[0].Name != "Current A generation result" ||
		state.resultsScopeGeneration != 3 || !state.resultsScopeGenerationKnown || state.Detail != nil || tester.HasText("Stale generation result") {
		t.Fatalf("old scope-generation search replaced the refreshed A results: calls=%d page=%d results=%+v generation=%d UI=%q", calls.Load(), state.Page, state.Results, state.resultsScopeGeneration, tester.Texts())
	}
}

type registryScopeRecordingBackend struct {
	*registryBackend
	calls chan registryScopeCall
}

type registryScopeCall struct {
	query, libraryID, sptVersion, endpoint string
	token                                  string
	modPage, addonPage, perPage            uint32
}

func (b *registryScopeRecordingBackend) ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	b.calls <- registryScopeCall{query, libraryID, sptVersion, endpoint, token, modPage, addonPage, perPage}
	response := emptyResponse(sptVersion)
	response.ScopeToken = "registry-test-scope-token"
	return response, true, nil
}

type registryStaleTokenBackend struct {
	*registryBackend
	calls []registryScopeCall
}

func (b *registryStaleTokenBackend) ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	b.calls = append(b.calls, registryScopeCall{query, libraryID, sptVersion, endpoint, token, modPage, addonPage, perPage})
	if len(b.calls) == 1 {
		return &models.ForgeSearchResponse{
			ScopeToken: "fresh-token", ScopeTokenStale: true,
			Mods:   models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(1)}},
			Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(2)}},
		}, true, nil
	}
	return &models.ForgeSearchResponse{
		ScopeToken: "current-token",
		Mods:       models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(1)}},
		Addons: models.ForgeSearchPage{
			Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindAddon, 22, "Fresh add-on page two")},
			Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: uint32Pointer(2)},
		},
	}, true, nil
}

func TestRegistryStaleTokenRefreshesBoundsAndCorrectsPage(t *testing.T) {
	base := &registryBackend{}
	state := registryState(base)
	state.Query, state.debounceQuery, state.Page = "stale token shrink", "stale token shrink", 3
	state.Results = &models.ForgeSearchResponse{
		ScopeToken: "old-token",
		Mods:       models.ForgeSearchPage{Pagination: models.ForgePageInfo{LastPage: uint32Pointer(3)}},
		Addons:     models.ForgeSearchPage{Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)}},
	}
	state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, base.workspace)
	state.resultsPage, state.resultsModPage, state.resultsAddonPage = 3, 3, 1
	state.resultsPageKnown = true
	bindRegistryTestResultsScope(state)
	state.Results.ScopeToken = "old-token"
	state.resultsScopeToken = "old-token"

	backend := &registryStaleTokenBackend{registryBackend: base}
	state.Backend = backend
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	state.search(nil)
	waitForRegistryAsync(t, state)
	tester.Frame()
	if len(backend.calls) != 2 || backend.calls[0].token != "old-token" || backend.calls[0].modPage != 3 || backend.calls[0].addonPage != 1 ||
		backend.calls[1].token != "fresh-token" || backend.calls[1].modPage != 1 || backend.calls[1].addonPage != 2 {
		t.Fatalf("stale token did not refresh and re-plan category pages: calls=%+v", backend.calls)
	}
	if state.Page != 2 || state.Results == nil || state.resultsModPage != 1 || state.resultsAddonPage != 2 ||
		state.resultsScopeToken != "current-token" || !tester.HasText("Page 2 of 2") || !tester.HasText("Fresh add-on page two") || tester.HasText("Page 3 of 3") {
		t.Fatalf("stale token did not correct the page from fresh bounds: page=%d resultPages=%d/%d token=%q UI=%q", state.Page, state.resultsModPage, state.resultsAddonPage, state.resultsScopeToken, tester.Texts())
	}
}

func TestRegistryUsesScopedSearchCapabilityWhenAvailable(t *testing.T) {
	base := &registryBackend{}
	state := registryState(base)
	state.Query = "planned scope query"
	version := "4.0.11"
	endpoint := "http://127.0.0.1:12345/api/v0"
	base.workspace.Libraries[0].Summary.SPTVersion = &version
	base.workspace.Settings.ForgeEndpoint = endpoint
	scoped := &registryScopeRecordingBackend{registryBackend: base, calls: make(chan registryScopeCall, 1)}
	state.Backend = scoped

	state.search(nil)
	waitForRegistryAsync(t, state)
	call := <-scoped.calls
	want := registryScopeCall{
		query: "planned scope query", libraryID: "lib", sptVersion: version, endpoint: endpoint,
		modPage: 1, addonPage: 1, perPage: 20,
	}
	if call != want {
		t.Fatalf("scoped Forge request = %+v; want %+v", call, want)
	}
}

type registryScopeFallbackBackend struct {
	*registryBackend
	scopeCalls atomic.Int32
}

func (b *registryScopeFallbackBackend) ForgeSearchForScope(string, uint32, uint32, uint32, string, string, string, string, ...string) (*models.ForgeSearchResponse, bool, error) {
	b.scopeCalls.Add(1)
	return nil, false, nil
}

func TestRegistryFailsClosedWhenScopeBindingIsUnsupported(t *testing.T) {
	base := &registryBackend{}
	state := registryState(base)
	backend := &registryScopeFallbackBackend{registryBackend: base}
	state.Backend = backend
	state.search(nil)
	waitForRegistryAsync(t, state)
	if backend.scopeCalls.Load() != 1 || base.searchCalls.Load() != 0 || state.Error == "" {
		t.Fatalf("unsupported scope capability did not fail closed: scope checks=%d legacy searches=%d error=%q", backend.scopeCalls.Load(), base.searchCalls.Load(), state.Error)
	}
}

func TestRegistryFailedPageSwitchHidesPreviousResultsAndRetainsRetry(t *testing.T) {
	backend := &registryBackend{}
	state := registryState(backend)
	state.Query = "page switch query"
	state.debounceQuery = state.Query
	oldItem := searchItem(models.ForgeKindMod, 1, "Previous page item")
	state.Results = &models.ForgeSearchResponse{
		Mods:   models.ForgeSearchPage{Items: []models.ForgeSearchItem{oldItem}, Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(2)}},
		Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(2)}},
	}
	state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, backend.workspace)
	bindRegistryTestResultsScope(state)
	state.resultsPage, state.resultsModPage, state.resultsAddonPage = 1, 1, 1
	state.resultsPageKnown = true
	var calls atomic.Int32
	backend.search = func(_ string, _, _, _ uint32) (*models.ForgeSearchResponse, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("fixture page unavailable")
		}
		response := responseWithMod("Current page item")
		response.Mods.Pagination = models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: uint32Pointer(2)}
		response.Addons.Pagination = models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: uint32Pointer(2)}
		return response, nil
	}
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
	if err := tester.Click("Next page"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := state.WaitForAsyncWorkForTesting(ctx); err != nil {
		t.Fatalf("wait for failed page switch: %v", err)
	}
	tester.Frame()
	if state.Page != 2 || state.Error == "" || !tester.HasText("Retry Search") {
		t.Fatalf("failed page switch lost its error or retry: page=%d error=%q UI=%q", state.Page, state.Error, tester.Texts())
	}
	if tester.HasText(oldItem.Name) {
		t.Fatalf("previous-page results remained visible after the new page failed: %q", tester.Texts())
	}
	if err := tester.Click("Retry Search"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := state.WaitForAsyncWorkForTesting(ctx); err != nil {
		t.Fatalf("wait for page-switch retry: %v", err)
	}
	tester.Frame()
	if !tester.HasText("Current page item") || tester.HasText(oldItem.Name) || state.Error != "" {
		t.Fatalf("retry did not replace the hidden old page with the current results: error=%q UI=%q", state.Error, tester.Texts())
	}
}

func TestRegistryHeldSearchCannotCrossScopeChanges(t *testing.T) {
	type heldSearchCall struct {
		query                    string
		modPage, addonPage, page uint32
	}
	for _, scopeChange := range []string{"query", "library", "endpoint", "SPT version"} {
		t.Run(scopeChange, func(t *testing.T) {
			backend := &registryBackend{}
			state := registryState(backend)
			state.Query, state.debounceQuery, state.Page = "scope A", "scope A", 2
			state.Results = &models.ForgeSearchResponse{
				Mods:   models.ForgeSearchPage{Items: []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 1, "Old scoped result")}, Pagination: models.ForgePageInfo{LastPage: uint32Pointer(3)}},
				Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{LastPage: uint32Pointer(3)}},
			}
			state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, backend.workspace)
			bindRegistryTestResultsScope(state)
			state.resultsPage, state.resultsModPage, state.resultsAddonPage = 1, 1, 1
			state.resultsPageKnown = true

			startedOld, startedNew := make(chan heldSearchCall, 1), make(chan heldSearchCall, 1)
			releaseOld := make(chan struct{})
			var releaseOnce sync.Once
			release := func() { releaseOnce.Do(func() { close(releaseOld) }) }
			defer release()
			var callCount atomic.Int32
			backend.search = func(query string, modPage, addonPage, perPage uint32) (*models.ForgeSearchResponse, error) {
				call := heldSearchCall{query: query, modPage: modPage, addonPage: addonPage, page: perPage}
				if callCount.Add(1) == 1 {
					startedOld <- call
					<-releaseOld
					return responseWithMod("Old scope response"), nil
				}
				startedNew <- call
				return responseWithMod("New scope response"), nil
			}
			tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1000, 800)
			tester.Frame()
			state.search(nil)
			select {
			case <-startedOld:
			case <-time.After(time.Second):
				t.Fatal("old-scope search did not start")
			}

			switch scopeChange {
			case "query":
				state.SetQuery("scope B")
				state.mu.Lock()
				state.debounceDeadline = time.Now().Add(-time.Millisecond)
				state.mu.Unlock()
			case "library":
				backend.workspace.ActiveLibraryID = stringPointer("other-library")
			case "endpoint":
				backend.workspace.Settings.ForgeEndpoint = "http://127.0.0.1:12345"
			case "SPT version":
				version := "4.0.11"
				backend.workspace.Libraries[0].Summary.SPTVersion = &version
			}
			tester.Frame()
			var newCall heldSearchCall
			select {
			case newCall = <-startedNew:
			case <-time.After(time.Second):
				t.Fatal("new-scope search did not start")
			}
			if newCall.modPage != 1 || newCall.addonPage != 1 {
				t.Fatalf("scope change did not restart at page 1: %+v", newCall)
			}
			if scopeChange == "query" && newCall.query != "scope B" {
				t.Fatalf("new query search used %q; want scope B", newCall.query)
			}
			waitForCurrentRegistryResult(t, tester, state, "New scope response")

			release()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := state.WaitForAsyncWorkForTesting(ctx); err != nil {
				t.Fatalf("wait for held old-scope response: %v", err)
			}
			tester.Frame()
			if !tester.HasText("New scope response") || tester.HasText("Old scope response") {
				t.Fatalf("late old-scope response crossed into the new scope: %q", tester.Texts())
			}
		})
	}
}

func waitForCurrentRegistryResult(t *testing.T, tester *ui.Tester, state *RegistryState, name string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		state.mu.Lock()
		current := state.Results != nil && len(state.Results.Mods.Items) > 0 && state.Results.Mods.Items[0].Name == name
		state.mu.Unlock()
		if current && tester.HasText(name) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for current Registry result %q: %q", name, tester.Texts())
}
