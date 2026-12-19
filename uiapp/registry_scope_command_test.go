//go:build !js

package uiapp

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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
