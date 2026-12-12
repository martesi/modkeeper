package screens

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

var registryCompassIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="m15.5 8.5-2.2 4.8-4.8 2.2 2.2-4.8 4.8-2.2Z"/></svg>`))
var registryErrorIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><path d="M12 8v4m0 4h.01"/></svg>`))

const registryServiceUnavailable = "registry.service.unavailable"

var registryHTTPStatus = regexp.MustCompile(`\bHTTP [1-5][0-9]{2}\b`)

type registryRetryOperation uint8

const (
	registryRetryNone registryRetryOperation = iota
	registryRetrySearch
	registryRetryDetail
)

func registryErrorDetail(message string) string {
	switch message {
	case registryServiceUnavailable:
		return locales.RegistryStatusServiceUnavailable()
	case errRegistryScopeBindingUnavailable.Error():
		return locales.RegistryStatusScopeBindingUnavailable()
	default:
		return message
	}
}

func registrySearchErrorDescription(message string) string {
	if status := registryHTTPStatus.FindString(message); status != "" {
		return locales.RegistryStatusSearchHTTP(status)
	}
	return locales.RegistryStatusSearchFailure(registryErrorDetail(message))
}

type RegistryState struct {
	Backend                                               uiapp.Backend
	Theme                                                 uiapp.Theme
	Query                                                 string
	Kind, Sort, View                                      string
	Page                                                  int
	Results                                               *models.ForgeSearchResponse
	Detail                                                *models.ForgeDetail
	Versions                                              *models.ForgeVersionsPage
	Error, PendingLibraryID                               string
	Loading, CompatibleOnly, ConfirmIncompatible, Offline bool
	SelectedVersion                                       *models.ForgeVersion
	SelectedItem                                          *models.ForgeSearchItem
	MatchLocalModID                                       string
	BusyLibraryIDs                                        map[string]bool
	RateLimitedUntil, debounceDeadline                    time.Time
	debounceQuery                                         string
	sortOpen                                              bool
	sptFilter                                             registrySPTFilter
	ShellLayout                                           bool
	TitlebarSearch                                        bool
	OnInstall                                             func(string, models.ForgeVersion)
	OnManageLibraries                                     func()
	matchCompletionHookForTesting                         func(error)
	asyncMu                                               sync.Mutex
	asyncCount                                            int
	asyncIdle                                             chan struct{}
	mu                                                    sync.Mutex
	openGeneration                                        uint64
	searchGeneration                                      uint64
	observedSearchScope                                   registrySearchScope
	observedSearchScopeKnown                              bool
	observedScopeGeneration                               uint64
	observedScopeGenerationKnown                          bool
	searchScopeInitialized                                bool
	resultsScope                                          registrySearchScope
	resultsScopeKnown                                     bool
	resultsScopeGeneration                                uint64
	resultsScopeGenerationKnown                           bool
	resultsScopeToken                                     string
	resultsPage, resultsModPage, resultsAddonPage         uint32
	resultsPageKnown                                      bool
	retryOperation                                        registryRetryOperation
}

func (s *RegistryState) ConfirmInstall(c *ui.Context, workspace *models.LibraryWorkspace) {
	if s.ConfirmIncompatible && s.SelectedVersion != nil {
		if workspace != nil && workspace.ActiveLibraryID != nil && *workspace.ActiveLibraryID == s.PendingLibraryID {
			if s.OnInstall != nil {
				install := s.OnInstall
				library, version := s.PendingLibraryID, *s.SelectedVersion
				done := s.beginAsyncWork()
				go func() {
					defer done()
					install(library, version)
					c.Invalidate()
				}()
			} else {
				s.install(c, *s.SelectedVersion, workspace)
			}
		}
	}
	s.ConfirmIncompatible = false
	s.SelectedVersion = nil
}
func RegistryView(c *ui.Context, s *RegistryState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.View != "list" && (s.ShellLayout || s.View != "") {
		s.View = "grid"
	}
	t := s.Theme
	if t.FontBody == 0 {
		t = uiapp.Light()
	}
	gap := t.SpaceUnit * 2
	if s.ShellLayout {
		gap = t.SpaceUnit * 4
	}
	root := ui.Column(c).FillWidth().FillHeight().Grow(1).Gap(gap)
	root.Children(func() {
		inspectorRendered, retryRendered, resultsRendered := false, false, false
		defer func() {
			if !retryRendered {
				uiapp.JourneyTraceClear("registry.retry-search")
			}
			if !resultsRendered {
				uiapp.JourneyTraceClear("registry.results")
			}
			if !inspectorRendered || s.Detail == nil {
				uiapp.JourneyTraceClear("registry.detail-close")
			}
		}()
		s.refreshBusyLibraryIDs()
		if s.Query != s.debounceQuery {
			s.ScheduleSearch(s.Query, time.Now())
		}
		var workspace *models.LibraryWorkspace
		var workspaceErr error
		var scopeGeneration uint64
		scopeGenerationKnown := false
		if s.Backend != nil {
			workspace, scopeGeneration, scopeGenerationKnown, workspaceErr = registryWorkspaceSnapshot(s.Backend)
		}
		scope, scopeKnown := s.registrySearchScopeFor(s.Query, workspace)
		scopeChanged := s.observeSearchScope(scope, scopeKnown, scopeGeneration, scopeGenerationKnown)
		if workspaceErr != nil {
			s.Error = workspaceErr.Error()
		}
		if workspace == nil || workspace.ActiveLibraryID == nil {
			empty := ui.Column(c).FillWidth().FillHeight().Grow(1).Gap(t.SpaceUnit * 3).AlignItems(ui.Center).Justify(ui.Center)
			empty.Children(func() {
				ui.Icon(c, registryCompassIcon).Size(40, 40).TextColor(ui.Color{R: uint8(t.MutedForeground >> 24), G: uint8(t.MutedForeground >> 16), B: uint8(t.MutedForeground >> 8), A: uint8(t.MutedForeground)}).Label(locales.RegistryA11yCompass())
				ui.Text(c, locales.RegistryEmptyNoLibraryTitle()).FontSize(t.FontBody + 3).Bold().TextColor(ui.Color{R: uint8(t.Foreground >> 24), G: uint8(t.Foreground >> 16), B: uint8(t.Foreground >> 8), A: uint8(t.Foreground)})
				ui.Text(c, locales.RegistryEmptyNoLibraryDescription()).FontSize(t.FontBody).TextColor(ui.Color{R: uint8(t.MutedForeground >> 24), G: uint8(t.MutedForeground >> 16), B: uint8(t.MutedForeground >> 8), A: uint8(t.MutedForeground)})
				b := uiapp.MKPrimaryButton(c, t, "Manage Libraries", uiapp.MKButtonOptions{}).Padding(6, 8)
				if b.Clicked() && s.OnManageLibraries != nil {
					s.OnManageLibraries()
				}
			})
			return
		}
		searched := false
		if !s.debounceDeadline.IsZero() {
			if s.SearchDue(time.Now()) {
				s.Page = 1
				s.search(c)
				searched = true
			} else {
				c.After(time.Until(s.debounceDeadline))
			}
		}
		if scopeChanged && !searched && s.debounceDeadline.IsZero() {
			s.search(c)
			searched = true
		}
		if s.Results == nil && !s.Loading && s.Error == "" && s.debounceDeadline.IsZero() {
			s.debounceQuery = s.Query
			s.search(c)
		}
		if s.ShellLayout {
			ui.Row(c).FillWidth().Height(28).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, locales.RegistryHeaderTitle()).FontSize(t.FontHeading).FontWeight(600)
				ui.Text(c, locales.RegistryHeaderSubtitle()).FontSize(t.FontSmall).TextColor(c.Theme().TextMuted)
			})
		}
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			renderRegistryToolbar(c, t, s, workspace)
			renderRegistryProgress(c, s.Loading || !s.debounceDeadline.IsZero(), s.Results != nil)
		})
		// A retained response for another query or page is only visible while loading.
		primarySearchError := s.Error != "" && !s.Loading && (s.Results == nil ||
			s.retryOperation == registryRetrySearch && (!s.hasCurrentResultsPage() ||
				len(s.Results.Mods.Items) == 0 && len(s.Results.Addons.Items) == 0))
		if s.Error != "" && s.Results != nil && !primarySearchError {
			message := registryErrorDetail(s.Error)
			if s.retryOperation == registryRetrySearch {
				message = registrySearchErrorDescription(s.Error)
			}
			ui.Text(c, message).Wrap().TextColor(ui.Color{R: uint8(t.Danger >> 24), G: uint8(t.Danger >> 16), B: uint8(t.Danger >> 8), A: uint8(t.Danger)})
			retry := ui.Button(c, locales.CommonActionRetry()).Disabled(!s.RateLimitedUntil.IsZero() && time.Now().Before(s.RateLimitedUntil))
			if retry.Clicked() {
				s.retry(c)
			}
		}
		if s.Offline {
			uiapp.MKBadge(c, t, locales.RegistryStatusOffline())
		}
		if !s.RateLimitedUntil.IsZero() && time.Now().Before(s.RateLimitedUntil) {
			ui.Text(c, locales.RegistryStatusRetryAfter(s.RateLimitedUntil))
		}
		if s.Results == nil || primarySearchError {
			if primarySearchError {
				ui.Column(c).FillWidth().Height(256).Gap(8).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Icon(c, registryErrorIcon).Size(32, 32).TextColor(c.Theme().TextMuted).Label(locales.RegistryA11ySearchError())
					ui.Text(c, locales.RegistryStatusSearchFailedTitle()).FontWeight(600)
					ui.Text(c, registrySearchErrorDescription(s.Error)).FontSize(t.FontSmall).TextColor(c.Theme().TextMuted).Tooltip(registryErrorDetail(s.Error))
					retry := ui.Button(c, locales.RegistryStatusRetrySearch()).Disabled(!s.RateLimitedUntil.IsZero() && time.Now().Before(s.RateLimitedUntil))
					retryRendered = true
					uiapp.JourneyTraceElementReady(c, "registry.retry-search", retry)
					if retry.Clicked() {
						s.search(c)
					}
				})
			} else if s.Loading || !s.debounceDeadline.IsZero() {
				renderRegistrySkeleton(c, t, s.View)
			} else {
				uiapp.MKEmptyState(c, t, locales.RegistryEmptySearchTitle(), locales.RegistryEmptySearchDescription())
			}
		} else {
			if s.Results.Mods.Stale || s.Results.Addons.Stale {
				ui.Text(c, locales.RegistryStatusStaleCacheNotice())
			}
			width, _ := c.Size()
			narrow := width <= 800 && s.Detail != nil
			ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(8).AlignItems(ui.Stretch).Children(func() {
				if !narrow {
					resultsRendered = true
					ui.Scroll(c).Key("registry-results").Grow(1).MinWidth(0).Label(locales.RegistryA11yResults()).Children(func() { renderResults(c, s) })
				}
				if s.Detail != nil {
					inspectorRendered = true
					panel := ui.Column(c).Width(width*.45).Shrink(0).MinHeight(0).Border(1, c.Theme().Border).Background(c.Theme().Surface).
						Role(ui.RoleComplementary).Label(locales.RegistryA11yDetails())
					if narrow {
						panel.Width(0).Grow(1).Shrink(1)
					}
					panel.Children(func() { renderRegistryInspector(c, s, workspace) })
				}
			})
		}
		selectedName := ""
		if s.SelectedItem != nil {
			selectedName = s.SelectedItem.Name
		}
		uiapp.JourneyTrace("registry.state", map[string]any{
			"query": s.Query, "kind": s.Kind, "view": s.View,
			"loading": s.Loading, "error": s.Error,
			"selected": selectedName, "detail": s.Detail != nil,
		})
	})
}

func (s *RegistryState) refreshBusyLibraryIDs() {
	if provider, ok := s.Backend.(interface{ RegistryBusyLibraries() map[string]bool }); ok {
		s.BusyLibraryIDs = provider.RegistryBusyLibraries()
		return
	}
	session, ok := s.Backend.(interface{ SessionState() *uiapp.SessionState })
	if !ok || session.SessionState() == nil {
		return
	}
	s.BusyLibraryIDs = session.SessionState().BusyLibraries()
}
func (s *RegistryState) open(c *ui.Context, item models.ForgeSearchItem) {
	if s.Backend == nil {
		s.Error = registryServiceUnavailable
		s.retryOperation = registryRetryDetail
		return
	}
	s.openGeneration++
	generation, backend := s.openGeneration, s.Backend
	s.SelectedItem = &item
	s.Detail, s.Versions = nil, nil
	s.Error = ""
	s.retryOperation = registryRetryNone
	s.Loading = true
	done := s.beginAsyncWork()
	go func() {
		defer done()
		detail, err := backend.ForgeModDetail(string(item.Kind), item.ID)
		var versions *models.ForgeVersionsPage
		if err == nil && item.Kind == models.ForgeKindAddon {
			versions, err = backend.ForgeAddonVersions(item.ID, 1)
		} else if err == nil {
			versions, err = backend.ForgeModVersions(string(item.Kind), item.ID, 1)
		}
		s.mu.Lock()
		if s.openGeneration == generation {
			s.Loading = false
			if err != nil {
				s.Error = err.Error()
				s.Versions = nil
				s.retryOperation = registryRetryDetail
			} else {
				s.Detail, s.Versions, s.Error = detail, versions, ""
				s.retryOperation = registryRetryNone
			}
		}
		s.mu.Unlock()
		c.Invalidate()
	}()
}

func (s *RegistryState) clearInspector() {
	s.openGeneration++
	s.SelectedItem, s.Detail, s.Versions = nil, nil, nil
	s.ConfirmIncompatible, s.SelectedVersion, s.PendingLibraryID = false, nil, ""
	s.MatchLocalModID = ""
}

func (s *RegistryState) retry(c *ui.Context) {
	switch s.retryOperation {
	case registryRetryDetail:
		if s.SelectedItem != nil {
			s.open(c, *s.SelectedItem)
			return
		}
		fallthrough
	case registryRetrySearch, registryRetryNone:
		s.search(c)
	}
}

func (s *RegistryState) install(c *ui.Context, v models.ForgeVersion, workspace *models.LibraryWorkspace) {
	if !s.canInstall(v, workspace) {
		return
	}
	id := *workspace.ActiveLibraryID
	if s.OnInstall != nil {
		install := s.OnInstall
		done := s.beginAsyncWork()
		go func() {
			defer done()
			install(id, v)
			c.Invalidate()
		}()
		return
	}
	backend := s.Backend
	done := s.beginAsyncWork()
	go func() {
		defer done()
		_, err := backend.ForgeDownloadVersion(forge.ForgeDownloadVersionInput{TaskID: fmt.Sprintf("registry-%d-%d", v.ItemID, v.ID), LibraryID: id, Kind: v.Kind, ItemID: uint64(v.ItemID), VersionID: uint64(v.ID)})
		s.mu.Lock()
		if err != nil {
			s.Error = err.Error()
		} else {
			s.Error = ""
		}
		s.mu.Unlock()
		c.Invalidate()
	}()
}
func (s *RegistryState) currentWorkspace() (*models.LibraryWorkspace, error) {
	if s.Backend == nil {
		return nil, nil
	}
	return s.Backend.GetLibraryWorkspace()
}
func parentRequirementStatus(item *models.ForgeSearchItem, workspace *models.LibraryWorkspace) string {
	if item == nil || item.Kind != models.ForgeKindAddon || item.IsDetached != nil && *item.IsDetached {
		return locales.RegistryParentStandalone()
	}
	if item.ParentModID == nil || item.ParentModGUID == nil || item.ModVersionConstraint == nil || strings.TrimSpace(*item.ModVersionConstraint) == "" {
		return locales.RegistryParentRequirementUnverified()
	}
	if workspace == nil || workspace.ActiveLibraryID == nil {
		return locales.RegistryParentRequirementUnverified()
	}
	for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
		if mod.ForgeID == nil || uint64(*mod.ForgeID) != uint64(*item.ParentModID) || mod.ForgeGUID == nil || *mod.ForgeGUID != *item.ParentModGUID {
			continue
		}
		if mod.Version == nil || strings.TrimSpace(*mod.Version) == "" {
			return locales.RegistryParentVersionUnverified()
		}
		if logic.IsForgeVersionIncompatible(logic.ForgeVersion{SPTVersionConstraint: *item.ModVersionConstraint}, *mod.Version) {
			return locales.RegistryParentVersionMismatch()
		}
		return locales.RegistryParentRequirementSatisfied()
	}
	return locales.RegistryParentNotInstalled()
}
func (s *RegistryState) canInstall(v models.ForgeVersion, workspace *models.LibraryWorkspace) bool {
	if workspace == nil || workspace.ActiveLibraryID == nil || s.Results == nil || s.Versions == nil || s.Results.Mods.Stale || s.Results.Addons.Stale || s.Versions.Stale || s.Offline || !s.RateLimitedUntil.IsZero() && time.Now().Before(s.RateLimitedUntil) {
		return false
	}
	id := *workspace.ActiveLibraryID
	if s.BusyLibraryIDs[id] {
		return false
	}
	for _, library := range workspace.Libraries {
		if library.Summary != nil && library.Summary.ID == id && library.Summary.CacheStatus.State == models.CacheStateRebuilding {
			return false
		}
	}
	if installed := workspace.ModsByLibraryID[id]; len(installed) > 0 {
		for _, mod := range installed {
			if mod.ForgeID != nil && uint64(*mod.ForgeID) == uint64(v.ItemID) && mod.Version != nil && *mod.Version == v.Version {
				return false
			}
		}
	}
	if s.SelectedItem != nil && s.SelectedItem.Kind == models.ForgeKindAddon && (s.SelectedItem.IsDetached == nil || !*s.SelectedItem.IsDetached) {
		item := s.SelectedItem
		if item.ParentModID == nil || item.ParentModGUID == nil || item.ModVersionConstraint == nil || strings.TrimSpace(*item.ModVersionConstraint) == "" {
			return false
		}
		parentFound := false
		for _, mod := range workspace.ModsByLibraryID[id] {
			if mod.ForgeID != nil && uint64(*mod.ForgeID) == uint64(*item.ParentModID) && mod.ForgeGUID != nil && *mod.ForgeGUID == *item.ParentModGUID {
				parentFound = true
				if mod.Version == nil || strings.TrimSpace(*mod.Version) == "" {
					return false
				}
				if logic.IsForgeVersionIncompatible(logic.ForgeVersion{SPTVersionConstraint: *item.ModVersionConstraint}, *mod.Version) {
					return false
				}
			}
		}
		if !parentFound {
			return false
		}
	}
	return true
}
func value(v *uint32, fallback uint32) uint32 {
	if v == nil || *v == 0 {
		return fallback
	}
	return *v
}
func activeSPTVersion(workspace *models.LibraryWorkspace) string {
	if workspace == nil || workspace.ActiveLibraryID == nil {
		return ""
	}
	for _, library := range workspace.Libraries {
		if library.Summary != nil && library.Summary.ID == *workspace.ActiveLibraryID && library.Summary.SPTVersion != nil {
			return *library.Summary.SPTVersion
		}
	}
	return ""
}
func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func forgeVersionSize(bytes uint64) string {
	if bytes == 0 {
		return locales.RegistryVersionSizeUnknown()
	}
	kb := float64(bytes) / 1024
	if kb < 1024 {
		return locales.RegistryVersionSizeKB(kb)
	}
	return locales.RegistryVersionSizeMB(kb / 1024)
}
