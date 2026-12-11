//go:build e2e && !server

package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/screens"
)

func assertRegistryPaginationWarmCacheShrink(t *testing.T, tester *ui.Tester, state *screens.RegistryState, recorder *registryPaginationSearchRecorder, fixture *registryPaginationForgeFixture) {
	t.Helper()
	initialRequests := fixture.snapshot()
	// Priming is part of the production search above. Require a known warm
	// page-one request for each category before changing the fixture.
	for _, kind := range []string{"mod", "addon"} {
		request := registryPaginationWarmShrinkRequest(kind, 1, http.StatusOK)
		if !slices.Contains(initialRequests, request) {
			t.Fatalf("missing warm %s page one before shrink: %v", kind, initialRequests)
		}
	}
	if !tester.HasText("Page 1 of 3") {
		t.Fatalf("expected old three-page bounds: %q", tester.Texts())
	}
	fresh := registryPaginationItems(1)
	fixture.replaceItems(fresh)
	fixture.failNext("mod", 1, http.StatusServiceUnavailable)

	if err := tester.Click("Next page"); err != nil {
		t.Fatal(err)
	}
	waitForRegistryPaginationAsync(t, state)
	tester.Frame()
	if state.Page != 2 || !strings.Contains(state.Error, "HTTP 503") || !tester.HasText("Retry Search") {
		t.Fatalf("failed fresh fetch fell back to cache or hid the error: page=%d error=%q UI=%q", state.Page, state.Error, tester.Texts())
	}
	if err := tester.Click("Retry Search"); err != nil {
		t.Fatal(err)
	}
	waitForRegistryPaginationAsync(t, state)
	tester.Frame()
	assertRegistryPaginationPage(t, tester, state, 1, true, fresh)

	// A normal follow-up search must reuse freshly cached bounds, not the
	// previously warmed three-page metadata.
	workspace, _ := recorder.RegistrySearchSnapshot()
	if workspace == nil || workspace.ActiveLibraryID == nil {
		t.Fatal("search scope was lost during recovery")
	}
	response, bound, err := recorder.ForgeSearchForScope(registryPaginationQuery, 1, 1, registryPaginationPerPage,
		*workspace.ActiveLibraryID, registryPaginationSPT, workspace.Settings.ForgeEndpoint, state.Results.ScopeToken)
	if err != nil || !bound || response == nil || lastPage(response.Mods.Pagination.LastPage) != 1 {
		t.Fatalf("ordinary lookup did not reuse fresh page-one metadata: bound=%t response=%+v err=%v", bound, response, err)
	}
	got := fixture.snapshot()[len(initialRequests):]
	want := []registryPaginationRequest{
		registryPaginationWarmShrinkRequest("mod", 2, http.StatusNotFound),
		registryPaginationWarmShrinkRequest("mod", 1, http.StatusServiceUnavailable),
		registryPaginationWarmShrinkRequest("mod", 2, http.StatusNotFound),
		registryPaginationWarmShrinkRequest("mod", 1, http.StatusOK),
		registryPaginationWarmShrinkRequest("addon", 1, http.StatusOK),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("fresh transport requests = %v; want %v", got, want)
	}
}

func registryPaginationWarmShrinkRequest(kind string, page, status int) registryPaginationRequest {
	return registryPaginationRequest{Method: http.MethodGet, Kind: kind, Query: registryPaginationQuery,
		Page: page, PerPage: registryPaginationPerPage, Status: status}
}
