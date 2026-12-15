package screens

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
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
	case models.ForgeMatchProviderChanged:
		return locales.RegistryStatusMatchProviderChanged()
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
	BusyLibraryIDs                                        map[string]bool
	RateLimitedUntil, debounceDeadline                    time.Time
	debounceQuery                                         string
	sortOpen                                              bool
	sptFilter                                             registrySPTFilter
	ShellLayout                                           bool
	TitlebarSearch                                        bool
	OnInstall                                             func(string, models.ForgeVersion)
	OnManageLibraries                                     func()
	matchDurabilityWarning                                *uint64
	matchCompletionHookForTesting                         func(error)
	asyncMu                                               sync.Mutex
	asyncCount                                            int
	asyncIdle                                             chan struct{}
	mu                                                    sync.Mutex
	renderMu                                              sync.Mutex
	refreshRevision                                       *ui.Signal[uint64]
	refresh                                               func()
	scroll                                                registryViewScroll
	trigger                                               registryTrigger
	returnFocus                                           bool
	returnInstall                                         uint32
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

func (s *RegistryState) ConfirmInstall(workspace *models.LibraryWorkspace) {
	if s.ConfirmIncompatible && s.SelectedVersion != nil {
		if workspace != nil && workspace.ActiveLibraryID != nil && *workspace.ActiveLibraryID == s.PendingLibraryID {
			if s.OnInstall != nil {
				install := s.OnInstall
				library, version := s.PendingLibraryID, *s.SelectedVersion
				done := s.beginAsyncWork()
				go func() {
					defer done()
					install(library, version)
					s.Refresh()
				}()
			} else {
				s.install(*s.SelectedVersion, workspace)
			}
		}
	}
	s.ConfirmIncompatible = false
	s.SelectedVersion = nil
}

type registryViewScroll struct {
	results, detail, releases *ui.ScrollState
	focusSheet                bool
	sheet, expanded           *ui.Signal[bool]
	detailGeneration          uint64
}

func RegistryView(s *RegistryState) { RegistryViewInShell(s, func() ui.Point { return ui.Point{} }) }

func RegistryViewInShell(s *RegistryState, origin uiapp.ShellContentOrigin) {
	c := ui.Current()
	revision := ui.NewSignal(uint64(0))
	s.renderMu.Lock()
	s.refreshRevision = revision
	s.refresh = func() { c.Post(func() { revision.Set(revision.Peek() + 1) }) }
	s.renderMu.Unlock()
	ui.OnCleanup(func() {
		s.renderMu.Lock()
		if s.refreshRevision == revision {
			s.refreshRevision = nil
			s.refresh = nil
		}
		s.renderMu.Unlock()
	})
	view := ui.NewSignal(registryPresentation{})
	open := func() bool { return view.Get().detail != nil }
	t := s.Theme
	if t.FontBody == 0 {
		t = uiapp.Light()
	}
	gap := t.SpaceUnit * 2
	if s.ShellLayout {
		gap = t.SpaceUnit * 4
	}
	workspace := ui.NewMemo(func() *models.LibraryWorkspace {
		_ = revision.Get()
		w, _ := s.currentWorkspace()
		return w
	})
	host := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Grow(1), style.Gap(gap)).Disabled(open).DimDisabled(false)
	host.Children(func() {
		active := func() bool {
			w := workspace.Get()
			return w != nil && w.ActiveLibraryID != nil
		}
		header := ui.Column().Style(style.Width(style.Fill), style.Gap(gap)).Hidden(func() bool { return !active() })
		content := ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Gap(t.SpaceUnit*2))
		content.Children(func() {
			ui.Dynamic(func() {
				current := revision.Get()
				next := renderRegistryContent(s, current, t, view.Peek().grid.revision)
				// Publish from a Watch apply, not from the component body.
				// The old scope must not publish after the revision changes.
				ui.Watch(revision.Get, func(active, _ uint64) {
					if active == current {
						view.Set(next)
					}
				})
			})
			ui.DynamicOn(func() registryGrid { return view.Get().grid }, func(grid registryGrid) {
				s.mu.Lock()
				defer s.mu.Unlock()
				if grid.scroll == nil || s.Results == nil || grid.scroll != s.scroll.results {
					return
				}
				ui.ScrollView().TrackScroll(grid.scroll).Disabled(func() bool { return view.Get().pending }).DimDisabled(false).Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Label(locales.RegistryA11yResults()).Children(func() {
					renderResults(s)
					s.returnFocus = false
				})
			})
		})
		header.Children(func() {
			ui.Show(active, func() {
				if s.ShellLayout {
					ui.Row().Style(style.Width(style.Fill), style.Height(28), style.Wrap(true), style.Gap(10), style.Align(style.Center)).Children(func() {
						ui.Text(locales.RegistryHeaderTitle()).Style(style.FontSize(t.FontHeading), style.FontWeight(600))
						ui.Text(locales.RegistryHeaderSubtitle()).Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
					})
				}
				ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
					renderRegistryToolbar(t, s, workspace.Get, revision)
					ui.Dynamic(func() {
						_ = revision.Get()
						s.mu.Lock()
						defer s.mu.Unlock()
						renderRegistryProgress(s.Loading || !s.debounceDeadline.IsZero(), s.Results != nil)
					})
				})
			})
		})
	})
	renderRegistryOverlay(s, origin, view)
}

// Refresh schedules a new snapshot after a request, command, or workspace event.
func (s *RegistryState) Refresh() {
	s.renderMu.Lock()
	refresh := s.refresh
	s.renderMu.Unlock()
	if refresh != nil {
		refresh()
	}
}

func (s *RegistryState) change(fn func()) {
	s.mu.Lock()
	fn()
	s.mu.Unlock()
	s.Refresh()
}

func renderRegistryContent(s *RegistryState, revision uint64, t uiapp.Theme, previousGridRevision uint64) registryPresentation {
	c := ui.Current()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.View != "list" && (s.ShellLayout || s.View != "") {
		s.View = "grid"
	}
	next := registryPresentation{}
	retryRendered := false
	defer func() {
		if !retryRendered {
			uiapp.JourneyTraceClear("registry.retry-search")
		}
		if next.grid.scroll == nil {
			uiapp.JourneyTraceClear("registry.results")
		}
		if next.detail == nil {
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
		empty := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Grow(1), style.Gap(t.SpaceUnit*3), style.Align(style.Center), style.Justify(style.Center))
		empty.Children(func() {
			ui.Icon(registryCompassIcon).Style(style.Width(40), style.Height(40), style.TextColor(style.RGBA(uint8(t.MutedForeground>>24), uint8(t.MutedForeground>>16), uint8(t.MutedForeground>>8), float32(uint8(t.MutedForeground))/255))).Label(locales.RegistryA11yCompass())
			ui.Text(locales.RegistryEmptyNoLibraryTitle()).Style(style.FontSize(t.FontBody+3), style.FontWeight(style.Bold), style.TextColor(style.RGBA(uint8(t.Foreground>>24), uint8(t.Foreground>>16), uint8(t.Foreground>>8), float32(uint8(t.Foreground))/255)))
			ui.Text(locales.RegistryEmptyNoLibraryDescription()).Style(style.FontSize(t.FontBody), style.TextColor(style.RGBA(uint8(t.MutedForeground>>24), uint8(t.MutedForeground>>16), uint8(t.MutedForeground>>8), float32(uint8(t.MutedForeground))/255)))
			uiapp.MKPrimaryButton(t, locales.RegistryEmptyManageLibraries(), uiapp.MKButtonOptions{}).
				Style(style.Padding(6, 4), style.FontSize(t.FontSmall)).OnClick(s.OnManageLibraries)
		})
		return next
	}
	searched := false
	if !s.debounceDeadline.IsZero() {
		if s.SearchDue(time.Now()) {
			s.Page = 1
			s.search()
			searched = true
		} else {
			ui.OnCleanup(c.After(time.Until(s.debounceDeadline), s.Refresh))
		}
	}
	if scopeChanged && !searched && s.debounceDeadline.IsZero() {
		s.search()
		searched = true
	}
	if s.Results == nil && !s.Loading && s.Error == "" && s.debounceDeadline.IsZero() {
		s.debounceQuery = s.Query
		s.search()
	}
	// A retained response for another query or page is only visible while loading.
	primarySearchError := s.Error != "" && !s.Loading && (s.Results == nil ||
		s.retryOperation == registryRetrySearch && (!s.hasCurrentResultsPage() ||
			len(s.Results.Mods.Items) == 0 && len(s.Results.Addons.Items) == 0))
	if s.Error != "" && s.Results != nil && !primarySearchError && s.Detail == nil {
		renderRegistryError(s, t)
	}
	if s.Offline {
		uiapp.MKBadge(t, locales.RegistryStatusOffline())
	}
	if remaining := time.Until(s.RateLimitedUntil); remaining > 0 {
		deadline := s.RateLimitedUntil
		ui.Text(locales.RegistryStatusRetryAfter(deadline))
		ui.OnCleanup(c.After(remaining, func() {
			s.change(func() {
				if s.RateLimitedUntil.Equal(deadline) {
					s.RateLimitedUntil = time.Time{}
				}
			})
		}))
	}
	if s.Results == nil || primarySearchError {
		if primarySearchError {
			ui.Column().Style(style.Width(style.Fill), style.Height(256), style.Gap(8), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Icon(registryErrorIcon).Style(style.Width(32), style.Height(32), style.TextColor(style.Palette.TextMuted)).Label(locales.RegistryA11ySearchError())
				ui.Text(locales.RegistryStatusSearchFailedTitle()).Style(style.FontWeight(600))
				ui.Text(registrySearchErrorDescription(s.Error)).Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted)).Tooltip(registryErrorDetail(s.Error))
				retry := ui.Button(locales.RegistryStatusRetrySearch()).Disabled(!s.RateLimitedUntil.IsZero() && time.Now().Before(s.RateLimitedUntil))
				retryRendered = true
				uiapp.JourneyTraceElementReady("registry.retry-search", retry)
				retry.OnClick(func() { s.change(s.search) })
			})
		} else if s.Loading || !s.debounceDeadline.IsZero() {
			renderRegistrySkeleton(t, s.View)
		} else {
			uiapp.MKEmptyState(t, locales.RegistryEmptySearchTitle(), locales.RegistryEmptySearchDescription())
		}
	} else {
		if s.Results.Mods.Stale || s.Results.Addons.Stale {
			ui.Text(locales.RegistryStatusStaleCacheNotice())
		}
		if s.scroll.results == nil {
			s.scroll.results = ui.NewScrollState()
		}
		next.grid = registryGrid{s.scroll.results, revision}
		next.pending = s.SelectedItem != nil && s.Loading
		if s.Detail != nil {
			next.registryDialogKey = s.dialogKey(workspace, revision)
		}
		next.workspace = workspace
		// Do not rebuild the covered grid for inspector-only updates. On
		// dismissal refresh badges/actions against the latest workspace.
		if next.detail != nil || next.pending {
			next.grid.revision = previousGridRevision
		}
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
	return next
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
func (s *RegistryState) open(item models.ForgeSearchItem) {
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
		s.Refresh()
	}()
}

func (s *RegistryState) clearInspector() {
	s.openGeneration++
	s.returnInstall = 0
	s.SelectedItem, s.Detail, s.Versions = nil, nil, nil
	s.ConfirmIncompatible, s.SelectedVersion, s.PendingLibraryID = false, nil, ""
}

func (s *RegistryState) retry() {
	switch s.retryOperation {
	case registryRetryDetail:
		if s.SelectedItem != nil {
			s.open(*s.SelectedItem)
			return
		}
		fallthrough
	case registryRetrySearch, registryRetryNone:
		s.search()
	}
}

func (s *RegistryState) install(v models.ForgeVersion, workspace *models.LibraryWorkspace) {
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
			s.Refresh()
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
		s.Refresh()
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
