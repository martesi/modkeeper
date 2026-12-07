//go:build e2e && !server

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

type registryPaginationRequest struct {
	Method, Kind, Query string
	Page, PerPage       int
	Status              int
}

type registryPaginationForgeFixture struct {
	mu       sync.Mutex
	requests []registryPaginationRequest
}

type registryPaginationSearchCall struct {
	Query              string
	ModPage, AddonPage uint32
	PerPage            uint32
}

// This decorator records the production UI's page arguments, then forwards
// every command to the real DesktopBackend without changing its result.
type registryPaginationSearchRecorder struct {
	uiapp.Backend
	mu    sync.Mutex
	calls []registryPaginationSearchCall
}

func (r *registryPaginationSearchRecorder) ForgeSearch(query string, modPage, addonPage, perPage uint32) (*models.ForgeSearchResponse, error) {
	r.mu.Lock()
	r.calls = append(r.calls, registryPaginationSearchCall{Query: query, ModPage: modPage, AddonPage: addonPage, PerPage: perPage})
	r.mu.Unlock()
	return r.Backend.ForgeSearch(query, modPage, addonPage, perPage)
}

func (r *registryPaginationSearchRecorder) snapshot() []registryPaginationSearchCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]registryPaginationSearchCall(nil), r.calls...)
}

type registryPaginationWireRecord struct {
	ID   uint32 `json:"id"`
	GUID string `json:"guid"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type registryPaginationWireMeta struct {
	CurrentPage int `json:"current_page"`
	LastPage    int `json:"last_page"`
	PerPage     int `json:"per_page"`
	Total       int `json:"total"`
}

type registryPaginationWirePage struct {
	Data []registryPaginationWireRecord `json:"data"`
	Meta registryPaginationWireMeta     `json:"meta"`
}

func newRegistryPaginationForgeServer() (*httptest.Server, *registryPaginationForgeFixture) {
	fixture := &registryPaginationForgeFixture{}
	return httptest.NewServer(http.HandlerFunc(fixture.serveHTTP)), fixture
}

func (f *registryPaginationForgeFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	perPage, _ := strconv.Atoi(query.Get("per_page"))
	kind := ""
	items := []registryPaginationItem{}
	status := http.StatusOK
	switch r.URL.Path {
	case "/mods":
		kind = "mod"
		for _, item := range registryPaginationItems() {
			if item.Kind == models.ForgeKindMod {
				items = append(items, item)
			}
		}
		if query.Get("filter[spt_version]") != registryPaginationSPT {
			status = http.StatusBadRequest
		}
	case "/addons":
		kind = "addon"
		for _, item := range registryPaginationItems() {
			if item.Kind == models.ForgeKindAddon {
				items = append(items, item)
			}
		}
		if query.Get("include") != "mod" {
			status = http.StatusBadRequest
		}
	default:
		status = http.StatusNotFound
	}
	if r.Method != http.MethodGet || page < 1 || perPage != registryPaginationPerPage {
		status = http.StatusBadRequest
	}
	searchQuery := query.Get("query")
	if searchQuery != "" && searchQuery != registryPaginationQuery {
		status = http.StatusBadRequest
	}
	if searchQuery == "" {
		items = nil
	}
	last := max(1, (len(items)+registryPaginationPerPage-1)/registryPaginationPerPage)
	// Synthetic-only fixture assumption: a positive out-of-range page returns
	// HTTP 200 with empty data, the real category last_page, and the requested
	// current_page. This is not a claim about Forge's production contract.
	pageItems := []registryPaginationWireRecord{}
	start := (page - 1) * registryPaginationPerPage
	if status == http.StatusOK && start < len(items) {
		end := min(start+registryPaginationPerPage, len(items))
		for _, item := range items[start:end] {
			pageItems = append(pageItems, registryPaginationWireRecord{ID: item.ID, GUID: item.GUID, Name: item.Name, Slug: item.Slug})
		}
	}
	request := registryPaginationRequest{Method: r.Method, Kind: kind, Query: searchQuery, Page: page, PerPage: perPage, Status: status}
	f.mu.Lock()
	f.requests = append(f.requests, request)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if status != http.StatusOK {
		_, _ = fmt.Fprint(w, `{"error":"unexpected Registry pagination request"}`)
		return
	}
	response := registryPaginationWirePage{
		Data: pageItems,
		Meta: registryPaginationWireMeta{CurrentPage: page, LastPage: last, PerPage: registryPaginationPerPage, Total: len(items)},
	}
	_ = json.NewEncoder(w).Encode(response)
}

func (f *registryPaginationForgeFixture) snapshot() []registryPaginationRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]registryPaginationRequest(nil), f.requests...)
}

func TestRegistryPaginationForgeFixtureSyntheticOutOfRangePagesAreEmpty(t *testing.T) {
	for _, tc := range []struct {
		name, path, page string
		last, total      int
	}{
		{name: "mods past last page", path: "/mods", page: "4", last: 3, total: registryPaginationModCount},
		{name: "add-ons page 2 past last page", path: "/addons", page: "2", last: 1, total: registryPaginationAddonCount},
		{name: "add-ons page 3 past last page", path: "/addons", page: "3", last: 1, total: registryPaginationAddonCount},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &registryPaginationForgeFixture{}
			query := url.Values{}
			query.Set("page", tc.page)
			query.Set("per_page", fmt.Sprint(registryPaginationPerPage))
			query.Set("query", registryPaginationQuery)
			if tc.path == "/mods" {
				query.Set("filter[spt_version]", registryPaginationSPT)
			} else {
				query.Set("include", "mod")
			}
			request := httptest.NewRequest(http.MethodGet, tc.path+"?"+query.Encode(), nil)
			response := httptest.NewRecorder()
			fixture.serveHTTP(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("synthetic out-of-range %s page %s returned HTTP %d; want %d", tc.path, tc.page, response.Code, http.StatusOK)
			}
			var got registryPaginationWirePage
			if err := json.NewDecoder(response.Body).Decode(&got); err != nil {
				t.Fatalf("decode synthetic empty response: %v", err)
			}
			page, _ := strconv.Atoi(tc.page)
			if len(got.Data) != 0 || got.Meta.CurrentPage != page || got.Meta.LastPage != tc.last || got.Meta.PerPage != registryPaginationPerPage || got.Meta.Total != tc.total {
				t.Fatalf("synthetic out-of-range response = %+v with %d records; want empty data and current/last/per_page/total=%d/%d/%d/%d", got.Meta, len(got.Data), page, tc.last, registryPaginationPerPage, tc.total)
			}
			requests := fixture.snapshot()
			if len(requests) != 1 || requests[0].Status != http.StatusOK || requests[0].Page != page {
				t.Fatalf("fixture recorded synthetic out-of-range request as %+v", requests)
			}
		})
	}
}

func TestRegistryPaginationForgeFixtureRejectsMalformedRequests(t *testing.T) {
	for _, tc := range []struct {
		name   string
		path   string
		mutate func(url.Values)
	}{
		{name: "page below one", path: "/mods", mutate: func(query url.Values) { query.Set("page", "0") }},
		{name: "wrong page size", path: "/mods", mutate: func(query url.Values) { query.Set("per_page", "19") }},
		{name: "unknown query", path: "/mods", mutate: func(query url.Values) { query.Set("query", "not the fixture query") }},
		{name: "missing SPT filter", path: "/mods", mutate: func(query url.Values) { query.Del("filter[spt_version]") }},
		{name: "unsupported endpoint", path: "/unknown", mutate: func(url.Values) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &registryPaginationForgeFixture{}
			query := url.Values{}
			query.Set("page", "1")
			query.Set("per_page", fmt.Sprint(registryPaginationPerPage))
			query.Set("query", registryPaginationQuery)
			query.Set("filter[spt_version]", registryPaginationSPT)
			tc.mutate(query)
			request := httptest.NewRequest(http.MethodGet, tc.path+"?"+query.Encode(), nil)
			response := httptest.NewRecorder()
			fixture.serveHTTP(response, request)
			if response.Code < http.StatusBadRequest {
				t.Fatalf("malformed fixture request returned HTTP %d; want an error status", response.Code)
			}
			requests := fixture.snapshot()
			if len(requests) != 1 || requests[0].Status != response.Code {
				t.Fatalf("fixture recorded malformed request as %+v; response status=%d", requests, response.Code)
			}
		})
	}
}

type registryPaginationItem struct {
	Kind models.ForgeKind
	ID   uint32
	Name string
	GUID string
	Slug string
}

func registryPaginationItems() []registryPaginationItem {
	items := make([]registryPaginationItem, 0, registryPaginationModCount+registryPaginationAddonCount)
	for i := 1; i <= registryPaginationModCount; i++ {
		nameNumber := registryPaginationModCount + 1 - i
		items = append(items, registryPaginationItem{
			Kind: models.ForgeKindMod, ID: 936000 + uint32(i),
			Name: fmt.Sprintf("%s Mod %02d", registryPaginationPrefix, nameNumber),
			GUID: fmt.Sprintf("registry-pagination-mod-%02d-guid", i),
			Slug: fmt.Sprintf("registry-pagination-mod-%02d", i),
		})
	}
	items = append(items, registryPaginationItem{
		Kind: models.ForgeKindAddon, ID: 937001,
		Name: registryPaginationPrefix + " Add-on 01", GUID: "registry-pagination-addon-01-guid", Slug: "registry-pagination-addon-01",
	})
	return items
}

func registryPaginationItemsForPage(items []registryPaginationItem, page int) []registryPaginationItem {
	result := registryPaginationItemsForKindPage(items, models.ForgeKindMod, page)
	result = append(result, registryPaginationItemsForKindPage(items, models.ForgeKindAddon, page)...)
	return result
}

func registryPaginationItemsForKindPage(items []registryPaginationItem, kind models.ForgeKind, page int) []registryPaginationItem {
	kindItems := make([]registryPaginationItem, 0)
	for _, item := range items {
		if item.Kind == kind {
			kindItems = append(kindItems, item)
		}
	}
	start := (page - 1) * registryPaginationPerPage
	if start < 0 || start >= len(kindItems) {
		return nil
	}
	end := min(start+registryPaginationPerPage, len(kindItems))
	return kindItems[start:end]
}

func registryPaginationResponseItems(response *models.ForgeSearchResponse) []models.ForgeSearchItem {
	if response == nil {
		return nil
	}
	items := make([]models.ForgeSearchItem, 0, len(response.Mods.Items)+len(response.Addons.Items))
	items = append(items, response.Mods.Items...)
	items = append(items, response.Addons.Items...)
	return items
}

func registryPaginationModelIdentity(item models.ForgeSearchItem) string {
	return fmt.Sprintf("%s:%d:%s", item.Kind, item.ID, item.Name)
}

func registryPaginationFixtureIdentity(item registryPaginationItem) string {
	return fmt.Sprintf("%s:%d:%s", item.Kind, item.ID, item.Name)
}

func lastPage(value *uint32) uint32 {
	if value == nil {
		return 0
	}
	return *value
}
