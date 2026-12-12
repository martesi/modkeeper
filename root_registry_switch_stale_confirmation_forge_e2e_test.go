//go:build e2e && !server

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

type registrySwitchStaleRequest struct {
	Method string
	Path   string
	Query  url.Values
	Status int
}

type registrySwitchStaleForgeFixture struct {
	mu       sync.Mutex
	requests []registrySwitchStaleRequest
}

func newRegistrySwitchStaleForgeServer() (*httptest.Server, *registrySwitchStaleForgeFixture) {
	fixture := &registrySwitchStaleForgeFixture{}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		respond := func(status int, body string) {
			fixture.mu.Lock()
			fixture.requests = append(fixture.requests, registrySwitchStaleRequest{
				Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Status: status,
			})
			fixture.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = fmt.Fprint(w, body)
		}
		switch r.URL.Path {
		case "/mods":
			if r.URL.Query().Get("filter[spt_version]") != registrySwitchStaleSPT {
				respond(http.StatusBadRequest, `{"error":"fixture requires production SPT filter"}`)
				return
			}
			respond(http.StatusOK, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/addons":
			if r.URL.Query().Get("include") != "mod" {
				respond(http.StatusBadRequest, `{"error":"fixture requires production add-on parent include"}`)
				return
			}
			if r.URL.Query().Get("query") == registrySwitchStaleQuery {
				respond(http.StatusOK, fmt.Sprintf(`{"data":[{"id":%d,"guid":%q,"name":%q,"slug":"registry-switch-stale-addon","is_detached":true}],"meta":{"current_page":1,"last_page":1}}`, registrySwitchStaleAddonID, registrySwitchStaleAddonGUID, registrySwitchStaleAddonName))
				return
			}
			respond(http.StatusOK, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case fmt.Sprintf("/addon/%d", registrySwitchStaleAddonID):
			if r.URL.Query().Get("include") != "mod" {
				respond(http.StatusBadRequest, `{"error":"fixture requires production add-on detail include"}`)
				return
			}
			respond(http.StatusOK, fmt.Sprintf(`{"data":{"id":%d,"guid":%q,"name":%q,"slug":"registry-switch-stale-addon","description":%q,"is_detached":true}}`, registrySwitchStaleAddonID, registrySwitchStaleAddonGUID, registrySwitchStaleAddonName, registrySwitchStaleAddonDetail))
		case fmt.Sprintf("/addon/%d/versions", registrySwitchStaleAddonID):
			if r.URL.Query().Get("filter[spt_version]") != registrySwitchStaleSPT || r.URL.Query().Get("include") != "dependencies" {
				respond(http.StatusBadRequest, `{"error":"fixture requires production SPT version and dependency filters"}`)
				return
			}
			respond(http.StatusOK, fmt.Sprintf(`{"data":[{"id":%d,"version":%q,"link":%q,"content_length":1,"spt_version_constraint":%q}],"meta":{"current_page":1,"last_page":1}}`, registrySwitchStaleVersionID, registrySwitchStaleVersion, server.URL+"/archive.zip", registrySwitchStaleConstraint))
		case "/archive.zip":
			respond(http.StatusForbidden, `{"error":"archive download is forbidden in this read-only journey"}`)
		default:
			respond(http.StatusNotFound, `{"error":"not found"}`)
		}
	}))
	return server, fixture
}

func (f *registrySwitchStaleForgeFixture) snapshot() []registrySwitchStaleRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]registrySwitchStaleRequest(nil), f.requests...)
}

func validateRegistrySwitchStaleForgeRequests(requests []registrySwitchStaleRequest) error {
	allowed := map[string]bool{
		"/mods": true, "/addons": true,
		fmt.Sprintf("/addon/%d", registrySwitchStaleAddonID):          true,
		fmt.Sprintf("/addon/%d/versions", registrySwitchStaleAddonID): true,
	}
	seen := map[string]bool{}
	for _, request := range requests {
		if request.Method != http.MethodGet || !allowed[request.Path] || request.Status != http.StatusOK {
			return fmt.Errorf("unexpected local Forge request %s %s status=%d", request.Method, request.Path, request.Status)
		}
		switch request.Path {
		case "/mods":
			if request.Query.Get("filter[spt_version]") != registrySwitchStaleSPT {
				return fmt.Errorf("real Registry mod search filter=%q; want SPT %s", request.Query.Get("filter[spt_version]"), registrySwitchStaleSPT)
			}
			if request.Query.Get("query") == registrySwitchStaleQuery {
				seen["target mod search"] = true
			}
		case "/addons":
			if request.Query.Get("include") != "mod" {
				return fmt.Errorf("real Registry add-on include=%q; want mod", request.Query.Get("include"))
			}
			if request.Query.Get("query") == registrySwitchStaleQuery {
				seen["target add-on search"] = true
			}
		case fmt.Sprintf("/addon/%d", registrySwitchStaleAddonID):
			if request.Query.Get("include") != "mod" {
				return fmt.Errorf("real Registry add-on detail include=%q; want mod", request.Query.Get("include"))
			}
			seen["add-on detail"] = true
		case fmt.Sprintf("/addon/%d/versions", registrySwitchStaleAddonID):
			if request.Query.Get("filter[spt_version]") != registrySwitchStaleSPT || request.Query.Get("include") != "dependencies" {
				return fmt.Errorf("real Registry versions query=%v; want SPT filter %s and dependencies", request.Query, registrySwitchStaleSPT)
			}
			seen["filtered add-on versions"] = true
		}
	}
	for _, label := range []string{"target mod search", "target add-on search", "add-on detail", "filtered add-on versions"} {
		if !seen[label] {
			return fmt.Errorf("local Forge did not observe required real Registry request %q: %+v", label, requests)
		}
	}
	return nil
}

type registrySwitchStaleForwardedActivation struct {
	input     models.ActivateLibraryInput
	workspace *models.LibraryWorkspace
	err       error
}

// This wrapper only validates owned recovery paths before activation and records
// the actual desktop-backend calls. Every command forwards unchanged to its real backend.
type registrySwitchStaleBackend struct {
	uiapp.Backend
	paths        registrySwitchStalePathSet
	mu           sync.Mutex
	activations  []registrySwitchStaleForwardedActivation
	forgeCalls   []models.ForgeDownloadVersionInput
	archiveCalls []models.InstallModArchivesInput
	activationCh chan registrySwitchStaleForwardedActivation
}

func (b *registrySwitchStaleBackend) ActivateLibrary(input models.ActivateLibraryInput) (*models.LibraryWorkspace, error) {
	err := validateRegistrySwitchStaleActivationTarget(b.paths, input.LibraryID)
	var workspace *models.LibraryWorkspace
	if err == nil {
		workspace, err = b.Backend.ActivateLibrary(input)
	}
	result := registrySwitchStaleForwardedActivation{input: input, workspace: workspace, err: err}
	b.mu.Lock()
	b.activations = append(b.activations, result)
	b.mu.Unlock()
	b.activationCh <- result
	return workspace, err
}

func (b *registrySwitchStaleBackend) ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	scoped, ok := b.Backend.(interface {
		ForgeSearchForScope(string, uint32, uint32, uint32, string, string, string, string, ...string) (*models.ForgeSearchResponse, bool, error)
	})
	if !ok {
		return nil, false, nil
	}
	return scoped.ForgeSearchForScope(query, modPage, addonPage, perPage, libraryID, sptVersion, endpoint, token, browseSPT...)
}

func (b *registrySwitchStaleBackend) ForgeDownloadVersion(input models.ForgeDownloadVersionInput) (*models.OperationAccepted, error) {
	b.mu.Lock()
	b.forgeCalls = append(b.forgeCalls, input)
	b.mu.Unlock()
	return b.Backend.ForgeDownloadVersion(input)
}

func (b *registrySwitchStaleBackend) InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	b.mu.Lock()
	b.archiveCalls = append(b.archiveCalls, input)
	b.mu.Unlock()
	return b.Backend.InstallModArchives(input)
}

func (b *registrySwitchStaleBackend) counts() (activations int, forgeDownloads, archiveInstalls int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.activations), len(b.forgeCalls), len(b.archiveCalls)
}
