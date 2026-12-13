package screens

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

type registrySearchScope struct {
	query, libraryID, sptVersion, endpoint, browseVersion string
}

var errRegistryScopeBindingUnavailable = errors.New("registry.scope.binding.unavailable")

// A false bound result means this backend cannot safely admit the search.
type registryScopedSearchBackend interface {
	ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error)
}

type registrySearchSnapshotProvider interface {
	RegistrySearchSnapshot() (*models.LibraryWorkspace, uint64)
}

func registryWorkspaceSnapshot(backend uiapp.Backend) (*models.LibraryWorkspace, uint64, bool, error) {
	if snapshot, ok := backend.(registrySearchSnapshotProvider); ok {
		workspace, generation := snapshot.RegistrySearchSnapshot()
		return workspace, generation, true, nil
	}
	workspace, err := backend.GetLibraryWorkspace()
	return workspace, 0, false, err
}

func registrySearchScopeFor(query string, workspace *models.LibraryWorkspace) (registrySearchScope, bool) {
	if workspace == nil || workspace.ActiveLibraryID == nil {
		return registrySearchScope{}, false
	}
	return registrySearchScope{
		query:      strings.TrimSpace(query),
		libraryID:  *workspace.ActiveLibraryID,
		sptVersion: strings.TrimSpace(activeSPTVersion(workspace)),
		endpoint:   strings.TrimSpace(workspace.Settings.ForgeEndpoint),
	}, true
}

func (s *RegistryState) registrySearchScopeFor(query string, workspace *models.LibraryWorkspace) (registrySearchScope, bool) {
	scope, known := registrySearchScopeFor(query, workspace)
	if known && scope.endpoint == s.sptFilter.endpoint && s.sptFilter.selection != "" {
		scope.browseVersion = s.sptFilter.selection
	}
	return scope, known
}

func knownRegistryLastPage(lastPage *uint32) (uint32, bool) {
	if lastPage == nil || *lastPage == 0 {
		return 0, false
	}
	return *lastPage, true
}

func clampKnownLastPage(page uint32, lastPage *uint32) uint32 {
	if last, known := knownRegistryLastPage(lastPage); known {
		return min(page, last)
	}
	return page
}

func registryCategoryHasPage(page, requestedPage uint32, lastPage *uint32) bool {
	if page != requestedPage {
		return false
	}
	if last, known := knownRegistryLastPage(lastPage); known {
		return page <= last
	}
	return true
}

func registryCategoryResponseMatchesPage(requestedPage uint32, currentPage *uint32) bool {
	return currentPage == nil || *currentPage == 0 || *currentPage == requestedPage
}

func registryExpandedCategoryPage(page, requestedPage uint32, result models.ForgeSearchPage) uint32 {
	if requestedPage >= page {
		return requestedPage
	}
	if last, known := knownRegistryLastPage(result.Pagination.LastPage); known && last > requestedPage {
		return min(page, last)
	}
	return requestedPage
}

func registryPageNotFound(err error) bool {
	if err == nil {
		return false
	}
	var coded *models.Error
	if errors.As(err, &coded) && coded.Code == models.IOError {
		if message, ok := coded.Data.(string); ok && message == "Forge returned HTTP 404" {
			return true
		}
	}
	return strings.Contains(err.Error(), "Forge returned HTTP 404")
}

func registryPagesAfterPageShrink(page, requestedModPage, requestedAddonPage uint32, response *models.ForgeSearchResponse) (uint32, uint32, uint32, bool) {
	if response == nil {
		return page, requestedModPage, requestedAddonPage, false
	}
	modLast, modKnown := knownRegistryLastPage(response.Mods.Pagination.LastPage)
	addonLast, addonKnown := knownRegistryLastPage(response.Addons.Pagination.LastPage)
	if !modKnown || !addonKnown {
		return page, requestedModPage, requestedAddonPage, false
	}
	sharedPage := min(page, max(modLast, addonLast))
	modPage := min(sharedPage, modLast)
	addonPage := min(sharedPage, addonLast)
	recovered := sharedPage < page || modPage < requestedModPage || addonPage < requestedAddonPage
	return sharedPage, modPage, addonPage, recovered
}

func registryResultsLastPage(results *models.ForgeSearchResponse) (uint32, bool) {
	if results == nil {
		return 1, true
	}
	modLast, modKnown := knownRegistryLastPage(results.Mods.Pagination.LastPage)
	addonLast, addonKnown := knownRegistryLastPage(results.Addons.Pagination.LastPage)
	if !modKnown || !addonKnown {
		return 0, false
	}
	return max(modLast, addonLast), true
}

func (s *RegistryState) ScheduleSearch(query string, now time.Time) {
	if query != s.debounceQuery {
		s.searchGeneration++
		s.Loading = false
		s.Page = 1
		s.Error = ""
		s.Offline = false
		s.retryOperation = registryRetryNone
	}
	s.debounceQuery = query
	s.debounceDeadline = now.Add(300 * time.Millisecond)
}

func (s *RegistryState) clearSearchResults() {
	s.Results = nil
	s.scroll.results = nil
	s.resultsScopeKnown = false
	s.resultsScopeGenerationKnown = false
	s.resultsScopeToken = ""
	s.resultsPageKnown = false
}

func (s *RegistryState) hasCurrentPaginationBounds() bool {
	if s.Results == nil || s.resultsScopeToken == "" || s.Results.ScopeToken != s.resultsScopeToken ||
		!s.resultsScopeKnown || !s.observedSearchScopeKnown || s.resultsScope != s.observedSearchScope ||
		s.resultsScopeGenerationKnown != s.observedScopeGenerationKnown {
		return false
	}
	return !s.resultsScopeGenerationKnown || s.resultsScopeGeneration == s.observedScopeGeneration
}

func (s *RegistryState) hasCurrentResultsPage() bool {
	return s.hasCurrentPaginationBounds() && strings.TrimSpace(s.Query) == s.resultsScope.query &&
		(!s.resultsPageKnown || s.resultsPage == uint32(max(s.Page, 1)))
}

func (s *RegistryState) observeSearchScope(scope registrySearchScope, known bool, scopeGeneration uint64, scopeGenerationKnown bool) bool {
	if !s.searchScopeInitialized {
		s.observedSearchScope = scope
		s.observedSearchScopeKnown = known
		s.observedScopeGeneration = scopeGeneration
		s.observedScopeGenerationKnown = scopeGenerationKnown
		s.searchScopeInitialized = true
		if s.resultsScopeKnown && (!known || s.resultsScope != scope ||
			s.resultsScopeGenerationKnown != scopeGenerationKnown ||
			scopeGenerationKnown && s.resultsScopeGeneration != scopeGeneration) {
			s.resetSearchForScopeChange(false)
			return true
		}
		return false
	}
	if s.observedSearchScopeKnown == known && (!known || s.observedSearchScope == scope) &&
		s.observedScopeGenerationKnown == scopeGenerationKnown &&
		(!scopeGenerationKnown || s.observedScopeGeneration == scopeGeneration) {
		return false
	}
	previous := s.observedSearchScope
	previous.query = scope.query
	queryOnly := known && s.observedSearchScopeKnown && previous == scope &&
		s.observedScopeGenerationKnown == scopeGenerationKnown &&
		(!scopeGenerationKnown || s.observedScopeGeneration == scopeGeneration)
	s.observedSearchScope = scope
	s.observedSearchScopeKnown = known
	s.observedScopeGeneration = scopeGeneration
	s.observedScopeGenerationKnown = scopeGenerationKnown
	// A new query can show previous results, but cannot reuse their page token.
	s.resetSearchForScopeChange(queryOnly)
	return true
}

func (s *RegistryState) resetSearchForScopeChange(keepResults bool) {
	s.searchGeneration++
	s.Page = 1
	s.Loading = false
	if !keepResults {
		s.clearSearchResults()
	}
	s.clearInspector()
	s.Error = ""
	s.Offline = false
	s.retryOperation = registryRetryNone
}

func (s *RegistryState) searchQuery() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Query
}

// SetQuery updates the search text from callers outside RegistryView.
func (s *RegistryState) SetQuery(query string) {
	s.change(func() { s.setQueryLocked(query) })
}

func (s *RegistryState) setQueryLocked(query string) {
	s.Query = query
	if query != s.debounceQuery {
		s.ScheduleSearch(query, time.Now())
	}
}

// SubmitSearch retries only the current search, never a failed install or detail load.
func (s *RegistryState) SubmitSearch(query string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setQueryLocked(query)
	if s.Loading || (s.debounceDeadline.IsZero() && s.retryOperation != registryRetrySearch) ||
		(!s.RateLimitedUntil.IsZero() && time.Now().Before(s.RateLimitedUntil)) {
		return
	}
	s.debounceDeadline = time.Time{}
	s.search()
	s.Refresh()
}

func (s *RegistryState) SearchDue(now time.Time) bool {
	if s.debounceDeadline.IsZero() || now.Before(s.debounceDeadline) {
		return false
	}
	s.debounceDeadline = time.Time{}
	return true
}

func (s *RegistryState) search() {
	if s.Backend == nil {
		s.Loading = false
		s.Error = registryServiceUnavailable
		s.retryOperation = registryRetrySearch
		return
	}
	query, backend := strings.TrimSpace(s.Query), s.Backend
	workspace, scopeGeneration, scopeGenerationKnown, workspaceErr := registryWorkspaceSnapshot(backend)
	if workspaceErr != nil {
		s.Loading = false
		s.Error = workspaceErr.Error()
		s.retryOperation = registryRetrySearch
		return
	}
	scope, scopeKnown := s.registrySearchScopeFor(query, workspace)
	s.observeSearchScope(scope, scopeKnown, scopeGeneration, scopeGenerationKnown)
	if !scopeKnown {
		s.Loading = false
		return
	}
	page := uint32(max(s.Page, 1))
	resultPage := page
	modPage, addonPage := page, page
	scopeToken := workspace.RegistryScopeToken
	if s.hasCurrentPaginationBounds() && s.resultsScope == scope &&
		s.resultsScopeGenerationKnown == scopeGenerationKnown &&
		(!scopeGenerationKnown || s.resultsScopeGeneration == scopeGeneration) {
		scopeToken = s.resultsScopeToken
		modPage = clampKnownLastPage(page, s.Results.Mods.Pagination.LastPage)
		addonPage = clampKnownLastPage(page, s.Results.Addons.Pagination.LastPage)
	}
	s.Loading = true
	s.Error = ""
	s.Offline = false
	s.retryOperation = registryRetryNone
	s.searchGeneration++
	generation := s.searchGeneration

	browseSPT := []string(nil)
	if scope.browseVersion != "" {
		browseSPT = []string{registryBrowseVersion(scope.browseVersion, scope.sptVersion)}
	}
	done := s.beginAsyncWork()
	go func() {
		defer done()
		var response *models.ForgeSearchResponse
		var err error
		scoped, hasScoped := backend.(registryScopedSearchBackend)
		scopeBound := false
		searchScoped := func(requestModPage, requestAddonPage uint32, requestToken string) (*models.ForgeSearchResponse, bool, error) {
			result, bound, searchErr := scoped.ForgeSearchForScope(
				query, requestModPage, requestAddonPage, 20,
				scope.libraryID, scope.sptVersion, scope.endpoint, requestToken, browseSPT...,
			)
			if searchErr == nil && bound && (result == nil || result.ScopeToken == "") {
				searchErr = errRegistryScopeBindingUnavailable
			}
			return result, bound, searchErr
		}
		if hasScoped {
			response, scopeBound, err = searchScoped(modPage, addonPage, scopeToken)
			if !scopeBound && err == nil {
				err = errRegistryScopeBindingUnavailable
			}
		} else {
			err = errRegistryScopeBindingUnavailable
		}
		if refresher, ok := backend.(uiapp.RegistryScopeRefresher); ok && err != nil && scopeBound && page > 1 && registryPageNotFound(err) {
			probe, probeBound, probeErr := refresher.RefreshForgeSearchForScope(
				query, 20, scope.libraryID, scope.sptVersion, scope.endpoint, scopeToken, browseSPT...,
			)
			if probeErr != nil {
				// A failed refresh cannot confirm a shrink. Keep its real error.
				err = probeErr
			} else if probeBound && probe != nil && probe.ScopeToken != "" {
				if recoveredPage, recoveredModPage, recoveredAddonPage, recovered := registryPagesAfterPageShrink(page, modPage, addonPage, probe); recovered {
					resultPage = recoveredPage
					modPage, addonPage = recoveredModPage, recoveredAddonPage
					if modPage == 1 && addonPage == 1 {
						response, err = probe, nil
					} else {
						response, scopeBound, err = searchScoped(modPage, addonPage, probe.ScopeToken)
						if !scopeBound && err == nil {
							err = errRegistryScopeBindingUnavailable
						}
					}
				}
			}
		}
		if err == nil && scopeBound && response != nil && response.ScopeTokenStale {
			// The server refreshed page 1 because the old token could not prove
			// the cached category bounds. Use those fresh bounds to re-plan the
			// requested shared page before displaying or retrying it.
			scopeToken = response.ScopeToken
			modPage = clampKnownLastPage(page, response.Mods.Pagination.LastPage)
			addonPage = clampKnownLastPage(page, response.Addons.Pagination.LastPage)
			if modLast, modKnown := knownRegistryLastPage(response.Mods.Pagination.LastPage); modKnown {
				if addonLast, addonKnown := knownRegistryLastPage(response.Addons.Pagination.LastPage); addonKnown {
					resultPage = min(page, max(modLast, addonLast))
					modPage = min(resultPage, modLast)
					addonPage = min(resultPage, addonLast)
				}
			}
			if page > 1 && (modPage > 1 || addonPage > 1) {
				response, scopeBound, err = searchScoped(modPage, addonPage, scopeToken)
				if !scopeBound && err == nil {
					err = errRegistryScopeBindingUnavailable
				}
				if err == nil && response != nil {
					scopeToken = response.ScopeToken
				}
			}
			if response != nil && response.ScopeTokenStale {
				resultPage = 1
				modPage, addonPage = 1, 1
			}
		}
		if err == nil && scopeBound && response != nil {
			scopeToken = response.ScopeToken
			requestedModPage := registryExpandedCategoryPage(resultPage, modPage, response.Mods)
			requestedAddonPage := registryExpandedCategoryPage(resultPage, addonPage, response.Addons)
			if resultPage == page && (requestedModPage != modPage || requestedAddonPage != addonPage) {
				modPage, addonPage = requestedModPage, requestedAddonPage
				response, scopeBound, err = searchScoped(modPage, addonPage, scopeToken)
				if !scopeBound && err == nil {
					err = errRegistryScopeBindingUnavailable
				}
				if err == nil && response != nil {
					scopeToken = response.ScopeToken
				}
			}
		}
		if err == nil && scopeBound && response != nil && response.ScopeTokenStale {
			resultPage = 1
			modPage, addonPage = 1, 1
		}
		currentWorkspace, currentScopeGeneration, currentScopeGenerationKnown, scopeErr := registryWorkspaceSnapshot(backend)
		s.mu.Lock()
		currentScope, currentScopeKnown := s.registrySearchScopeFor(query, currentWorkspace)
		defer s.mu.Unlock()
		if s.searchGeneration != generation || strings.TrimSpace(s.Query) != query || uint32(max(s.Page, 1)) != page {
			return
		}
		if scopeErr != nil {
			s.Loading = false
			s.Error = scopeErr.Error()
			s.retryOperation = registryRetrySearch
			s.Refresh()
			return
		}
		if currentScopeKnown != scopeKnown || (scopeKnown && currentScope != scope) ||
			currentScopeGenerationKnown != scopeGenerationKnown ||
			scopeGenerationKnown && currentScopeGeneration != scopeGeneration {
			s.Loading = false
			s.observeSearchScope(currentScope, currentScopeKnown, currentScopeGeneration, currentScopeGenerationKnown)
			s.Refresh()
			return
		}
		s.Loading = false
		if err != nil {
			s.Error = err.Error()
			s.retryOperation = registryRetrySearch
			lower := strings.ToLower(err.Error())
			s.Offline = strings.Contains(lower, "offline") || strings.Contains(lower, "network") || strings.Contains(lower, "connection")
			if strings.Contains(lower, "429") || strings.Contains(lower, "rate limit") {
				s.RateLimitedUntil = time.Now().Add(time.Minute)
			}
		} else {
			// Keep the old rows stationary while loading. Only move to the top
			// once a different page or a new query's different rows arrive.
			if s.resultsPage != resultPage || (s.resultsScope.query != scope.query && !sameRegistryRows(s.Results, response)) {
				s.scroll.results = nil
			}
			s.Page = int(resultPage)
			s.Results, s.Error = response, ""
			s.Offline = false
			s.retryOperation = registryRetryNone
			s.resultsScope, s.resultsScopeKnown = scope, scopeKnown
			s.resultsScopeGeneration, s.resultsScopeGenerationKnown = scopeGeneration, scopeGenerationKnown
			s.resultsScopeToken = response.ScopeToken
			s.resultsPage, s.resultsModPage, s.resultsAddonPage = resultPage, modPage, addonPage
			s.resultsPageKnown = true
		}
		s.Refresh()
	}()
}

func sameRegistryRows(a, b *models.ForgeSearchResponse) bool {
	same := func(x, y models.ForgeSearchItem) bool { return x.Kind == y.Kind && x.ID == y.ID && x.GUID == y.GUID }
	return a != nil && b != nil && slices.EqualFunc(a.Mods.Items, b.Mods.Items, same) &&
		slices.EqualFunc(a.Addons.Items, b.Addons.Items, same)
}

func renderResults(s *RegistryState) {
	t := s.Theme
	page := uint32(max(s.Page, 1))
	busy := s.Loading || !s.debounceDeadline.IsZero()
	current := s.hasCurrentResultsPage()
	query := s.Query
	if !current {
		uiapp.JourneyTraceClear("registry.results")
		if s.Results == nil || !s.resultsPageKnown || !busy {
			return
		}
		page = s.resultsPage
		query = s.resultsScope.query
	}
	mods, addons := s.Results.Mods, s.Results.Addons
	modRequestPage, addonRequestPage := s.resultsModPage, s.resultsAddonPage
	if !s.resultsPageKnown {
		modRequestPage, addonRequestPage = page, page
	}
	items := make([]models.ForgeSearchItem, 0, len(mods.Items)+len(addons.Items))
	if registryCategoryHasPage(page, modRequestPage, mods.Pagination.LastPage) && registryCategoryResponseMatchesPage(modRequestPage, mods.Pagination.CurrentPage) {
		items = append(items, mods.Items...)
	}
	if registryCategoryHasPage(page, addonRequestPage, addons.Pagination.LastPage) && registryCategoryResponseMatchesPage(addonRequestPage, addons.Pagination.CurrentPage) {
		items = append(items, addons.Items...)
	}
	seen := map[string]bool{}
	unique := items[:0]
	for _, item := range items {
		key := fmt.Sprintf("%s:%d", item.Kind, item.ID)
		if !seen[key] {
			seen[key] = true
			unique = append(unique, item)
		}
	}
	items = unique
	if s.Kind == "Mods" {
		items = slices.DeleteFunc(items, func(item models.ForgeSearchItem) bool { return item.Kind != models.ForgeKindMod })
	}
	if s.Kind == "Add-ons" {
		items = slices.DeleteFunc(items, func(item models.ForgeSearchItem) bool { return item.Kind != models.ForgeKindAddon })
	}
	if s.Sort == "Name" {
		sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name) })
	}
	if current {
		uiapp.JourneyTrace("registry.results", map[string]any{"kind": s.Kind, "page": page, "count": len(items)})
	}
	if len(items) == 0 {
		version := ""
		if s.Kind == "Mods" {
			version = registryBrowseVersion(s.resultsScope.browseVersion, s.Results.SPTVersion)
		}
		copy := logic.ResolveRegistryNoResults(query, version)
		var message string
		hasQuery := strings.TrimSpace(copy.Query) != ""
		switch {
		case copy.Kind == "known-spt" && hasQuery:
			message = locales.RegistryEmptyNoResults(copy.Query, copy.SPTVersion)
		case copy.Kind == "known-spt":
			message = locales.RegistryEmptyNoResultsSimple(copy.SPTVersion)
		case hasQuery:
			message = locales.RegistryEmptyNoResultsUnknownSpt(copy.Query)
		default:
			message = locales.RegistryEmptyNoResultsBlankUnknownSpt()
		}
		uiapp.MKEmptyState(t, locales.RegistryEmptyResultsTitle(), message)
	} else {
		// Keep old cards readable but prevent a detail request from interrupting the search.
		ui.Column().Style(style.Width(style.Fill), style.MinWidth(0)).Disabled(busy).DimDisabled(false).Children(func() {
			renderRegistryItems(s, items)
		})
	}
}
