package screens

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/logic"
)

var registryCompassIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="m15.5 8.5-2.2 4.8-4.8 2.2 2.2-4.8 4.8-2.2Z"/></svg>`))
var registryErrorIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><path d="M12 8v4m0 4h.01"/></svg>`))
var registryHTTPStatus = regexp.MustCompile(`\bHTTP [1-5][0-9]{2}\b`)

func registrySearchErrorDescription(message string) string {
	if status := registryHTTPStatus.FindString(message); status != "" {
		return "Forge returned " + status + ". Retry the search in a moment."
	}
	return "Forge search failed: " + message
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
	ShellLayout                                           bool
	OnInstall                                             func(string, models.ForgeVersion)
	OnManageLibraries                                     func()
	matchCompletionHookForTesting                         func(error)
	asyncMu                                               sync.Mutex
	asyncCount                                            int
	asyncIdle                                             chan struct{}
	mu                                                    sync.Mutex
	openGeneration                                        uint64
	searchGeneration                                      uint64
}

func (s *RegistryState) ScheduleSearch(query string, now time.Time) {
	if query != s.debounceQuery {
		s.searchGeneration++
		s.Loading = false
	}
	s.debounceQuery = query
	s.debounceDeadline = now.Add(300 * time.Millisecond)
}

// SetQuery updates the search text from callers outside RegistryView.
func (s *RegistryState) SetQuery(query string) {
	s.mu.Lock()
	s.setQueryLocked(query)
	s.mu.Unlock()
}

func (s *RegistryState) setQueryLocked(query string) {
	s.Query = query
	if query != s.debounceQuery {
		s.ScheduleSearch(query, time.Now())
	}
}
func (s *RegistryState) SearchDue(now time.Time) bool {
	if s.debounceDeadline.IsZero() || now.Before(s.debounceDeadline) {
		return false
	}
	s.debounceDeadline = time.Time{}
	return true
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
	t := s.Theme
	if t.FontBody == 0 {
		t = uiapp.Light()
	}
	root := ui.Column(c).FillWidth().FillHeight().Grow(1).Gap(t.SpaceUnit * 2)
	root.Children(func() {
		inspectorRendered := false
		defer func() {
			if !inspectorRendered || s.Detail == nil {
				uiapp.JourneyTraceClear("registry.detail-close")
			}
		}()
		s.refreshBusyLibraryIDs()
		if s.Query != s.debounceQuery {
			s.ScheduleSearch(s.Query, time.Now())
		}
		if !s.debounceDeadline.IsZero() {
			if s.SearchDue(time.Now()) {
				s.Page = 1
				s.search(c)
			} else {
				c.After(time.Until(s.debounceDeadline))
			}
		}
		var workspace *models.LibraryWorkspace
		if s.Backend != nil {
			var err error
			workspace, err = s.Backend.GetLibraryWorkspace()
			if err != nil {
				s.Error = err.Error()
			}
		}
		if workspace == nil || workspace.ActiveLibraryID == nil {
			empty := ui.Column(c).FillWidth().FillHeight().Grow(1).Gap(t.SpaceUnit * 3).AlignItems(ui.Center).Justify(ui.Center)
			empty.Children(func() {
				ui.Icon(c, registryCompassIcon).Size(40, 40).TextColor(ui.Color{R: uint8(t.MutedForeground >> 24), G: uint8(t.MutedForeground >> 16), B: uint8(t.MutedForeground >> 8), A: uint8(t.MutedForeground)}).Label("Compass")
				ui.Text(c, "No Active SPT Library").FontSize(t.FontBody + 3).Bold().TextColor(ui.Color{R: uint8(t.Foreground >> 24), G: uint8(t.Foreground >> 16), B: uint8(t.Foreground >> 8), A: uint8(t.Foreground)})
				ui.Text(c, "Select or create an SPT library to browse compatible mods.").FontSize(t.FontBody).TextColor(ui.Color{R: uint8(t.MutedForeground >> 24), G: uint8(t.MutedForeground >> 16), B: uint8(t.MutedForeground >> 8), A: uint8(t.MutedForeground)})
				b := uiapp.MKPrimaryButton(c, t, "Manage Libraries", uiapp.MKButtonOptions{}).Padding(6, 8)
				if b.Clicked() && s.OnManageLibraries != nil {
					s.OnManageLibraries()
				}
			})
			return
		}
		if s.Results == nil && !s.Loading && s.Error == "" && s.debounceDeadline.IsZero() {
			s.debounceQuery = s.Query
			s.search(c)
		}
		renderRegistryToolbar(c, t, s, workspace)
		if s.Error != "" && s.Results != nil {
			ui.Text(c, s.Error).TextColor(ui.Color{R: uint8(t.Danger >> 24), G: uint8(t.Danger >> 16), B: uint8(t.Danger >> 8), A: uint8(t.Danger)})
			retry := ui.Button(c, "Retry").Disabled(!s.RateLimitedUntil.IsZero() && time.Now().Before(s.RateLimitedUntil))
			if retry.Clicked() {
				if s.SelectedItem != nil && (s.Detail == nil || s.Versions == nil) {
					s.open(c, *s.SelectedItem)
				} else {
					s.search(c)
				}
			}
		}
		if s.Offline {
			uiapp.MKBadge(c, t, "Offline")
		}
		if s.Loading {
			ui.Text(c, "Loading Registry…")
		}
		if !s.RateLimitedUntil.IsZero() && time.Now().Before(s.RateLimitedUntil) {
			ui.Text(c, "Forge rate limit reached. Retry after "+s.RateLimitedUntil.Format(time.Kitchen))
		}
		if s.Results == nil {
			if s.Error != "" && !s.Loading {
				ui.Column(c).FillWidth().Height(256).Gap(8).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Icon(c, registryErrorIcon).Size(32, 32).TextColor(c.Theme().TextMuted).Label("Search error")
					ui.Text(c, "Forge search failed").FontWeight(600)
					ui.Text(c, registrySearchErrorDescription(s.Error)).FontSize(t.FontSmall).TextColor(c.Theme().TextMuted).Tooltip(s.Error)
					retry := ui.Button(c, "Retry Search").Disabled(!s.RateLimitedUntil.IsZero() && time.Now().Before(s.RateLimitedUntil))
					if retry.Clicked() {
						s.search(c)
					}
				})
			} else {
				uiapp.MKEmptyState(c, t, "Search the Registry", "Search Forge to find mods and add-ons.")
			}
		} else {
			if s.Results.Mods.Stale || s.Results.Addons.Stale {
				ui.Text(c, "Showing cached Registry results. Install is unavailable until fresh results load.")
			}
			width, _ := c.Size()
			narrow := width <= 800 && s.Detail != nil
			ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(8).AlignItems(ui.Stretch).Children(func() {
				if !narrow {
					ui.Scroll(c).Grow(1).MinWidth(0).Label("Registry results").Children(func() { renderResults(c, s) })
				}
				if s.Detail != nil {
					inspectorRendered = true
					panel := ui.Column(c).Width(width*.45).Shrink(0).MinHeight(0).Border(1, c.Theme().Border).Background(c.Theme().Surface).
						Role(ui.RoleComplementary).Label("Registry details")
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
func (s *RegistryState) search(c *ui.Context) {
	if s.Backend == nil {
		s.Error = "Registry service is not available."
		return
	}
	s.Loading = true
	query, page, backend := strings.TrimSpace(s.Query), uint32(max(s.Page, 1)), s.Backend
	s.searchGeneration++
	generation := s.searchGeneration
	done := s.beginAsyncWork()
	go func() {
		defer done()
		response, err := backend.ForgeSearch(query, page, page, 20)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.searchGeneration != generation || strings.TrimSpace(s.Query) != query || uint32(max(s.Page, 1)) != page {
			return
		}
		s.Loading = false
		if err != nil {
			s.Error = err.Error()
			lower := strings.ToLower(err.Error())
			s.Offline = strings.Contains(lower, "offline") || strings.Contains(lower, "network") || strings.Contains(lower, "connection")
			if strings.Contains(lower, "429") || strings.Contains(lower, "rate limit") {
				s.RateLimitedUntil = time.Now().Add(time.Minute)
			}
		} else {
			s.Results, s.Error = response, ""
			s.Offline = false
		}
		if c != nil {
			c.Invalidate()
		}
	}()
}
func renderResults(c *ui.Context, s *RegistryState) {
	t := s.Theme
	if s.Results == nil {
		return
	}
	mods, addons := s.Results.Mods, s.Results.Addons
	modLast, addonLast := int(value(mods.Pagination.LastPage, 1)), int(value(addons.Pagination.LastPage, 1))
	page := logic.AllPageNumber(s.Page, modLast, addonLast)
	s.Page = page
	items := logic.AllPageItems(page, logic.RegistryPage[models.ForgeSearchItem]{Items: mods.Items, LastPage: modLast}, logic.RegistryPage[models.ForgeSearchItem]{Items: addons.Items, LastPage: addonLast})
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
	if len(items) == 0 {
		copy := logic.ResolveRegistryNoResults(s.Query, s.Results.SPTVersion)
		message := "No results for “" + copy.Query + "”."
		if copy.Kind == "known-spt" {
			message += " No matching mods were found for SPT " + copy.SPTVersion + "."
		} else {
			message += " SPT compatibility is unknown."
		}
		uiapp.MKEmptyState(c, t, "No Registry results", message)
	} else {
		renderRegistryItems(c, s, items)
	}
}

func (s *RegistryState) open(c *ui.Context, item models.ForgeSearchItem) {
	if s.Backend == nil {
		s.Error = "Registry service is not available."
		return
	}
	s.openGeneration++
	generation, backend := s.openGeneration, s.Backend
	s.SelectedItem = &item
	s.Detail, s.Versions = nil, nil
	s.Error = ""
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
			} else {
				s.Detail, s.Versions, s.Error = detail, versions, ""
			}
		}
		s.mu.Unlock()
		c.Invalidate()
	}()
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
		return "Standalone add-on"
	}
	if item.ParentModID == nil || item.ParentModGUID == nil || item.ModVersionConstraint == nil || strings.TrimSpace(*item.ModVersionConstraint) == "" {
		return "Parent requirement unverified"
	}
	if workspace == nil || workspace.ActiveLibraryID == nil {
		return "Parent requirement unverified"
	}
	for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
		if mod.ForgeID == nil || uint64(*mod.ForgeID) != uint64(*item.ParentModID) || mod.ForgeGUID == nil || *mod.ForgeGUID != *item.ParentModGUID {
			continue
		}
		if mod.Version == nil || strings.TrimSpace(*mod.Version) == "" {
			return "Parent version unverified"
		}
		if logic.IsForgeVersionIncompatible(logic.ForgeVersion{SPTVersionConstraint: *item.ModVersionConstraint}, *mod.Version) {
			return "Parent version does not satisfy requirement"
		}
		return "Parent requirement satisfied"
	}
	return "Required parent is not installed"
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
		return "—"
	}
	kb := float64(bytes) / 1024
	if kb < 1024 {
		return fmt.Sprintf("%.0f KB", kb)
	}
	return fmt.Sprintf("%.1f MB", kb/1024)
}
