//go:build !js

package uiapp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type registryScopeCommandForgeRequest struct {
	Kind, Query string
	Page        int
	Status      int
}

type registryScopeCommandForgeFixture struct {
	mu       sync.Mutex
	requests []registryScopeCommandForgeRequest
}

func (f *registryScopeCommandForgeFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	perPage, _ := strconv.Atoi(query.Get("per_page"))
	kind, lastPage := "", 1
	status := http.StatusOK
	switch r.URL.Path {
	case "/mods":
		kind, lastPage = "mods", 2
		if query.Get("filter[spt_version]") == "" {
			status = http.StatusBadRequest
		}
	case "/addons":
		kind = "addons"
		if query.Get("include") != "mod" {
			status = http.StatusBadRequest
		}
	default:
		status = http.StatusNotFound
	}
	if r.Method != http.MethodGet || page < 1 || perPage < 1 {
		status = http.StatusBadRequest
	}
	if page > lastPage && status == http.StatusOK {
		status = http.StatusNotFound
	}
	f.mu.Lock()
	f.requests = append(f.requests, registryScopeCommandForgeRequest{Kind: kind, Query: query.Get("query"), Page: page, Status: status})
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if status != http.StatusOK {
		_, _ = fmt.Fprint(w, `{"error":"fixture rejected request"}`)
		return
	}
	_, _ = fmt.Fprintf(w, `{"data":[],"meta":{"current_page":%d,"last_page":%d,"per_page":%d,"total":%d}}`, page, lastPage, perPage, lastPage*perPage)
}

func (f *registryScopeCommandForgeFixture) snapshot() []registryScopeCommandForgeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]registryScopeCommandForgeRequest(nil), f.requests...)
}

func registryCommandPageValue(value *uint32) uint32 {
	if value == nil {
		return 0
	}
	return *value
}

func newRegistryScopeCommandDesktop(t *testing.T, endpoint string, client *http.Client) (*desktopBackend, string, string) {
	t.Helper()
	fixture := testkit.NewFixture(t)
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = endpoint
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	if client != nil {
		fixture.App.Forge.Client.HTTP = client
	}
	workspace, err := fixture.App.GetLibraryWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if workspace.ActiveLibraryID == nil {
		t.Fatal("test fixture has no active library")
	}
	libraryID, sptVersion := activeForgeSearchScope(workspace)
	return NewDesktopBackend(fixture.App, NewEventBus()).(*desktopBackend), libraryID, sptVersion
}

func TestDesktopRegistrySearchScopeTokenRefreshesInvalidBounds(t *testing.T) {
	forgeFixture := &registryScopeCommandForgeFixture{}
	forgeServer := httptest.NewServer(http.HandlerFunc(forgeFixture.serveHTTP))
	defer forgeServer.Close()
	backend, libraryID, sptVersion := newRegistryScopeCommandDesktop(t, forgeServer.URL, forgeServer.Client())
	endpoint := forgeServer.URL
	checkpoint, err := backend.GetCheckpoint()
	if err != nil || checkpoint == nil || checkpoint.VersionedWorkspace.RegistryScopeToken == "" {
		t.Fatalf("initial Registry scope checkpoint = %+v, err=%v", checkpoint, err)
	}
	admissionToken := checkpoint.VersionedWorkspace.RegistryScopeToken
	sessionBus := NewEventBus()
	session := sessionBus.SessionState()
	recoveryGeneration := session.BeginRecovery()
	if result := session.ApplyWorkspaceSnapshot(recoveryGeneration, checkpoint.VersionedWorkspace); result != SnapshotApplied {
		t.Fatalf("initialize browser session from Registry scope checkpoint: %s", result)
	}
	_, initialSessionScopeGeneration := session.registryScopeSnapshot()
	if _, bound, err := backend.ForgeSearchForScope("token-bound search", 1, 1, 20, libraryID, sptVersion, endpoint, ""); !bound || err == nil {
		t.Fatalf("tokenless scoped page-one request was admitted: bound=%v err=%v", bound, err)
	} else {
		var coded *models.Error
		if !errors.As(err, &coded) || coded.Code != registrySearchScopeChangedErrorCode {
			t.Fatalf("tokenless scoped request error = %v; want authoritative scope refresh", err)
		}
	}
	if requests := forgeFixture.snapshot(); len(requests) != 0 {
		t.Fatalf("tokenless scoped request reached Forge before admission: %+v", requests)
	}

	first, bound, err := backend.ForgeSearchForScope("token-bound search", 1, 1, 20, libraryID, sptVersion, endpoint, admissionToken)
	if err != nil || !bound || first == nil || first.ScopeToken == "" || first.ScopeTokenStale {
		t.Fatalf("initial scoped search = response %+v bound=%v err=%v", first, bound, err)
	}
	if registryCommandPageValue(first.Mods.Pagination.LastPage) != 2 || registryCommandPageValue(first.Addons.Pagination.LastPage) != 1 {
		t.Fatalf("fixture bounds = mods %d add-ons %d; want 2 and 1", registryCommandPageValue(first.Mods.Pagination.LastPage), registryCommandPageValue(first.Addons.Pagination.LastPage))
	}

	second, bound, err := backend.ForgeSearchForScope("token-bound search", 2, 1, 20, libraryID, sptVersion, endpoint, first.ScopeToken)
	if err != nil || !bound || second == nil || second.ScopeToken == "" || second.ScopeTokenStale {
		t.Fatalf("valid category-bound token search = response %+v bound=%v err=%v", second, bound, err)
	}
	pageSizeMismatch, bound, err := backend.ForgeSearchForScope("token-bound search", 2, 1, 10, libraryID, sptVersion, endpoint, second.ScopeToken)
	if err != nil || !bound || pageSizeMismatch == nil || !pageSizeMismatch.ScopeTokenStale ||
		registryCommandPageValue(pageSizeMismatch.Mods.Pagination.CurrentPage) != 1 || registryCommandPageValue(pageSizeMismatch.Addons.Pagination.CurrentPage) != 1 ||
		registryCommandPageValue(pageSizeMismatch.Mods.Pagination.PerPage) != 10 || registryCommandPageValue(pageSizeMismatch.Addons.Pagination.PerPage) != 10 {
		t.Fatalf("same-generation page-size mismatch was not refreshed on page one: response=%+v bound=%v err=%v", pageSizeMismatch, bound, err)
	}

	stale, bound, err := backend.ForgeSearchForScope("token-bound search", 2, 2, 20, libraryID, sptVersion, endpoint, second.ScopeToken)
	if err != nil || !bound || stale == nil || stale.ScopeToken == "" || !stale.ScopeTokenStale {
		t.Fatalf("request past signed add-on bound was not refreshed: response=%+v bound=%v err=%v", stale, bound, err)
	}
	if registryCommandPageValue(stale.Mods.Pagination.CurrentPage) != 1 || registryCommandPageValue(stale.Addons.Pagination.CurrentPage) != 1 {
		t.Fatalf("stale token did not refresh both categories on page 1: mods=%d add-ons=%d", registryCommandPageValue(stale.Mods.Pagination.CurrentPage), registryCommandPageValue(stale.Addons.Pagination.CurrentPage))
	}

	queryMismatch, bound, err := backend.ForgeSearchForScope("different query", 2, 1, 20, libraryID, sptVersion, endpoint, stale.ScopeToken)
	if err != nil || !bound || queryMismatch == nil || !queryMismatch.ScopeTokenStale ||
		registryCommandPageValue(queryMismatch.Mods.Pagination.CurrentPage) != 1 || registryCommandPageValue(queryMismatch.Addons.Pagination.CurrentPage) != 1 {
		t.Fatalf("token from a different query was not refreshed: response=%+v bound=%v err=%v", queryMismatch, bound, err)
	}

	settings, err := backend.app.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = "http://127.0.0.1:1/api/v0"
	if _, err := backend.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	scopeB, err := backend.GetCheckpoint()
	if err != nil || scopeB == nil || scopeB.VersionedWorkspace.RegistryScopeToken == "" {
		t.Fatalf("capture the intervening B scope: checkpoint=%+v err=%v", scopeB, err)
	}
	settings.ForgeEndpoint = endpoint
	if _, err := backend.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	scopeA, err := backend.GetCheckpoint()
	if err != nil || scopeA == nil || scopeA.VersionedWorkspace.RegistryScopeToken == "" {
		t.Fatalf("capture the returned A scope: checkpoint=%+v err=%v", scopeA, err)
	}

	// Deliver a newer ordinary A workspace before the older B/A scope events.
	// The session preserves its prior admission proof and rejects the stale events.
	ordinaryWorkspace := backend.app.Library.Workspace()
	if ordinaryWorkspace.RegistryScopeToken != "" {
		t.Fatal("ordinary workspace unexpectedly carried a Registry scope proof")
	}
	if err := sessionBus.PublishWorkspace(models.WorkspaceEvent{
		Type: models.WorkspaceEventSyncCompleted, TaskID: "event-reorder", LibraryID: libraryID,
		Status: models.SyncSuccess, Workspace: *ordinaryWorkspace,
	}); err != nil {
		t.Fatalf("publish the reordered ordinary A workspace: %v", err)
	}
	if got := session.Workspace(); got == nil || got.WorkspaceRevision != ordinaryWorkspace.WorkspaceRevision {
		t.Fatalf("ordinary A workspace event was not applied: %+v", got)
	}
	for _, staleScope := range []models.LibraryWorkspace{scopeB.VersionedWorkspace, scopeA.VersionedWorkspace} {
		if err := sessionBus.PublishWorkspace(models.WorkspaceEvent{
			Type: models.WorkspaceEventRegistryScopeChanged, Workspace: staleScope,
		}); err != nil {
			t.Fatalf("publish reordered scope snapshot at revision %d: %v", staleScope.WorkspaceRevision, err)
		}
	}
	sessionWorkspace, sessionScopeGeneration := session.registryScopeSnapshot()
	if sessionWorkspace == nil || sessionWorkspace.RegistryScopeToken != admissionToken || sessionScopeGeneration != initialSessionScopeGeneration {
		t.Fatalf("reordered events unexpectedly renewed the session admission proof: workspace=%+v generation=%d; want original generation %d", sessionWorkspace, sessionScopeGeneration, initialSessionScopeGeneration)
	}

	requestsBeforeStaleAdmission := len(forgeFixture.snapshot())
	if _, bound, err := backend.ForgeSearchForScope("new first query", 1, 1, 20, libraryID, sptVersion, endpoint, admissionToken); !bound || err == nil {
		t.Fatalf("pre-ABA admission proof authorized a first request after A→B→A: bound=%v err=%v", bound, err)
	} else {
		var coded *models.Error
		if !errors.As(err, &coded) || coded.Code != registrySearchScopeChangedErrorCode {
			t.Fatalf("stale first-request admission error = %v; want authoritative scope refresh", err)
		}
	}
	if got := len(forgeFixture.snapshot()); got != requestsBeforeStaleAdmission {
		t.Fatalf("stale first-request admission sent Forge traffic: before=%d after=%d", requestsBeforeStaleAdmission, got)
	}
	requestsBeforeStalePagination := len(forgeFixture.snapshot())
	if _, bound, err := backend.ForgeSearchForScope("token-bound search", 2, 1, 20, libraryID, sptVersion, endpoint, second.ScopeToken); !bound || err == nil {
		t.Fatalf("pre-ABA pagination token was admitted after reordered A→B→A events: bound=%v err=%v", bound, err)
	} else {
		var coded *models.Error
		if !errors.As(err, &coded) || coded.Code != registrySearchScopeChangedErrorCode {
			t.Fatalf("pre-ABA pagination token error = %v; want authoritative scope refresh", err)
		}
		workspace, ok := coded.Data.(*models.LibraryWorkspace)
		if !ok || workspace == nil || workspace.RegistryScopeToken == "" || workspace.ActiveLibraryID == nil ||
			*workspace.ActiveLibraryID != libraryID || workspace.Settings.ForgeEndpoint != endpoint {
			t.Fatalf("stale pagination error omitted the authoritative A workspace admission proof: %+v", coded.Data)
		}
		if result := session.ApplyWorkspaceSnapshot(session.Generation(), *workspace); result != SnapshotApplied {
			t.Fatalf("apply authoritative scope refresh after stale pagination: %s", result)
		}
		refreshedWorkspace, refreshedGeneration := session.registryScopeSnapshot()
		if refreshedWorkspace == nil || refreshedWorkspace.RegistryScopeToken == admissionToken || refreshedGeneration <= initialSessionScopeGeneration {
			t.Fatalf("authoritative scope refresh did not renew session admission: workspace=%+v generation=%d", refreshedWorkspace, refreshedGeneration)
		}
	}
	if got := len(forgeFixture.snapshot()); got != requestsBeforeStalePagination {
		t.Fatalf("pre-ABA pagination token reached Forge after reordered events: before=%d after=%d", requestsBeforeStalePagination, got)
	}

	requests := forgeFixture.snapshot()
	if len(requests) == 0 {
		t.Fatal("scoped search did not reach the loopback Forge fixture")
	}
	for _, request := range requests {
		if request.Status != http.StatusOK {
			t.Errorf("Forge fixture received non-success request: %+v", request)
		}
	}
}

func TestRegistryForgeSearchHTTPCommandSupportsScopedAndLegacyClients(t *testing.T) {
	forgeFixture := &registryScopeCommandForgeFixture{}
	forgeServer := httptest.NewServer(http.HandlerFunc(forgeFixture.serveHTTP))
	defer forgeServer.Close()
	backend, libraryID, sptVersion := newRegistryScopeCommandDesktop(t, forgeServer.URL, forgeServer.Client())
	bus := NewEventBus()
	mux := http.NewServeMux()
	lifecycle := RegisterHandlers(mux, backend, bus)
	defer lifecycle.Stop()
	apiServer := httptest.NewServer(mux)
	defer apiServer.Close()

	send := func(input any) apiResponse {
		t.Helper()
		payload, err := json.Marshal(struct {
			Name  string `json:"name"`
			Input any    `json:"input"`
		}{Name: CommandForgeSearch, Input: input})
		if err != nil {
			t.Fatal(err)
		}
		request, err := http.NewRequest(http.MethodPost, apiServer.URL+"/api/command", bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-Modkeeper-Request", "1")
		request.Header.Set("Origin", apiServer.URL)
		response, err := apiServer.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("ForgeSearch command HTTP status = %d", response.StatusCode)
		}
		var result apiResponse
		if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}

	baseInput := map[string]any{"query": "browser scoped query", "modPage": 1, "addonPage": 1, "perPage": 20}
	wrongScope := map[string]any{"libraryId": libraryID, "sptVersion": sptVersion, "endpoint": "http://127.0.0.1:1/api/v0"}
	badInput := map[string]any{"query": "browser scoped query", "modPage": 1, "addonPage": 1, "perPage": 20, "scope": wrongScope}
	if result := send(badInput); result.ErrorCode != registrySearchScopeChangedErrorCode {
		t.Fatalf("wrong scope command error code = %q; want %q (error=%q)", result.ErrorCode, registrySearchScopeChangedErrorCode, result.Error)
	}
	missingAdmission := map[string]any{"query": "browser scoped query", "modPage": 1, "addonPage": 1, "perPage": 20, "scope": map[string]any{
		"libraryId": libraryID, "sptVersion": sptVersion, "endpoint": forgeServer.URL,
	}}
	if result := send(missingAdmission); result.ErrorCode != registrySearchScopeChangedErrorCode {
		t.Fatalf("scoped page-one command without an admission proof error code = %q; want %q", result.ErrorCode, registrySearchScopeChangedErrorCode)
	}

	validScope := map[string]any{"libraryId": libraryID, "sptVersion": sptVersion, "endpoint": forgeServer.URL}
	checkpoint, err := backend.GetCheckpoint()
	if err != nil || checkpoint == nil || checkpoint.VersionedWorkspace.RegistryScopeToken == "" {
		t.Fatalf("browser Registry admission checkpoint = %+v, err=%v", checkpoint, err)
	}
	validScope["token"] = checkpoint.VersionedWorkspace.RegistryScopeToken
	baseInput["scope"] = validScope
	firstResult := send(baseInput)
	if firstResult.Error != "" {
		t.Fatalf("scoped browser command failed: %s", firstResult.Error)
	}
	var first models.ForgeSearchResponse
	if err := json.Unmarshal(firstResult.Result, &first); err != nil {
		t.Fatal(err)
	}
	if first.ScopeToken == "" || first.ScopeTokenStale {
		t.Fatalf("scoped browser command response token = %q stale=%v", first.ScopeToken, first.ScopeTokenStale)
	}

	validScope["token"] = first.ScopeToken
	baseInput["modPage"], baseInput["addonPage"] = 2, 1
	secondResult := send(baseInput)
	if secondResult.Error != "" {
		t.Fatalf("scoped follow-up browser command failed: %s", secondResult.Error)
	}
	var second models.ForgeSearchResponse
	if err := json.Unmarshal(secondResult.Result, &second); err != nil {
		t.Fatal(err)
	}
	if second.ScopeToken == "" || second.ScopeTokenStale {
		t.Fatalf("scoped follow-up token = %q stale=%v", second.ScopeToken, second.ScopeTokenStale)
	}

	legacyResult := send(map[string]any{"query": "legacy browser query", "modPage": 1, "addonPage": 1, "perPage": 20})
	if legacyResult.Error != "" {
		t.Fatalf("legacy ForgeSearch command failed: %s", legacyResult.Error)
	}
	var legacy models.ForgeSearchResponse
	if err := json.Unmarshal(legacyResult.Result, &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.ScopeToken != "" || legacy.ScopeTokenStale {
		t.Fatalf("legacy response unexpectedly used the scoped extension: %+v", legacy)
	}
}

func TestRegistryScopeMutationsReachEveryBrowserSession(t *testing.T) {
	fixture := testkit.NewFixture(t)
	firstWorkspace := fixture.Workspace()
	if firstWorkspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no initial active library")
	}
	firstLibraryID := *firstWorkspace.ActiveLibraryID
	otherLibraryRoot := filepath.Join(fixture.Env.Root, "registry-scope-other-library")
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &otherLibraryRoot}); err != nil {
		t.Fatalf("create the second local fixture library: %v", err)
	}
	initialWorkspace := fixture.Workspace()
	if initialWorkspace.ActiveLibraryID == nil || *initialWorkspace.ActiveLibraryID == firstLibraryID {
		t.Fatalf("fixture second library was not activated: %+v", initialWorkspace)
	}

	bus := NewEventBus()
	backend := NewDesktopBackend(fixture.App, bus).(*desktopBackend)
	mux := http.NewServeMux()
	lifecycle := RegisterHandlers(mux, backend, bus)
	defer lifecycle.Stop()
	apiServer := httptest.NewServer(mux)
	defer apiServer.Close()

	checkpoint, err := backend.GetCheckpoint()
	if err != nil || checkpoint == nil || checkpoint.VersionedWorkspace.RegistryScopeToken == "" {
		t.Fatalf("initial browser scope checkpoint = %+v, err=%v", checkpoint, err)
	}
	sessions := []*SessionState{NewSessionState(), NewSessionState()}
	sessionGenerations := make([]uint64, len(sessions))
	for i, state := range sessions {
		generation := state.BeginRecovery()
		if result := state.ApplyWorkspaceSnapshot(generation, checkpoint.VersionedWorkspace); result != SnapshotApplied {
			t.Fatalf("initialize browser session %d from checkpoint: %s", i+1, result)
		}
		_, sessionGenerations[i] = state.registryScopeSnapshot()
	}
	cursors := []uint64{bus.Cursor(), bus.Cursor()}

	pollAndApply := func(label string) {
		t.Helper()
		for i, state := range sessions {
			request, err := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/events?after=%d", apiServer.URL, cursors[i]), nil)
			if err != nil {
				t.Fatal(err)
			}
			response, err := apiServer.Client().Do(request)
			if err != nil {
				t.Fatalf("session %d poll %s scope event: %v", i+1, label, err)
			}
			var page struct {
				Events []apiEvent `json:"events"`
				Next   uint64     `json:"next"`
			}
			decodeErr := json.NewDecoder(response.Body).Decode(&page)
			_ = response.Body.Close()
			if decodeErr != nil {
				t.Fatalf("decode session %d event poll: %v", i+1, decodeErr)
			}
			if response.StatusCode != http.StatusOK {
				t.Fatalf("session %d event poll status = %d", i+1, response.StatusCode)
			}
			found := false
			for _, event := range page.Events {
				if event.Kind != EventWorkspace {
					continue
				}
				var scopeEvent models.WorkspaceEvent
				if err := json.Unmarshal(event.Data, &scopeEvent); err != nil {
					t.Fatalf("decode Registry scope workspace event: %v", err)
				}
				if scopeEvent.Type != models.WorkspaceEventRegistryScopeChanged {
					continue
				}
				found = true
				if scopeEvent.Workspace.RegistryScopeToken == "" {
					t.Fatalf("session %d %s event omitted renewed admission proof", i+1, label)
				}
				if result := state.ApplyWorkspaceSnapshot(state.Generation(), scopeEvent.Workspace); result != SnapshotApplied {
					t.Fatalf("session %d apply %s scope snapshot: %s", i+1, label, result)
				}
			}
			if !found {
				t.Fatalf("session %d did not receive the %s scope update: %+v", i+1, label, page.Events)
			}
			cursors[i] = page.Next
			_, generation := state.registryScopeSnapshot()
			if generation <= sessionGenerations[i] {
				t.Fatalf("session %d did not advance its Registry scope generation for %s: before=%d after=%d", i+1, label, sessionGenerations[i], generation)
			}
			sessionGenerations[i] = generation
		}
	}

	if _, err := backend.ActivateLibrary(models.ActivateLibraryInput{LibraryID: firstLibraryID}); err != nil {
		t.Fatalf("activate the first library through the authoritative adapter: %v", err)
	}
	pollAndApply("library activation")
	for i, state := range sessions {
		workspace := state.Workspace()
		if workspace == nil || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != firstLibraryID {
			t.Fatalf("session %d did not receive the activated library: %+v", i+1, workspace)
		}
	}

	settings, err := backend.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = "http://127.0.0.1:12345/api/v0"
	if _, err := backend.SaveSettings(settings); err != nil {
		t.Fatalf("save the loopback-only Registry endpoint: %v", err)
	}
	pollAndApply("Forge endpoint save")
	for i, state := range sessions {
		workspace := state.Workspace()
		if workspace == nil || workspace.Settings.ForgeEndpoint != settings.ForgeEndpoint || workspace.RegistryScopeToken == "" {
			t.Fatalf("session %d did not receive authoritative settings and renewed scope proof: %+v", i+1, workspace)
		}
	}
}
