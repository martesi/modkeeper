//go:build !js

package uiapp

import (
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
	type search struct {
		query           string
		perPage         uint32
		endpoint, token string
	}
	command := search{"original query", 20, server.URL, first.ScopeToken}
	dispatch := func(input search) (*models.ForgeSearchResponse, error) {
		response, bound, err := backend.RefreshForgeSearchForScope(input.query, input.perPage, libraryID, sptVersion, input.endpoint, input.token)
		if err == nil && !bound {
			t.Fatal("scoped refresh was not enforced")
		}
		return response, err
	}
	for _, tc := range []struct {
		name string
		edit func(*search)
	}{
		{"unscoped endpoint", func(input *search) { input.endpoint = "http://127.0.0.1:1" }},
		{"different query", func(input *search) { input.query = "different query" }},
		{"different page size", func(input *search) { input.perPage = 30 }},
		{"admission-only proof", func(input *search) { input.token = admission }},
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

	response, err := dispatch(command)
	if err != nil || response == nil {
		t.Fatalf("refresh failed: %v", err)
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
