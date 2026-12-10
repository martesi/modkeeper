//go:build !js

package uiapp

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/martes/modkeeper/backend/models"
)

func TestRegistryRefreshCommandRequiresMatchingPaginationProof(t *testing.T) {
	fixture := &registryScopeCommandForgeFixture{}
	server := httptest.NewServer(http.HandlerFunc(fixture.serveHTTP))
	defer server.Close()
	backend, libraryID, sptVersion := newRegistryScopeCommandDesktop(t, server.URL, server.Client())
	checkpoint, err := backend.GetCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	admission := checkpoint.VersionedWorkspace.RegistryScopeToken
	first, bound, err := backend.ForgeSearchForScope("original query", 1, 1, 20, libraryID, sptVersion, server.URL, admission)
	if err != nil || !bound || first == nil || first.ScopeToken == "" {
		t.Fatalf("prime scoped pagination: response=%+v bound=%t err=%v", first, bound, err)
	}
	initial := len(fixture.snapshot())
	command := registryRefreshSearchCommand{
		Query: "original query", PerPage: 20,
		Scope: registrySearchScopeCommand{LibraryID: libraryID, SPTVersion: sptVersion, Endpoint: server.URL, Token: first.ScopeToken},
	}
	dispatch := func(input registryRefreshSearchCommand) (json.RawMessage, error) {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		return dispatchCommand(t.Context(), backend, commandRefreshForgeSearch, raw)
	}
	for _, tc := range []struct {
		name string
		edit func(*registryRefreshSearchCommand)
	}{
		{"unscoped endpoint", func(input *registryRefreshSearchCommand) { input.Scope.Endpoint = "http://127.0.0.1:1" }},
		{"different query", func(input *registryRefreshSearchCommand) { input.Query = "different query" }},
		{"different page size", func(input *registryRefreshSearchCommand) { input.PerPage = 30 }},
		{"admission-only proof", func(input *registryRefreshSearchCommand) { input.Scope.Token = admission }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := command
			tc.edit(&input)
			_, err := dispatch(input)
			var coded *models.Error
			if !errors.As(err, &coded) || coded.Code != registrySearchScopeChangedErrorCode {
				t.Fatalf("refresh mismatched scope: got %v", err)
			}
			if requests := len(fixture.snapshot()); requests != initial {
				t.Fatalf("mismatched scope sent %d Forge requests", requests-initial)
			}
		})
	}

	raw, err := dispatch(command)
	if err != nil {
		t.Fatal(err)
	}
	var response models.ForgeSearchResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	if response.ScopeToken == "" || response.ScopeTokenStale {
		t.Fatal("fresh page one did not return a usable pagination token")
	}
	requests := fixture.snapshot()[initial:]
	if len(requests) != 2 || requests[0].Kind != "mods" || requests[0].Page != 1 ||
		requests[1].Kind != "addons" || requests[1].Page != 1 {
		t.Fatalf("refresh did not bypass both warm cache entries on page one: %v", requests)
	}
}
