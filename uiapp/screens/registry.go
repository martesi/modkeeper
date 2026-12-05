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
	mu                                                    sync.Mutex
	openGeneration                                        uint64
	searchGeneration                                      uint64
}

// SetMatchCompletionHookForTesting observes completion after the real match
// command returns and the Registry view invalidates. It is unset in production.
func (s *RegistryState) SetMatchCompletionHookForTesting(hook func(error)) {
	s.mu.Lock()
	s.matchCompletionHookForTesting = hook
	s.mu.Unlock()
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
				go func() { install(library, version); c.Invalidate() }()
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
					ui.Scroll(c).Grow(1).MinWidth(0).Children(func() { renderResults(c, s) })
				}
				if s.Detail != nil {
					inspectorRendered = true
					panel := ui.Column(c).Width(width*.45).Shrink(0).MinHeight(0).Border(1, c.Theme().Border).Background(c.Theme().Surface)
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
	go func() {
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

func renderDetail(c *ui.Context, s *RegistryState, workspace *models.LibraryWorkspace) {
	d := s.Detail
	t := s.Theme
	theme := c.Theme()
	// The kind badge, Fika badge and Forge link belong to the header block;
	// keeping them as top-level inspector children would add extra section
	// gaps that the browser layout does not have.
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
		endpoint := ""
		if workspace != nil {
			endpoint = workspace.Settings.ForgeEndpoint
		}
		registryAvatar(c, d.Name, d.Kind, d.Thumbnail, endpoint, 48)
		ui.Column(c).Gap(4).Children(func() {
			ui.Text(c, d.Name).FontSize(t.FontBody + 3)
			ui.Row(c).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
				uiapp.MKBadge(c, t, string(d.Kind))
				if d.FikaCompatibility != nil {
					if *d.FikaCompatibility {
						uiapp.MKBadge(c, t, "Fika compatible")
					} else {
						uiapp.MKBadge(c, t, "No Fika compatibility")
					}
				}
			})
			if d.DetailURL != nil {
				ui.Link(c, "Open on Forge", *d.DetailURL)
			}
		})
	})
	if d.Kind == models.ForgeKindAddon && (d.IsDetached == nil || !*d.IsDetached) {
		parentName := "Parent Mod"
		if d.Parent != nil && d.Parent.Name != "" {
			parentName = d.Parent.Name
		}
		constraint := "*"
		if d.ModVersionConstraint != nil && strings.TrimSpace(*d.ModVersionConstraint) != "" {
			constraint = *d.ModVersionConstraint
		}
		ui.Column(c).FillWidth().Gap(theme.Space(2)).Padding(10).Radius(6).
			Border(1, theme.Accent.Alpha(.24)).Background(theme.Accent.Alpha(.08)).
			Label("registry.parent.panel").Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c).Label("registry.parent.heading").Children(func() {
					ui.Text(c, "Parent Mod Requirement").FontSize(t.FontSmall).FontWeight(600).TextColor(theme.Accent)
				})
				ui.Row(c).Label("registry.parent.status").Children(func() {
					ui.Text(c, parentRequirementStatus(s.SelectedItem, workspace)).FontSize(t.FontSmall).TextColor(theme.TextMuted)
				})
			})
			ui.Row(c).Label("registry.parent.require").Children(func() {
				ui.Text(c, "Requires: "+parentName+" ("+constraint+")").FontSize(t.FontSmall).TextColor(theme.TextMuted)
			})
			if d.Parent != nil && d.Parent.DetailURL != nil && *d.Parent.DetailURL != "" {
				ui.Link(c, "Extends "+parentName, *d.Parent.DetailURL)
			} else {
				ui.Row(c).Label("registry.parent.link").Children(func() {
					ui.Text(c, "Extends "+parentName).FontSize(t.FontSmall).TextColor(theme.Accent)
				})
			}
		})
	}

	matchable := make([]models.ModSummary, 0)
	if workspace != nil && workspace.ActiveLibraryID != nil {
		for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
			matchable = append(matchable, mod)
		}
	}
	ui.Column(c).FillWidth().Gap(theme.Space(2)).Padding(10).Radius(6).Border(1, theme.Border).Background(theme.Surface).
		Label("registry.match.panel").Children(func() {
		ui.Row(c).Label("registry.match.heading").Children(func() {
			ui.Text(c, "MATCH EXISTING INSTALL").FontSize(t.FontSmall).FontWeight(600).TextColor(theme.TextMuted)
		})
		ui.Row(c).Label("registry.match.description").Children(func() {
			ui.Text(c, "Choose a local mod to record its Forge identity and version. This does not download or change files.").FontSize(t.FontSmall).TextColor(theme.TextMuted)
		})
		if len(matchable) > 0 {
			ui.Row(c).Label("registry.match.label").Children(func() {
				ui.Text(c, "Local mod").FontSize(t.FontSmall)
			})
			selection := ui.SelectBase(c, &s.MatchLocalModID)
			selection.Trigger.FillWidth().Height(32).Padding(4, 8).Border(1, theme.Border).Radius(6).Label("registry.match.select").Children(func() {
				label := "Select a local mod..."
				for _, mod := range matchable {
					if mod.ID == s.MatchLocalModID {
						label = mod.Name
						if mod.Version != nil && *mod.Version != "" {
							label += " — v" + *mod.Version
						}
						break
					}
				}
				ui.Text(c, label).FontSize(t.FontSmall)
			})
			selection.Popup(func(panel ui.Element) {
				panel.Padding(4).Background(theme.Surface).Border(1, theme.Border)
				for _, id := range append([]string{""}, func() []string {
					ids := make([]string, 0, len(matchable))
					for _, mod := range matchable {
						ids = append(ids, mod.ID)
					}
					return ids
				}()...) {
					label := "Select a local mod..."
					for _, mod := range matchable {
						if mod.ID == id {
							label = mod.Name
							if mod.Version != nil && *mod.Version != "" {
								label += " — v" + *mod.Version
							}
							break
						}
					}
					item := selection.Item(id).FillWidth().Padding(6, 8).Radius(4)
					item.Children(func() { ui.Text(c, label).FontSize(t.FontSmall) })
				}
			})
		} else {
			ui.Row(c).Label("registry.match.empty").Children(func() {
				ui.Text(c, "No local mods to match.").FontSize(t.FontSmall).TextColor(theme.TextMuted)
			})
		}
	})

	ui.Row(c).FillWidth().Gap(8).Padding(8).Radius(6).Border(1, theme.Border).Background(theme.SurfaceHover).
		Label("registry.archive.note").Children(func() {
		ui.Text(c, "Archive structure and safety are verified locally upon download.").FontSize(t.FontSmall).TextColor(theme.TextMuted)
	})

	if d.Description != nil {
		ui.Text(c, *d.Description).Selectable()
	}

	if s.Versions != nil {
		// The versions section keeps its own space-y-2 rhythm; the wider
		// section gap applies only between top-level inspector sections.
		ui.Column(c).FillWidth().Gap(theme.Space(2)).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c).Label("registry.versions.heading").Children(func() {
					ui.Text(c, "VERSIONS & COMPATIBILITY").FontSize(t.FontSmall).FontWeight(600).TextColor(theme.TextMuted)
				})
				ui.Row(c).Label("registry.version.count").Children(func() {
					ui.Text(c, fmt.Sprintf("%d version(s)", len(s.Versions.Versions))).FontSize(t.FontSmall).TextColor(theme.TextMuted)
				})
			})
			ui.Checkbox(c, &s.CompatibleOnly, "Compatible versions only")
			versions := make([]models.ForgeVersion, 0, len(s.Versions.Versions))
			for _, v := range s.Versions.Versions {
				incompatible := logic.IsForgeVersionIncompatible(logic.ForgeVersion{SPTVersionConstraint: stringValue(v.SPTVersionConstraint)}, activeSPTVersion(workspace))
				if !s.CompatibleOnly || !incompatible {
					versions = append(versions, v)
				}
			}
			for i, v := range versions {
				version := v
				incompatible := logic.IsForgeVersionIncompatible(logic.ForgeVersion{SPTVersionConstraint: stringValue(version.SPTVersionConstraint)}, activeSPTVersion(workspace))
				disabled := !s.canInstall(version, workspace)
				installed := false
				if workspace != nil && workspace.ActiveLibraryID != nil {
					for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
						if mod.ForgeID != nil && uint64(*mod.ForgeID) == uint64(version.ItemID) && mod.Version != nil && *mod.Version == version.Version {
							installed = true
							break
						}
					}
				}
				ui.Column(c).FillWidth().Gap(4).Padding(10).Radius(6).Border(1, theme.Border).Background(theme.Surface).
					Label(fmt.Sprintf("registry.version.row.%d", i)).Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
							ui.Row(c).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Text(c, "v"+version.Version).FontWeight(600)
								if i == 0 && len(s.Versions.Versions) > 0 && version.ID == s.Versions.Versions[0].ID {
									uiapp.MKBadge(c, t, "Latest")
								}
								if version.ContentLength > 0 {
									ui.Row(c).Label(fmt.Sprintf("registry.version.size.%d", i)).Children(func() {
										ui.Text(c, forgeVersionSize(version.ContentLength)).FontSize(t.FontSmall).TextColor(theme.TextMuted)
									})
								}
								if installed {
									uiapp.MKBadge(c, t, "Installed")
								}
							})
							if constraint := stringValue(version.SPTVersionConstraint); constraint != "" {
								ui.Row(c).Label(fmt.Sprintf("registry.version.constraint.%d", i)).Children(func() {
									badge := uiapp.MKBadge(c, t, "SPT "+constraint)
									if incompatible {
										badge.TextColor(theme.Danger).Background(theme.Danger.Alpha(.10))
									}
								})
							}
							if version.Description != nil && *version.Description != "" {
								ui.Row(c).Label(fmt.Sprintf("registry.version.description.%d", i)).Children(func() {
									ui.Text(c, *version.Description).FontSize(t.FontSmall).TextColor(theme.TextMuted)
								})
							}
						})
						if s.MatchLocalModID != "" {
							match := ui.Button(c, "Match").FontSize(t.FontSmall).Disabled(disabled || installed)
							if match.Clicked() {
								s.matchLocal(c, s.MatchLocalModID, version, workspace)
							}
						}
						b := ui.Button(c, "Install "+version.Version).FontSize(t.FontSmall).Disabled(disabled)
						if b.Clicked() {
							if incompatible && workspace != nil && workspace.Settings.WarnIncompatibleForgeInstall {
								s.SelectedVersion = &version
								s.PendingLibraryID = *workspace.ActiveLibraryID
								s.ConfirmIncompatible = true
							} else {
								s.install(c, version, workspace)
							}
						}
					})
				})
			}
		})
	}
	if s.ConfirmIncompatible && s.SelectedVersion != nil {
		ui.Text(c, "This version may not support your SPT version. Install anyway?")
		confirm := uiapp.MKPrimaryButton(c, t, "Install anyway", uiapp.MKButtonOptions{})
		if confirm.Clicked() {
			s.ConfirmInstall(c, workspace)
		}
		cancel := ui.Button(c, "Cancel")
		if cancel.Clicked() {
			s.ConfirmIncompatible = false
			s.SelectedVersion = nil
			s.PendingLibraryID = ""
		}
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
	go func() {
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
		go func() { install(id, v); c.Invalidate() }()
		return
	}
	backend := s.Backend
	go func() {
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
func (s *RegistryState) matchLocal(c *ui.Context, installedID string, v models.ForgeVersion, workspace *models.LibraryWorkspace) {
	if !s.canInstall(v, workspace) || s.SelectedItem == nil {
		return
	}
	id := *workspace.ActiveLibraryID
	item, backend := *s.SelectedItem, s.Backend
	go func() {
		_, err := backend.ForgeMatchInstalledMod(forge.ForgeMatchInstalledModInput{LibraryID: id, InstalledModID: installedID, Kind: item.Kind, ItemID: uint64(item.ID), VersionID: uint64(v.ID)})
		s.mu.Lock()
		if err != nil {
			s.Error = err.Error()
		} else {
			s.Error = ""
		}
		hook := s.matchCompletionHookForTesting
		s.mu.Unlock()
		c.Invalidate()
		if hook != nil {
			hook(err)
		}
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
