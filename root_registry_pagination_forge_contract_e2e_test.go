//go:build e2e && !server

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

func TestRegistryPaginationForgeFixtureSyntheticOutOfRangePagesAreEmpty(t *testing.T) {
	for _, tc := range []struct {
		name, path, page string
		last, total      int
	}{
		{name: "mods past last page", path: "/mods", page: "4", last: 3, total: registryPaginationThreePageModCount},
		{name: "add-ons page 2 past last page", path: "/addons", page: "2", last: 1, total: registryPaginationAddonCount},
		{name: "add-ons page 3 past last page", path: "/addons", page: "3", last: 1, total: registryPaginationAddonCount},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &registryPaginationForgeFixture{items: registryPaginationItems(registryPaginationThreePageModCount), allowEmptyPastLast: true}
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

func TestRegistryPaginationForgeFixtureRejectsOutOfRangePages(t *testing.T) {
	for _, tc := range []struct {
		name, path, page string
	}{
		{name: "mods past last page", path: "/mods", page: "3"},
		{name: "add-ons page 2 past last page", path: "/addons", page: "2"},
		{name: "add-ons page 3 past last page", path: "/addons", page: "3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &registryPaginationForgeFixture{items: registryPaginationItems(registryPaginationTwoPageModCount)}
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
			page, _ := strconv.Atoi(tc.page)
			if response.Code != http.StatusNotFound {
				t.Fatalf("out-of-range %s page %d returned HTTP %d; want %d", tc.path, page, response.Code, http.StatusNotFound)
			}
			requests := fixture.snapshot()
			if len(requests) != 1 || requests[0].Status != http.StatusNotFound || requests[0].Page != page {
				t.Fatalf("fixture recorded out-of-range request as %+v", requests)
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
