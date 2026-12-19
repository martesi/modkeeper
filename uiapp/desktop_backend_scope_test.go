//go:build !js

package uiapp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestRootScreenBackendForwardsRegistryScope(t *testing.T) {
	backend := &registryScopeForwardingTestBackend{calls: make(chan registryScopeForwardingCall, 1)}
	root := &rootScreenBackend{Backend: backend}
	_, bound, err := root.ForgeSearchForScope("query", 2, 1, 20, "library", "4.0.11", "http://127.0.0.1:12345/api/v0", "saved-token")
	if err != nil {
		t.Fatal(err)
	}
	if !bound {
		t.Fatal("root wrapper did not report the supported scoped request")
	}
	want := registryScopeForwardingCall{
		query: "query", libraryID: "library", sptVersion: "4.0.11", endpoint: "http://127.0.0.1:12345/api/v0",
		token:   "saved-token",
		modPage: 2, addonPage: 1, perPage: 20,
	}
	if got := <-backend.calls; got != want {
		t.Fatalf("root wrapper forwarded scope %+v; want %+v", got, want)
	}
}

func TestRootScreenBackendReportsUnsupportedScopeWithoutDispatch(t *testing.T) {
	backend := &registryLegacySearchTestBackend{calls: make(chan registryScopeForwardingCall, 1)}
	root := &rootScreenBackend{Backend: backend}
	_, bound, err := root.ForgeSearchForScope("query", 2, 1, 20, "library", "4.0.11", "http://127.0.0.1:12345/api/v0", "")
	if err != nil {
		t.Fatal(err)
	}
	if bound {
		t.Fatal("root wrapper reported scope binding without backend support")
	}
	select {
	case got := <-backend.calls:
		t.Fatalf("unsupported scoped search silently dispatched legacy request %+v", got)
	default:
	}
}

func TestSessionStateRegistryScopeGenerationAdvancesAcrossObservedABA(t *testing.T) {
	state := NewSessionState()
	for _, workspace := range []models.LibraryWorkspace{
		registryScopeTestWorkspace(1, "library-a", "http://127.0.0.1:12345/api/v0"),
		registryScopeTestWorkspace(2, "library-b", "http://127.0.0.1:12345/api/v0"),
		registryScopeTestWorkspace(3, "library-a", "http://127.0.0.1:12345/api/v0"),
	} {
		if result := state.ApplyWorkspaceSnapshot(state.Generation(), workspace); result != SnapshotApplied {
			t.Fatalf("apply scope snapshot at revision %d: %s", workspace.WorkspaceRevision, result)
		}
	}
	workspace, generation := state.registryScopeSnapshot()
	if workspace == nil || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != "library-a" || generation != 3 {
		t.Fatalf("final A scope snapshot = workspace %+v generation %d; want library A with a generation recording both transitions", workspace, generation)
	}
}

func TestRootScreenBackendFailsClosedForLegacySearchAfterObservedScopeABA(t *testing.T) {
	state := NewSessionState()
	initial := registryScopeTestWorkspace(1, "library-a", "http://127.0.0.1:12345/api/v0")
	if result := state.ApplyWorkspaceSnapshot(state.Generation(), initial); result != SnapshotApplied {
		t.Fatalf("install initial scope workspace: %s", result)
	}
	backend := &registryLegacySearchTestBackend{calls: make(chan registryScopeForwardingCall, 1)}
	root := &rootScreenBackend{Backend: backend, state: state}
	for _, workspace := range []models.LibraryWorkspace{
		registryScopeTestWorkspace(2, "library-a", "http://127.0.0.1:54321/api/v0"),
		registryScopeTestWorkspace(3, "library-a", "http://127.0.0.1:12345/api/v0"),
	} {
		if result := state.ApplyWorkspaceSnapshot(state.Generation(), workspace); result != SnapshotApplied {
			t.Fatalf("apply A→B→A scope transition at revision %d: %s", workspace.WorkspaceRevision, result)
		}
	}
	_, bound, err := root.ForgeSearchForScope("ABA query", 2, 1, 20, "library-a", "4.0.11", "http://127.0.0.1:12345/api/v0", "")
	if err != nil || bound {
		t.Fatalf("legacy search reported a scope binding after A→B→A: bound=%v err=%v", bound, err)
	}
	select {
	case got := <-backend.calls:
		t.Fatalf("unscoped browser-style search was dispatched after A→B→A: %+v", got)
	default:
	}
}

func registryScopeTestWorkspace(revision uint64, activeLibraryID, endpoint string) models.LibraryWorkspace {
	sptVersion := "4.0.11"
	libraryA := models.LibrarySummary{ID: "library-a", SPTVersion: &sptVersion}
	libraryB := models.LibrarySummary{ID: "library-b", SPTVersion: &sptVersion}
	return models.LibraryWorkspace{
		ServerEpoch: "scope-test-epoch", WorkspaceRevision: revision,
		ActiveLibraryID: &activeLibraryID,
		Libraries:       []models.LibraryEntry{models.SummaryEntry(libraryA), models.SummaryEntry(libraryB)},
		Settings:        config.AppSettings{ForgeEndpoint: endpoint},
	}
}

type registryScopeForwardingCall struct {
	query, libraryID, sptVersion, endpoint string
	token                                  string
	modPage, addonPage, perPage            uint32
}

type registryScopeForwardingTestBackend struct {
	Backend
	calls chan registryScopeForwardingCall
}

func (b *registryScopeForwardingTestBackend) ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	b.calls <- registryScopeForwardingCall{query, libraryID, sptVersion, endpoint, token, modPage, addonPage, perPage}
	return &models.ForgeSearchResponse{ScopeToken: "test-scope-token"}, true, nil
}

type registryLegacySearchTestBackend struct {
	Backend
	calls chan registryScopeForwardingCall
}

func (b *registryLegacySearchTestBackend) ForgeSearch(query string, modPage, addonPage, perPage uint32) (*models.ForgeSearchResponse, error) {
	b.calls <- registryScopeForwardingCall{query: query, modPage: modPage, addonPage: addonPage, perPage: perPage}
	return &models.ForgeSearchResponse{}, nil
}

func TestDesktopForgeSearchForScopeValidatesAndPinsTheAuthoritativeSnapshot(t *testing.T) {
	fixture := testkit.NewFixture(t)
	var firstRequests, changedEndpointRequests atomic.Int32
	modSPTFilter := make(chan string, 1)
	enteredModRequest, enteredAddonRequest := make(chan struct{}), make(chan struct{})
	releaseModRequest, releaseAddonRequest := make(chan struct{}), make(chan struct{})
	var releaseModOnce, releaseAddonOnce sync.Once
	releaseMod := func() { releaseModOnce.Do(func() { close(releaseModRequest) }) }
	releaseAddon := func() { releaseAddonOnce.Do(func() { close(releaseAddonRequest) }) }
	defer releaseMod()
	defer releaseAddon()

	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		firstRequests.Add(1)
		if r.URL.Path == "/mods" {
			modSPTFilter <- r.URL.Query().Get("filter[spt_version]")
			close(enteredModRequest)
			<-releaseModRequest
		} else if r.URL.Path == "/addons" {
			close(enteredAddonRequest)
			<-releaseAddonRequest
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"data":[],"meta":{"last_page":1}}`)
	}))
	defer first.Close()
	changed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		changedEndpointRequests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"data":[],"meta":{"last_page":1}}`)
	}))
	defer changed.Close()

	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = first.URL
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	fixture.App.Forge.Client.HTTP = first.Client()
	workspace, err := fixture.App.GetLibraryWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	libraryID, sptVersion := activeForgeSearchScope(workspace)
	backend := NewDesktopBackend(fixture.App, NewEventBus()).(*desktopBackend)

	if _, bound, err := backend.ForgeSearchForScope("scope validation", 1, 1, 20, libraryID, sptVersion, changed.URL, ""); !bound || err == nil {
		t.Fatal("search accepted an endpoint that differs from authoritative settings")
	}
	if _, bound, err := backend.ForgeSearchForScope("scope validation", 1, 1, 20, libraryID, sptVersion+"-stale", first.URL, ""); !bound || err == nil {
		t.Fatal("search accepted an SPT version that differs from the authoritative workspace")
	}
	if firstRequests.Load() != 0 || changedEndpointRequests.Load() != 0 {
		t.Fatalf("scope mismatch sent Forge traffic: configured=%d untrusted=%d", firstRequests.Load(), changedEndpointRequests.Load())
	}
	checkpoint, err := backend.GetCheckpoint()
	if err != nil || checkpoint == nil || checkpoint.VersionedWorkspace.RegistryScopeToken == "" {
		t.Fatalf("get server-issued Registry scope admission proof: checkpoint=%+v err=%v", checkpoint, err)
	}
	admissionToken := checkpoint.VersionedWorkspace.RegistryScopeToken

	type searchResult struct {
		response *models.ForgeSearchResponse
		err      error
	}
	result := make(chan searchResult, 1)
	go func() {
		response, _, err := backend.ForgeSearchForScope("bound snapshot", 1, 1, 20, libraryID, sptVersion, first.URL, admissionToken)
		result <- searchResult{response, err}
	}()
	select {
	case <-enteredModRequest:
	case <-time.After(time.Second):
		t.Fatal("validated loopback mod request did not start")
	}
	if got := <-modSPTFilter; got != sptVersion {
		t.Fatalf("Forge mod filter used SPT version %q; want %q", got, sptVersion)
	}
	settings.ForgeEndpoint = changed.URL
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	releaseMod()
	select {
	case <-enteredAddonRequest:
	case <-time.After(time.Second):
		t.Fatal("add-on request did not stay on the captured loopback endpoint")
	}
	settings.ForgeEndpoint = first.URL
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	releaseAddon()
	select {
	case got := <-result:
		if got.err != nil {
			t.Fatalf("scoped Forge search: %v", got.err)
		}
		if got.response == nil || got.response.SPTVersion != sptVersion {
			t.Fatalf("scoped Forge response version=%v; want %q", got.response, sptVersion)
		}
	case <-time.After(time.Second):
		t.Fatal("scoped Forge search did not finish")
	}
	if got := firstRequests.Load(); got != 2 {
		t.Fatalf("captured endpoint handled %d category requests; want 2", got)
	}
	if got := changedEndpointRequests.Load(); got != 0 {
		t.Fatalf("endpoint change split the category requests: new endpoint handled %d requests", got)
	}
}
