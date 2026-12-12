//go:build e2e && !server

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"sync"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

const (
	forgeEndpointAEnv    = "MODKEEPER_TEST_FORGE_ENDPOINT_A"
	forgeEndpointBEnv    = "MODKEEPER_TEST_FORGE_ENDPOINT_B"
	endpointHandoffQuery = "saved endpoint handoff"
)

func assertNewForgeSearchCall(t *testing.T, before int, calls []forgeSearchCall, query string, exact bool) {
	t.Helper()
	if before > len(calls) {
		t.Fatalf("Forge search call count shrank from %d to %d", before, len(calls))
	}
	matches := 0
	for _, call := range calls[before:] {
		if call.query != query {
			continue
		}
		matches++
		if call.modPage != 1 || call.addonPage != 1 || call.size != 20 {
			t.Errorf("Registry search request = %+v, want query %q with category page 1 and size 20", call, query)
		}
		if call.err != nil || call.response == nil {
			t.Errorf("Registry search for %q did not succeed: response=%+v error=%v", query, call.response, call.err)
		}
	}
	if matches == 0 || (exact && matches != 1) {
		t.Fatalf("new Registry calls for query %q = %d; calls before=%+v all=%+v", query, matches, calls[:before], calls)
	}
}

type recordedForgeRequest struct {
	method string
	path   string
	query  url.Values
}

type localForgeFixture struct {
	server   *httptest.Server
	label    string
	modID    uint32
	addonID  uint32
	mu       sync.Mutex
	requests []recordedForgeRequest
}

func newLocalForgeFixture(t *testing.T, label string, modID, addonID uint32) *localForgeFixture {
	t.Helper()
	fixture := &localForgeFixture{label: label, modID: modID, addonID: addonID}
	fixture.server = httptest.NewServer(http.HandlerFunc(fixture.serveHTTP))
	t.Cleanup(fixture.server.Close)
	return fixture
}

func (f *localForgeFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	f.mu.Lock()
	f.requests = append(f.requests, recordedForgeRequest{method: r.Method, path: r.URL.Path, query: query})
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	if query.Get("query") != endpointHandoffQuery {
		fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		return
	}

	modName, addonName := f.label+" Mod", f.label+" Add-on"
	switch r.URL.Path {
	case "/mods":
		fmt.Fprintf(w, `{"data":[{"id":%d,"guid":%q,"name":%q,"slug":%q}],"meta":{"current_page":1,"last_page":1}}`,
			f.modID, f.label+"-mod-guid", modName, f.label+"-mod")
	case "/addons":
		fmt.Fprintf(w, `{"data":[{"id":%d,"name":%q,"slug":%q,"mod_id":%d,"mod":{"id":%d,"guid":%q,"name":%q}}],"meta":{"current_page":1,"last_page":1}}`,
			f.addonID, addonName, f.label+"-addon", f.modID, f.modID, f.label+"-mod-guid", modName)
	default:
		http.NotFound(w, r)
	}
}

func (f *localForgeFixture) endpoint() string { return f.server.URL }

func (f *localForgeFixture) requestsForQuery(query string) []recordedForgeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []recordedForgeRequest
	for _, request := range f.requests {
		if request.query.Get("query") == query {
			result = append(result, request)
		}
	}
	return result
}

type forgeSearchCall struct {
	query                    string
	modPage, addonPage, size uint32
	response                 *models.ForgeSearchResponse
	err                      error
}

type recordingForgeBackend struct {
	uiapp.Backend
	mu    sync.Mutex
	calls []forgeSearchCall
}

func (b *recordingForgeBackend) ForgeSearch(query string, modPage, addonPage, perPage uint32) (*models.ForgeSearchResponse, error) {
	response, err := b.Backend.ForgeSearch(query, modPage, addonPage, perPage)
	b.recordSearch(query, modPage, addonPage, perPage, response, err)
	return response, err
}

func (b *recordingForgeBackend) ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	scoped, ok := b.Backend.(interface {
		ForgeSearchForScope(string, uint32, uint32, uint32, string, string, string, string, ...string) (*models.ForgeSearchResponse, bool, error)
	})
	if !ok {
		return nil, false, nil
	}
	response, bound, err := scoped.ForgeSearchForScope(query, modPage, addonPage, perPage, libraryID, sptVersion, endpoint, token, browseSPT...)
	if bound {
		b.recordSearch(query, modPage, addonPage, perPage, response, err)
	}
	return response, bound, err
}

func (b *recordingForgeBackend) recordSearch(query string, modPage, addonPage, perPage uint32, response *models.ForgeSearchResponse, err error) {
	var snapshot *models.ForgeSearchResponse
	if response != nil {
		copy := *response
		copy.Mods.Items = append([]models.ForgeSearchItem(nil), response.Mods.Items...)
		copy.Addons.Items = append([]models.ForgeSearchItem(nil), response.Addons.Items...)
		snapshot = &copy
	}
	b.mu.Lock()
	b.calls = append(b.calls, forgeSearchCall{
		query: query, modPage: modPage, addonPage: addonPage, size: perPage,
		response: snapshot, err: err,
	})
	b.mu.Unlock()
}

func (b *recordingForgeBackend) searchCalls() []forgeSearchCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]forgeSearchCall(nil), b.calls...)
}

func assertRootRegistryResults(t *testing.T, response *models.ForgeSearchResponse, label string, modID, addonID uint32) {
	t.Helper()
	if response == nil || len(response.Mods.Items) != 1 || len(response.Addons.Items) != 1 {
		t.Fatalf("%s Registry category results = %+v", label, response)
	}
	mod, addon := response.Mods.Items[0], response.Addons.Items[0]
	if mod.ID != modID || mod.Kind != models.ForgeKindMod || mod.Name != label+" Mod" {
		t.Errorf("%s mod result = %+v", label, mod)
	}
	if addon.ID != addonID || addon.Kind != models.ForgeKindAddon || addon.Name != label+" Add-on" {
		t.Errorf("%s add-on result = %+v", label, addon)
	}
}

func assertRootRegistrySearchResults(t *testing.T, calls []forgeSearchCall, start int, query, label string, modID, addonID uint32) {
	t.Helper()
	if start > len(calls) {
		t.Fatalf("Forge search call count shrank from %d to %d", start, len(calls))
	}
	matched := 0
	for _, call := range calls[start:] {
		if call.query != query {
			continue
		}
		matched++
		if call.err != nil || call.response == nil {
			t.Fatalf("%s Registry search for %q failed: response=%+v error=%v", label, query, call.response, call.err)
		}
		assertRootRegistryResults(t, call.response, label, modID, addonID)
	}
	if matched == 0 {
		t.Fatalf("no completed Registry search for %q was recorded after call %d: %+v", query, start, calls)
	}
}

func assertRecordedForgeSearch(t *testing.T, label string, requests []recordedForgeRequest, exactlyOneSearch bool) {
	t.Helper()
	if len(requests) < 2 || len(requests)%2 != 0 {
		t.Fatalf("%s recorded %d category requests for %q: %+v", label, len(requests), endpointHandoffQuery, requests)
	}
	wantMods := url.Values{
		"filter[spt_version]": {"4.0.11"},
		"include":             {"versions"},
		"page":                {"1"},
		"per_page":            {"20"},
		"query":               {endpointHandoffQuery},
	}
	wantAddons := url.Values{
		"include":  {"mod"},
		"page":     {"1"},
		"per_page": {"20"},
		"query":    {endpointHandoffQuery},
	}
	counts := map[string]int{}
	for _, request := range requests {
		var want url.Values
		switch request.path {
		case "/mods":
			want = wantMods
		case "/addons":
			want = wantAddons
		default:
			t.Errorf("%s sent unexpected Forge category path %q", label, request.path)
			continue
		}
		counts[request.path]++
		if request.method != http.MethodGet || !reflect.DeepEqual(request.query, want) {
			t.Errorf("%s Forge request = %s %s %v, want GET %s with %v", label, request.method, request.path, request.query, request.path, want)
		}
	}
	if counts["/mods"] == 0 || counts["/addons"] == 0 {
		t.Errorf("%s did not request both Forge categories: %v", label, counts)
	}
	if counts["/mods"] != counts["/addons"] {
		t.Errorf("%s category request counts are unbalanced: %v", label, counts)
	}
	if exactlyOneSearch && (len(requests) != 2 || counts["/mods"] != 1 || counts["/addons"] != 1) {
		t.Errorf("%s explicit Registry query category requests = %+v; want one /mods and one /addons request", label, requests)
	}
}
