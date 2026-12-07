//go:build e2e && !server

package main

import (
	"fmt"
	"net/http"
	"testing"
)

func assertRegistryPaginationRequests(t *testing.T, requests []registryPaginationRequest) {
	t.Helper()
	// Each unique shared category page reaches the fixture once. Previous
	// navigation calls ForgeSearch again, while CachedJSON serves those responses
	// from cache. The synthetic fixture returns empty data for exhausted add-ons.
	want := map[string]int{
		"mod:1": 1, "addon:1": 1,
		"mod:2": 1, "addon:2": 1,
		"mod:3": 1, "addon:3": 1,
	}
	seen := make(map[string]int, len(want))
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
		if request.Query != registryPaginationQuery || request.Method != http.MethodGet || request.Status != http.StatusOK || request.PerPage != registryPaginationPerPage {
			t.Errorf("unexpected production Forge pagination request: %+v", request)
			continue
		}
		key := fmt.Sprintf("%s:%d", request.Kind, request.Page)
		if _, ok := want[key]; !ok {
			t.Errorf("unexpected production Forge page request %q: %+v", key, request)
			continue
		}
		seen[key]++
	}
	if len(seen) != len(want) {
		t.Errorf("production Registry Forge page requests = %v; want page counts %v", seen, want)
	}
	for key, count := range want {
		if seen[key] != count {
			t.Errorf("production Registry requested Forge page %q %d times; want %d", key, seen[key], count)
		}
	}
	if len(initialSeen) != 2 {
		t.Errorf("initial Registry search endpoints = %v; want one mods and one add-ons request", initialSeen)
	}
}

func assertRegistryPaginationCacheHits(t *testing.T, calls []registryPaginationSearchCall, requests []registryPaginationRequest) {
	t.Helper()
	// Repeated ForgeSearch calls without matching HTTP requests prove the real
	// desktop backend served those exact category URLs from CachedJSON.
	searchCounts := make(map[string]int, 6)
	requestCounts := make(map[string]int, 6)
	for _, call := range calls {
		if call.Query == "" {
			continue
		}
		searchCounts[fmt.Sprintf("mod:%d", call.ModPage)]++
		searchCounts[fmt.Sprintf("addon:%d", call.AddonPage)]++
	}
	for _, request := range requests {
		if request.Query == "" {
			continue
		}
		requestCounts[fmt.Sprintf("%s:%d", request.Kind, request.Page)]++
	}
	wantHits := map[string]int{
		"mod:1": 1, "addon:1": 1,
		"mod:2": 1, "addon:2": 1,
		"mod:3": 0, "addon:3": 0,
	}
	for key, want := range wantHits {
		got := searchCounts[key] - requestCounts[key]
		if got != want {
			t.Errorf("Forge CachedJSON hits for %s = %d (ForgeSearch calls=%d, fixture requests=%d); want %d", key, got, searchCounts[key], requestCounts[key], want)
		}
	}
}

func assertRegistryPaginationSearchCalls(t *testing.T, calls []registryPaginationSearchCall) {
	t.Helper()
	want := []registryPaginationSearchCall{
		{Query: "", ModPage: 1, AddonPage: 1, PerPage: registryPaginationPerPage},
		{Query: registryPaginationQuery, ModPage: 1, AddonPage: 1, PerPage: registryPaginationPerPage},
		{Query: registryPaginationQuery, ModPage: 2, AddonPage: 2, PerPage: registryPaginationPerPage},
		{Query: registryPaginationQuery, ModPage: 3, AddonPage: 3, PerPage: registryPaginationPerPage},
		{Query: registryPaginationQuery, ModPage: 2, AddonPage: 2, PerPage: registryPaginationPerPage},
		{Query: registryPaginationQuery, ModPage: 1, AddonPage: 1, PerPage: registryPaginationPerPage},
	}
	if len(calls) != len(want) {
		t.Fatalf("production Registry ForgeSearch calls = %+v; want %+v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Errorf("production Registry ForgeSearch call %d = %+v; want %+v", i, calls[i], want[i])
		}
	}
}
