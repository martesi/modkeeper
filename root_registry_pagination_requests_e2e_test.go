//go:build e2e && !server

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func assertRegistryPaginationRequests(t *testing.T, requests []registryPaginationRequest, modCount int) {
	t.Helper()
	// Page 2 fetches only the remaining mod page. Its first request fails and the
	// Retry reaches the same loopback page; add-on page 1 remains cached.
	want := map[string]int{
		"mod:1": 1, "addon:1": 1, "mod:2": 2,
	}
	lastModPage := max(1, (modCount+registryPaginationPerPage-1)/registryPaginationPerPage)
	for page := 3; page <= lastModPage; page++ {
		want[fmt.Sprintf("mod:%d", page)] = 1
	}
	seen := make(map[string]int, len(want))
	statuses := make(map[string]map[int]int, len(want))
	initialSeen := make(map[string]bool, 2)
	for _, request := range requests {
		if request.Query == "" {
			if request.Method != http.MethodGet || request.Status != http.StatusOK || request.Page != 1 || request.PerPage != registryPaginationPerPage {
				t.Errorf("initial production Forge request = %+v; want successful page 1 with per_page=20", request)
			}
			if request.Kind != "mod" && request.Kind != "addon" {
				t.Errorf("unexpected initial production Forge endpoint: %+v", request)
			} else if initialSeen[request.Kind] {
				t.Errorf("production Registry repeated initial %s search", request.Kind)
			}
			initialSeen[request.Kind] = true
			continue
		}
		if request.Query != registryPaginationQuery || request.Method != http.MethodGet || request.PerPage != registryPaginationPerPage {
			t.Errorf("unexpected production Forge pagination request: %+v", request)
			continue
		}
		key := fmt.Sprintf("%s:%d", request.Kind, request.Page)
		if _, ok := want[key]; !ok {
			t.Errorf("unexpected production Forge page request %q: %+v", key, request)
			continue
		}
		seen[key]++
		if statuses[key] == nil {
			statuses[key] = make(map[int]int)
		}
		statuses[key][request.Status]++
		if request.Status != http.StatusOK && !(key == "mod:2" && request.Status == http.StatusServiceUnavailable) {
			t.Errorf("unexpected status for production Forge page %q: %+v", key, request)
		}
	}
	if len(seen) != len(want) {
		t.Errorf("production Registry Forge page requests = %v; want page counts %v", seen, want)
	}
	for key, count := range want {
		if seen[key] != count {
			t.Errorf("production Registry requested Forge page %q %d times; want %d", key, seen[key], count)
		}
	}
	if statuses["mod:2"][http.StatusServiceUnavailable] != 1 || statuses["mod:2"][http.StatusOK] != 1 {
		t.Errorf("mod page 2 statuses = %v; want one failed request and one successful retry", statuses["mod:2"])
	}
	if len(initialSeen) != 2 {
		t.Errorf("initial Registry search endpoints = %v; want one mods and one add-ons request", initialSeen)
	}
}

func assertRegistryPaginationCacheHits(t *testing.T, calls []registryPaginationSearchCall, requests []registryPaginationRequest, modCount int) {
	t.Helper()
	// Repeated category calls without matching HTTP requests prove the real
	// desktop backend served those exact URLs from CachedJSON. A failed mod
	// request stops ForgeSearch before it reaches the add-on endpoint.
	searchCounts := make(map[string]int, 6)
	requestCounts := make(map[string]int, 6)
	failedModCalls := make(map[string]int)
	for _, request := range requests {
		if request.Query == "" {
			continue
		}
		requestCounts[fmt.Sprintf("%s:%d", request.Kind, request.Page)]++
		if request.Kind == "mod" && request.Status != http.StatusOK {
			failedModCalls[fmt.Sprintf("mod:%d", request.Page)]++
		}
	}
	for _, call := range calls {
		if call.Query == "" {
			continue
		}
		modKey := fmt.Sprintf("mod:%d", call.ModPage)
		searchCounts[modKey]++
		if failedModCalls[modKey] > 0 {
			failedModCalls[modKey]--
			continue
		}
		searchCounts[fmt.Sprintf("addon:%d", call.AddonPage)]++
	}
	lastModPage := max(1, (modCount+registryPaginationPerPage-1)/registryPaginationPerPage)
	wantHits := map[string]int{"mod:1": 1, "addon:1": 2*lastModPage - 2, "mod:2": 0, "addon:2": 0}
	if lastModPage >= 3 {
		wantHits["mod:2"] = 1
	}
	for page := 3; page <= lastModPage; page++ {
		wantHits[fmt.Sprintf("mod:%d", page)] = 0
		if page < lastModPage {
			wantHits[fmt.Sprintf("mod:%d", page)] = 1
		}
	}
	for key, want := range wantHits {
		got := searchCounts[key] - requestCounts[key]
		if got != want {
			t.Errorf("Forge CachedJSON hits for %s = %d (ForgeSearch calls=%d, fixture requests=%d); want %d", key, got, searchCounts[key], requestCounts[key], want)
		}
	}
}

func assertRegistryPaginationSearchCalls(t *testing.T, calls []registryPaginationSearchCall, modCount int) {
	t.Helper()
	lastModPage := max(1, (modCount+registryPaginationPerPage-1)/registryPaginationPerPage)
	want := []registryPaginationSearchCall{
		{Query: "", ModPage: 1, AddonPage: 1, PerPage: registryPaginationPerPage, ScopeBound: true},
		{Query: registryPaginationQuery, ModPage: 1, AddonPage: 1, PerPage: registryPaginationPerPage, ScopeBound: true},
	}
	for page := 2; page <= lastModPage; page++ {
		call := registryPaginationSearchCall{Query: registryPaginationQuery, ModPage: uint32(page), AddonPage: 1, PerPage: registryPaginationPerPage, ScopeBound: true}
		want = append(want, call)
		if page == 2 {
			want = append(want, call)
		}
	}
	for page := lastModPage - 1; page >= 1; page-- {
		want = append(want, registryPaginationSearchCall{Query: registryPaginationQuery, ModPage: uint32(page), AddonPage: 1, PerPage: registryPaginationPerPage, ScopeBound: true})
	}
	if len(calls) != len(want) {
		t.Fatalf("production Registry ForgeSearch calls = %+v; want %+v", calls, want)
	}
	for i := range want {
		got := calls[i]
		if i < 2 && got.ScopeToken == "" {
			t.Errorf("production Registry initial call %d omitted its checkpoint admission proof", i)
		}
		if i >= 2 && got.ScopeToken == "" {
			t.Errorf("production Registry pagination call %d omitted the scope token for its cached bounds", i)
		}
		got.ScopeToken = ""
		if i == 2 {
			if !strings.Contains(got.ScopeError, "HTTP 503") {
				t.Errorf("first page-2 request error = %q; want loopback HTTP 503", got.ScopeError)
			}
		} else if got.ScopeError != "" {
			t.Errorf("production Registry ForgeSearch call %d unexpectedly failed: %q", i, got.ScopeError)
		}
		got.ScopeError = ""
		if got != want[i] {
			t.Errorf("production Registry ForgeSearch call %d = %+v; want %+v", i, got, want[i])
		}
	}
}
