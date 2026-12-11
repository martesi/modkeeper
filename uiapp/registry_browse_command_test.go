//go:build !js

package uiapp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/martes/modkeeper/backend/models"
)

func TestRegistryBrowseFilterKeepsLibraryScopeAndRebindsPageBounds(t *testing.T) {
	requests := make(chan url.Values, 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/mods":
			requests <- q
			fmt.Fprint(w, `{"data":[{"id":1,"guid":"example","name":"Mod","versions":[{"spt_version_constraint":"^4.0.0"},{"spt_version_constraint":null}]}],"meta":{"last_page":4}}`)
		case "/addons":
			if q.Has("filter[spt_version]") || q.Get("include") != "mod" {
				t.Errorf("browse filter changed add-on search: %s", r.URL)
			}
			fmt.Fprint(w, `{"data":[],"meta":{"last_page":1}}`)
		default:
			t.Errorf("unexpected per-item network request: %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	backend, libraryID, activeSPT := newRegistryScopeCommandDesktop(t, server.URL, server.Client())
	checkpoint, err := backend.GetCheckpoint()
	if err != nil {
		t.Fatal(err)
	}

	search := func(page uint32, token string, browse *string) models.ForgeSearchResponse {
		t.Helper()
		args := struct {
			Query   string                     `json:"query"`
			ModPage uint32                     `json:"modPage"`
			AddPage uint32                     `json:"addonPage"`
			PerPage uint32                     `json:"perPage"`
			Scope   registrySearchScopeCommand `json:"scope"`
		}{"", page, 1, 20, registrySearchScopeCommand{
			LibraryID: libraryID, SPTVersion: activeSPT, Endpoint: server.URL, Token: token, BrowseSPT: browse,
		}}
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		body, err := dispatchCommand(t.Context(), backend, CommandForgeSearch, raw)
		if err != nil {
			t.Fatal(err)
		}
		var result models.ForgeSearchResponse
		if err := json.Unmarshal(body, &result); err != nil {
			t.Fatal(err)
		}
		if result.SPTVersion != activeSPT {
			t.Fatalf("active library version = %q, want %q", result.SPTVersion, activeSPT)
		}
		return result
	}
	nextRequest := func() url.Values {
		t.Helper()
		select {
		case request := <-requests:
			return request
		default:
			t.Fatal("no mod request reached Forge")
			return nil
		}
	}
	initial := search(1, checkpoint.VersionedWorkspace.RegistryScopeToken, nil)
	if q := nextRequest(); q.Get("filter[spt_version]") != activeSPT || q.Get("include") != "versions" {
		t.Fatalf("default mod filter = %v", q)
	}
	if len(initial.Mods.Items) != 1 || len(initial.Mods.Items[0].SPTConstraints) != 1 || initial.Mods.Items[0].SPTConstraints[0] != "^4.0.0" {
		t.Fatalf("missing list evidence: %+v", initial.Mods.Items)
	}

	older := "3.11.4"
	changed := search(2, initial.ScopeToken, &older)
	if q := nextRequest(); q.Get("filter[spt_version]") != older || q.Get("page") != "1" || !changed.ScopeTokenStale {
		t.Fatalf("changed filter did not reset old pagination: %v; stale=%t", q, changed.ScopeTokenStale)
	}
	next := search(2, changed.ScopeToken, &older)
	if q := nextRequest(); q.Get("page") != "2" || next.ScopeTokenStale {
		t.Fatalf("new filter lost current pagination: %v; stale=%t", q, next.ScopeTokenStale)
	}

	all := ""
	search(1, next.ScopeToken, &all)
	if q := nextRequest(); q.Has("filter[spt_version]") {
		t.Fatalf("all-versions browse still has a mod filter: %v", q)
	}
}
