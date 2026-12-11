//go:build e2e && !server

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

type registryPaginationRequest struct {
	Method, Kind, Query string
	Page, PerPage       int
	Status              int
}

type registryPaginationForgeFixture struct {
	mu                 sync.Mutex
	items              []registryPaginationItem
	requests           []registryPaginationRequest
	failures           map[string][]int
	allowEmptyPastLast bool
}

type registryPaginationSearchCall struct {
	Query              string
	ModPage, AddonPage uint32
	PerPage            uint32
	ScopeToken         string
	ScopeBound         bool
	ScopeError         string
}

type registryPaginationScopeCall struct {
	Query, LibraryID, SPTVersion, Endpoint string
}

// This decorator records the production UI's page arguments, then forwards
// every command to the real DesktopBackend without changing its result.
type registryPaginationSearchRecorder struct {
	uiapp.Backend
	mu          sync.Mutex
	calls       []registryPaginationSearchCall
	scopes      []registryPaginationScopeCall
	beforeScope func(registryPaginationSearchCall)
}

func (r *registryPaginationSearchRecorder) ForgeSearch(query string, modPage, addonPage, perPage uint32) (*models.ForgeSearchResponse, error) {
	r.mu.Lock()
	r.calls = append(r.calls, registryPaginationSearchCall{Query: query, ModPage: modPage, AddonPage: addonPage, PerPage: perPage})
	r.mu.Unlock()
	return r.Backend.ForgeSearch(query, modPage, addonPage, perPage)
}

func (r *registryPaginationSearchRecorder) RegistrySearchSnapshot() (*models.LibraryWorkspace, uint64) {
	provider, ok := r.Backend.(interface {
		RegistrySearchSnapshot() (*models.LibraryWorkspace, uint64)
	})
	if !ok {
		workspace, _ := r.Backend.GetLibraryWorkspace()
		return workspace, 0
	}
	return provider.RegistrySearchSnapshot()
}

func (r *registryPaginationSearchRecorder) ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	r.mu.Lock()
	index := len(r.calls)
	call := registryPaginationSearchCall{Query: query, ModPage: modPage, AddonPage: addonPage, PerPage: perPage, ScopeToken: token}
	r.calls = append(r.calls, call)
	r.scopes = append(r.scopes, registryPaginationScopeCall{Query: query, LibraryID: libraryID, SPTVersion: sptVersion, Endpoint: endpoint})
	beforeScope := r.beforeScope
	r.mu.Unlock()
	if beforeScope != nil {
		beforeScope(call)
	}
	scoped, ok := r.Backend.(interface {
		ForgeSearchForScope(string, uint32, uint32, uint32, string, string, string, string, ...string) (*models.ForgeSearchResponse, bool, error)
	})
	if !ok {
		return nil, false, nil
	}
	response, bound, err := scoped.ForgeSearchForScope(query, modPage, addonPage, perPage, libraryID, sptVersion, endpoint, token, browseSPT...)
	r.mu.Lock()
	r.calls[index].ScopeBound = bound
	if err != nil {
		var coded *models.Error
		if errors.As(err, &coded) && coded.Code == "RegistrySearchScopeChanged" {
			r.calls[index].ScopeError = coded.Code
		} else {
			r.calls[index].ScopeError = err.Error()
		}
	}
	r.mu.Unlock()
	return response, bound, err
}

func (r *registryPaginationSearchRecorder) RefreshForgeSearchForScope(query string, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	refresher, ok := r.Backend.(uiapp.RegistryScopeRefresher)
	if !ok {
		return nil, false, nil
	}
	return refresher.RefreshForgeSearchForScope(query, perPage, libraryID, sptVersion, endpoint, token, browseSPT...)
}

func (r *registryPaginationSearchRecorder) snapshot() []registryPaginationSearchCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]registryPaginationSearchCall(nil), r.calls...)
}

func (r *registryPaginationSearchRecorder) scopeSnapshot() []registryPaginationScopeCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]registryPaginationScopeCall(nil), r.scopes...)
}

func (r *registryPaginationSearchRecorder) setBeforeScope(hook func(registryPaginationSearchCall)) {
	r.mu.Lock()
	r.beforeScope = hook
	r.mu.Unlock()
}

type registryPaginationWireRecord struct {
	ID   uint32 `json:"id"`
	GUID string `json:"guid"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type registryPaginationWireMeta struct {
	CurrentPage int `json:"current_page"`
	LastPage    int `json:"last_page"`
	PerPage     int `json:"per_page"`
	Total       int `json:"total"`
}

type registryPaginationWirePage struct {
	Data []registryPaginationWireRecord `json:"data"`
	Meta registryPaginationWireMeta     `json:"meta"`
}

func newRegistryPaginationForgeServer(items []registryPaginationItem) (*httptest.Server, *registryPaginationForgeFixture) {
	fixture := &registryPaginationForgeFixture{items: items}
	return httptest.NewServer(http.HandlerFunc(fixture.serveHTTP)), fixture
}

func (f *registryPaginationForgeFixture) failNext(kind string, page, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failures == nil {
		f.failures = make(map[string][]int)
	}
	key := fmt.Sprintf("%s:%d", kind, page)
	f.failures[key] = append(f.failures[key], status)
}

func (f *registryPaginationForgeFixture) replaceItems(items []registryPaginationItem) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = items
}

// The fixture replaces item slices rather than modifying them in place.
func (f *registryPaginationForgeFixture) currentItems() []registryPaginationItem {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.items
}

func (f *registryPaginationForgeFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/mod/") {
		f.serveModResource(w, r)
		return
	}
	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	perPage, _ := strconv.Atoi(query.Get("per_page"))
	kind := ""
	items := []registryPaginationItem{}
	status := http.StatusOK
	switch r.URL.Path {
	case "/mods":
		kind = "mod"
		for _, item := range f.currentItems() {
			if item.Kind == models.ForgeKindMod {
				items = append(items, item)
			}
		}
		if query.Get("filter[spt_version]") != registryPaginationSPT {
			status = http.StatusBadRequest
		}
	case "/addons":
		kind = "addon"
		for _, item := range f.currentItems() {
			if item.Kind == models.ForgeKindAddon {
				items = append(items, item)
			}
		}
		if query.Get("include") != "mod" {
			status = http.StatusBadRequest
		}
	default:
		status = http.StatusNotFound
	}
	if r.Method != http.MethodGet || page < 1 || perPage != registryPaginationPerPage {
		status = http.StatusBadRequest
	}
	searchQuery := query.Get("query")
	if searchQuery != "" && searchQuery != registryPaginationQuery {
		status = http.StatusBadRequest
	}
	if searchQuery == "" {
		items = nil
	}
	last := max(1, (len(items)+registryPaginationPerPage-1)/registryPaginationPerPage)
	if status == http.StatusOK && page > last && !f.allowEmptyPastLast {
		status = http.StatusNotFound
	}
	pageItems := []registryPaginationWireRecord{}
	start := (page - 1) * registryPaginationPerPage
	if status == http.StatusOK && start < len(items) {
		end := min(start+registryPaginationPerPage, len(items))
		for _, item := range items[start:end] {
			pageItems = append(pageItems, registryPaginationWireRecord{ID: item.ID, GUID: item.GUID, Name: item.Name, Slug: item.Slug})
		}
	}
	request := registryPaginationRequest{Method: r.Method, Kind: kind, Query: searchQuery, Page: page, PerPage: perPage, Status: status}
	f.mu.Lock()
	key := fmt.Sprintf("%s:%d", kind, page)
	if status == http.StatusOK && len(f.failures[key]) > 0 {
		status = f.failures[key][0]
		f.failures[key] = f.failures[key][1:]
		request.Status = status
	}
	f.requests = append(f.requests, request)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if status != http.StatusOK {
		_, _ = fmt.Fprint(w, `{"error":"unexpected Registry pagination request"}`)
		return
	}
	response := registryPaginationWirePage{
		Data: pageItems,
		Meta: registryPaginationWireMeta{CurrentPage: page, LastPage: last, PerPage: registryPaginationPerPage, Total: len(items)},
	}
	_ = json.NewEncoder(w).Encode(response)
}

func (f *registryPaginationForgeFixture) serveModResource(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	var id uint64
	var parseErr error
	if len(parts) < 2 {
		parseErr = fmt.Errorf("missing mod ID")
	} else {
		id, parseErr = strconv.ParseUint(parts[1], 10, 32)
	}
	kind, status, body := "mod-detail", http.StatusOK, ""
	var item *registryPaginationItem
	items := f.currentItems()
	for i := range items {
		if items[i].Kind == models.ForgeKindMod && uint64(items[i].ID) == id {
			item = &items[i]
			break
		}
	}
	switch {
	case parseErr != nil || item == nil || r.Method != http.MethodGet:
		status = http.StatusNotFound
	case len(parts) == 2:
		body = fmt.Sprintf(`{"data":{"id":%d,"guid":%q,"name":%q,"slug":%q,"description":%q}}`, item.ID, item.GUID, item.Name, item.Slug, "Registry pagination detail fixture")
	case len(parts) == 3 && parts[2] == "versions":
		kind = "mod-versions"
		if r.URL.Query().Get("filter[spt_version]") != registryPaginationSPT || r.URL.Query().Get("include") != "dependencies" {
			status = http.StatusBadRequest
		} else {
			body = `{"data":[],"meta":{"current_page":1,"last_page":1}}`
		}
	default:
		status = http.StatusNotFound
	}
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	f.mu.Lock()
	f.requests = append(f.requests, registryPaginationRequest{
		Method: r.Method, Kind: kind, Query: r.URL.Query().Get("query"),
		Page: 1, PerPage: perPage, Status: status,
	})
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if status != http.StatusOK {
		_, _ = fmt.Fprint(w, `{"error":"unexpected Registry pagination detail request"}`)
		return
	}
	_, _ = fmt.Fprint(w, body)
}

func (f *registryPaginationForgeFixture) snapshot() []registryPaginationRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]registryPaginationRequest(nil), f.requests...)
}

type registryPaginationItem struct {
	Kind models.ForgeKind
	ID   uint32
	Name string
	GUID string
	Slug string
}

func registryPaginationItems(modCount int) []registryPaginationItem {
	items := make([]registryPaginationItem, 0, modCount+registryPaginationAddonCount)
	for i := 1; i <= modCount; i++ {
		nameNumber := modCount + 1 - i
		items = append(items, registryPaginationItem{
			Kind: models.ForgeKindMod, ID: 936000 + uint32(i),
			Name: fmt.Sprintf("%s Mod %02d", registryPaginationPrefix, nameNumber),
			GUID: fmt.Sprintf("registry-pagination-mod-%02d-guid", i),
			Slug: fmt.Sprintf("registry-pagination-mod-%02d", i),
		})
	}
	items = append(items, registryPaginationItem{
		Kind: models.ForgeKindAddon, ID: 937001,
		Name: registryPaginationPrefix + " Add-on 01", GUID: "registry-pagination-addon-01-guid", Slug: "registry-pagination-addon-01",
	})
	return items
}

func registryPaginationAlternateItems() []registryPaginationItem {
	items := make([]registryPaginationItem, 0, 43)
	for i := 1; i <= 2; i++ {
		items = append(items, registryPaginationItem{
			Kind: models.ForgeKindMod, ID: 938000 + uint32(i),
			Name: fmt.Sprintf("%s Alternate Mod %02d", registryPaginationPrefix, i),
			GUID: fmt.Sprintf("registry-pagination-alternate-mod-%02d-guid", i),
			Slug: fmt.Sprintf("registry-pagination-alternate-mod-%02d", i),
		})
	}
	for i := 1; i <= 41; i++ {
		items = append(items, registryPaginationItem{
			Kind: models.ForgeKindAddon, ID: 939000 + uint32(i),
			Name: fmt.Sprintf("%s Alternate Add-on %02d", registryPaginationPrefix, i),
			GUID: fmt.Sprintf("registry-pagination-alternate-addon-%02d-guid", i),
			Slug: fmt.Sprintf("registry-pagination-alternate-addon-%02d", i),
		})
	}
	return items
}

func registryPaginationItemCount(items []registryPaginationItem, kind models.ForgeKind) int {
	count := 0
	for _, item := range items {
		if item.Kind == kind {
			count++
		}
	}
	return count
}

func registryPaginationItemsForPage(items []registryPaginationItem, page int) []registryPaginationItem {
	result := registryPaginationItemsForKindPage(items, models.ForgeKindMod, page)
	result = append(result, registryPaginationItemsForKindPage(items, models.ForgeKindAddon, page)...)
	return result
}

func registryPaginationItemsForKindPage(items []registryPaginationItem, kind models.ForgeKind, page int) []registryPaginationItem {
	kindItems := make([]registryPaginationItem, 0)
	for _, item := range items {
		if item.Kind == kind {
			kindItems = append(kindItems, item)
		}
	}
	start := (page - 1) * registryPaginationPerPage
	if start < 0 || start >= len(kindItems) {
		return nil
	}
	end := min(start+registryPaginationPerPage, len(kindItems))
	return kindItems[start:end]
}

func registryPaginationVisibleResponseItems(response *models.ForgeSearchResponse, page int) []models.ForgeSearchItem {
	if response == nil {
		return nil
	}
	items := make([]models.ForgeSearchItem, 0, len(response.Mods.Items)+len(response.Addons.Items))
	if page <= int(lastPage(response.Mods.Pagination.LastPage)) {
		items = append(items, response.Mods.Items...)
	}
	if page <= int(lastPage(response.Addons.Pagination.LastPage)) {
		items = append(items, response.Addons.Items...)
	}
	return items
}

func registryPaginationModelIdentity(item models.ForgeSearchItem) string {
	return fmt.Sprintf("%s:%d:%s", item.Kind, item.ID, item.Name)
}

func registryPaginationFixtureIdentity(item registryPaginationItem) string {
	return fmt.Sprintf("%s:%d:%s", item.Kind, item.ID, item.Name)
}

func lastPage(value *uint32) uint32 {
	if value == nil {
		return 0
	}
	return *value
}
