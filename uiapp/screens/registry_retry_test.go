package screens

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryRetryUsesMostRecentFailedOperation(t *testing.T) {
	base := &registryBackend{}
	var searchCalls, detailCalls atomic.Int32
	pageFailure := models.Fail(models.IOError, "Forge returned HTTP 503")
	base.search = func(string, uint32, uint32, uint32) (*models.ForgeSearchResponse, error) {
		if searchCalls.Add(1) == 1 {
			return nil, pageFailure
		}
		response := responseWithMod("Retried page result")
		response.Mods.Pagination = models.ForgePageInfo{CurrentPage: uint32Pointer(2), LastPage: uint32Pointer(2)}
		response.Addons.Pagination = models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(1)}
		return response, nil
	}
	backend := &registryInspectorBackend{
		registryBackend: base,
		detail: func(string, uint32) (*models.ForgeDetail, error) {
			detailCalls.Add(1)
			return nil, errors.New("detail fixture failure")
		},
	}
	state := registryState(base)
	state.Backend = backend
	state.Query, state.debounceQuery = "retry operation query", "retry operation query"
	item := searchItem(models.ForgeKindMod, 7, "Retry target")
	state.Results = &models.ForgeSearchResponse{
		Mods: models.ForgeSearchPage{
			Items:      []models.ForgeSearchItem{item},
			Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(3)},
		},
		Addons: models.ForgeSearchPage{Pagination: models.ForgePageInfo{CurrentPage: uint32Pointer(1), LastPage: uint32Pointer(3)}},
	}
	state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, base.workspace)
	bindRegistryTestResultsScope(state)
	state.resultsPage, state.resultsModPage, state.resultsAddonPage = 1, 1, 1
	state.resultsPageKnown = true
	tester := ui.NewTester(func() { registryPageForTest(state) }, 1000, 800)

	if err := tester.Click("Retry target"); err != nil {
		t.Fatal(err)
	}
	waitForRegistryAsync(t, state)
	tester.Frame()
	if state.Error != "detail fixture failure" || !tester.HasText("Retry") {
		t.Fatalf("detail failure did not expose its retry: error=%q UI=%q", state.Error, tester.Texts())
	}
	if err := tester.Click("Next page"); err != nil {
		t.Fatal(err)
	}
	waitForRegistryAsync(t, state)
	tester.Frame()
	if state.Error != pageFailure.Error() || !tester.HasText("Forge returned HTTP 503. Retry the search in a moment.") ||
		tester.HasText(pageFailure.Error()) {
		t.Fatalf("page failure did not replace the detail error with search guidance: error=%q UI=%q", state.Error, tester.Texts())
	}
	assertRegistrySearchRecovery(t, tester, "Retry target")
	waitForRegistryAsync(t, state)
	tester.Frame()
	if searchCalls.Load() != 2 || detailCalls.Load() != 1 {
		t.Fatalf("retry repeated the wrong operation: searches=%d detail calls=%d", searchCalls.Load(), detailCalls.Load())
	}
	if state.Page != 2 || state.Results == nil || state.Results.Mods.Items[0].Name != "Retried page result" || state.Error != "" {
		t.Fatalf("search retry did not load the requested page: page=%d results=%+v error=%q", state.Page, state.Results, state.Error)
	}
}

func TestRegistryFailedQueryWithPreviousResultsRetriesRequestedQuery(t *testing.T) {
	const oldItem = "Previous Forge result"
	const query = "new Forge query"
	var requests []string
	backend := &registryBackend{search: func(query string, page, _ uint32, _ uint32) (*models.ForgeSearchResponse, error) {
		requests = append(requests, query)
		if page != 1 {
			t.Errorf("query %q began on page %d; want 1", query, page)
		}
		switch len(requests) {
		case 1:
			return responseWithMod(oldItem), nil
		case 2:
			return nil, models.Fail(models.IOError, "Forge returned HTTP 503")
		default:
			return responseWithMod("Recovered Forge result"), nil
		}
	}}
	state := registryState(backend)
	tester := ui.NewTester(func() { registryShellForTest(state) }, 1200, 800)
	waitForText(t, tester, oldItem)
	if err := tester.Click(locales.RegistrySearchLabel()); err != nil {
		t.Fatal(err)
	}
	tester.Type(query)
	state.mu.Lock()
	state.debounceDeadline = time.Now().Add(-time.Millisecond)
	state.mu.Unlock()
	state.Refresh()
	tester.Frame()
	waitForRegistryAsync(t, state)
	tester.Frame()
	assertRegistrySearchRecovery(t, tester, oldItem)
	waitForText(t, tester, "Recovered Forge result")
	if len(requests) != 3 || requests[0] != "" || requests[1] != query || requests[2] != query {
		t.Fatalf("Retry Search did not repeat the failed query: %q", requests)
	}
	if tester.HasText(locales.RegistryStatusSearchFailedTitle()) {
		t.Fatal("search error remained after recovery")
	}
}

func assertRegistrySearchRecovery(t *testing.T, tester *ui.Tester, oldItem string) {
	t.Helper()
	if tester.HasText(oldItem) || !tester.HasText(locales.RegistryStatusSearchFailedTitle()) {
		t.Fatalf("failure did not replace previous results with the search error: UI=%q", tester.Texts())
	}
	for _, label := range []string{locales.RegistryToolbarPrevPage(), locales.RegistryToolbarNextPage()} {
		button, ok := tester.AccessByRole(ui.RoleButton, label)
		if !ok || !button.Disabled || button.Focusable {
			t.Fatalf("%q is active without current results: %+v", label, button)
		}
	}
	if err := tester.Click(locales.RegistryStatusRetrySearch()); err != nil {
		t.Fatal(err)
	}
}

func waitForRegistryAsync(t *testing.T, state *RegistryState) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := state.WaitForAsyncWorkForTesting(ctx); err != nil {
		t.Fatalf("wait for Registry operation: %v", err)
	}
}

func TestRegistryRateLimitExpiresWithoutFurtherInput(t *testing.T) {
	state := registryState(&registryBackend{})
	state.Error = "Forge returned HTTP 429"
	state.retryOperation = registryRetrySearch
	state.RateLimitedUntil = time.Now().Add(time.Minute)
	tester := ui.NewTester(func() { registryPageForTest(state) }, 1000, 700)
	button, ok := tester.AccessByRole(ui.RoleButton, locales.RegistryStatusRetrySearch())
	filter, found := tester.AccessByRole(ui.RolePopUpButton, locales.RegistryToolbarSptFilterLabel())
	if !ok || !found || !button.Disabled || !filter.Disabled {
		t.Fatalf("rate limit did not disable the controls: retry=%+v filter=%+v", button, filter)
	}
	tester.Advance(time.Minute)
	tester.Frame()
	button, ok = tester.AccessByRole(ui.RoleButton, locales.RegistryStatusRetrySearch())
	filter, found = tester.AccessByRole(ui.RolePopUpButton, locales.RegistryToolbarSptFilterLabel())
	if !ok || !found || button.Disabled || filter.Disabled {
		t.Fatalf("expired rate limit did not enable the controls: retry=%+v filter=%+v", button, filter)
	}
}
