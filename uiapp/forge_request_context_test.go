//go:build !js

package uiapp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestHTTPForgeReadsCancelWithRequest(t *testing.T) {
	for _, tc := range []struct {
		name, command, path string
		scoped              bool
	}{
		{"search", CommandForgeSearch, "/mods", false},
		{"scoped_search", CommandForgeSearch, "/mods", true},
		{"scoped_refresh", commandRefreshForgeSearch, "/mods", true},
		{"detail", CommandForgeModDetail, "/mod/1", false},
		{"mod_versions", CommandForgeModVersions, "/mod/1/versions", false},
		{"addon_versions", CommandForgeAddonVersions, "/addon/1/versions", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := testkit.NewFixture(t)
			started, upstreamCancelled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var requests atomic.Int32
			var priming atomic.Bool
			priming.Store(tc.command == commandRefreshForgeSearch)
			var primeFixture registryScopeCommandForgeFixture
			origin := testkit.NewHTTPFixture(t, func(mux *http.ServeMux) {
				mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
					if priming.Load() {
						primeFixture.serveHTTP(w, r)
						return
					}
					if requests.Add(1) != 1 || r.Method != http.MethodGet || r.URL.Path != tc.path {
						t.Errorf("unexpected fixture request: %s %s", r.Method, r.URL.Path)
						http.NotFound(w, r)
						return
					}
					close(started)
					select {
					case <-r.Context().Done():
						close(upstreamCancelled)
					case <-release:
						http.Error(w, "fixture released", http.StatusServiceUnavailable)
					}
				})
			})
			var lifecycle *ServerLifecycle
			t.Cleanup(func() {
				close(release)
				if lifecycle != nil {
					lifecycle.Stop()
				}
			})
			settings, err := f.App.GetSettings()
			if err != nil {
				t.Fatal(err)
			}
			settings.ForgeEndpoint = origin.URL
			if _, err := f.App.SaveSettings(settings); err != nil {
				t.Fatal(err)
			}

			bus := NewEventBus()
			b := NewDesktopBackend(f.App, bus).(*desktopBackend)
			mux := http.NewServeMux()
			lifecycle = RegisterHandlersWithTaskWait(mux, b, bus, f.App.TaskWaiter())
			input := map[string]any{
				"kind": "mod", "id": 1, "page": 1,
				"modPage": 1, "addonPage": 1, "perPage": 20,
			}
			if tc.scoped {
				workspace, err := b.GetLibraryWorkspace()
				if err != nil || workspace == nil {
					t.Fatalf("scope bootstrap: %v", err)
				}
				scope := forgeSearchScopeForWorkspace(workspace)
				if workspace.RegistryScopeToken == "" || scope.libraryID == "" {
					t.Fatal("fixture did not supply an admission scope")
				}
				token := workspace.RegistryScopeToken
				if priming.Load() {
					first, bound, err := b.ForgeSearchForScope("", 1, 1, 20, scope.libraryID, scope.sptVersion, scope.endpoint, token)
					if err != nil || !bound || first == nil || first.ScopeToken == "" {
						t.Fatalf("prime page proof: bound=%t, error=%v", bound, err)
					}
					token = first.ScopeToken
					priming.Store(false)
				}
				input["scope"] = registrySearchScopeCommand{
					LibraryID: scope.libraryID, SPTVersion: scope.sptVersion, Endpoint: scope.endpoint, Token: token,
				}
			}
			payload, err := json.Marshal(map[string]any{"name": tc.command, "input": input})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			request := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/command", bytes.NewReader(payload))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Origin", "http://example.com")
			request.Header.Set("X-Modkeeper-Request", "1")
			response := httptest.NewRecorder()
			done := make(chan struct{})
			go func() { mux.ServeHTTP(response, request); close(done) }()
			select {
			case <-started:
			case <-done:
				t.Fatalf("HTTP command ended before reaching Forge: %s", response.Body)
			case <-time.After(2 * time.Second):
				t.Fatal("HTTP command did not reach the fixture")
			}
			cancel()
			select {
			case <-upstreamCancelled:
			case <-time.After(time.Second):
				t.Fatal("Forge read ignored the canceled HTTP request")
			}
			waitLifecycleStop(t, done)
			stopped := make(chan struct{})
			go func() { lifecycle.Stop(); close(stopped) }()
			waitLifecycleStop(t, stopped)
			if requests.Load() != 1 {
				t.Fatalf("canceled read made %d fixture requests, want one", requests.Load())
			}
		})
	}
}
