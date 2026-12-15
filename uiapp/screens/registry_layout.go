package screens

import (
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/internal/testnetwork"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

var (
	registryCloseIcon = libraryIcon(`<path d="m6 6 12 12M18 6 6 18"/>`)
	registryViews     = []struct {
		value string
		label func() string
		icon  *ui.SVG
	}{
		{"list", locales.RegistryToolbarListView, icons.MaterialList},
		{"grid", locales.RegistryToolbarGridView, icons.MaterialGrid},
	}
)

func renderRegistryToolbar(t uiapp.Theme, s *RegistryState, workspace func() *models.LibraryWorkspace, revision *ui.Signal[uint64]) {
	size := ui.Current().Size()
	searchWidth := func() float32 {
		if size.Get().Width < 700 {
			return 338
		}
		return 302
	}
	panel := uiapp.MKPanel(t, func() {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			if !s.TitlebarSearch {
				query := ui.NewSignal(s.searchQuery())
				ui.Watch(revision.Get, func(_, _ uint64) { query.Set(s.searchQuery()) })
				search := ui.SearchField(query).OnSubmit(func() { s.SubmitSearch(query.Peek()) }).Placeholder(locales.RegistrySearchPlaceholder()).Style(style.MinWidth(192),
					style.Width(searchWidth), style.MaxWidth(searchWidth), style.Height(32), style.Grow(1)).
					Label(locales.RegistrySearchLabel()).OnChange(func() { s.SetQuery(query.Peek()) })
				uiapp.JourneyTraceElementReady("registry.search", search)
			}
			type filterScope struct{ activeVersion, endpoint string }
			ui.DynamicOn(func() filterScope {
				w := workspace()
				if w == nil {
					return filterScope{}
				}
				return filterScope{activeSPTVersion(w), strings.TrimSpace(w.Settings.ForgeEndpoint)}
			}, func(scope filterScope) {
				s.renderSPTFilter(t, scope.activeVersion, scope.endpoint, revision)
			})

			ui.Show(func() bool { return s.ShellLayout && size.Get().Width >= cardGridBreakpoint }, func() {
				ui.Box().Style(style.Grow(1), style.MinWidth(0))
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				// A page response must not remount a view control the user
				// reached with Shift+Tab while waiting for the page.
				ui.DynamicOn(func() string {
					_ = revision.Get()
					s.mu.Lock()
					defer s.mu.Unlock()
					return s.Sort
				}, func(_ string) {
					s.mu.Lock()
					defer s.mu.Unlock()
					sort := registryToolButton(icons.MaterialSort, locales.RegistryToolbarSortLabel(), 32, nil)
					libraryOptions(sort, &s.sortOpen, &s.Sort, []libraryOption{
						{"Relevance", locales.RegistryToolbarSortForgeDefault()},
						{"Name", locales.RegistryToolbarSortName()},
					}, s.Refresh)
					sort.Style(style.Height(32), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface),
						style.Hover(style.Background(style.Palette.SurfaceHover)))
				})
				view := ui.NewMemo(func() string {
					_ = revision.Get()
					s.mu.Lock()
					defer s.mu.Unlock()
					return s.View
				})
				ui.Row().Style(style.Gap(2), style.Padding(1), style.Radius(6), style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					for _, option := range registryViews {
						control := registryToolButton(option.icon, option.label(), 28, func() bool { return view.Get() == option.value })
						uiapp.JourneyTraceElement("registry.view."+option.value, control)
						control.OnClick(func() {
							s.change(func() { s.View = option.value })
						})
					}
				})
				renderRegistryPager(t, s, revision)
			})
		})
	}).Style(style.Padding(8)).Role(ui.RoleGroup).Label(locales.RegistryA11yControls())
	uiapp.JourneyTraceElementReady("registry.toolbar", panel)
}

func registryToolButton(icon *ui.SVG, label string, width float32, selected func() bool) ui.Element {
	button := ui.ButtonBase().Label(label).Tooltip(label).
		Style(style.Width(width), style.Height(28), style.NoShrink(true), style.Radius(4), style.Align(style.Center), style.Justify(style.Center))
	if selected == nil {
		selected = func() bool { return false }
	}
	button.Checked(selected)
	button.Style(style.Dynamic(func() style.Attr {
		if selected() {
			return style.Of(style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
		}
		return style.Hover(style.Background(style.Palette.SurfaceHover))
	}))
	button.Children(func() {
		ui.Icon(icon).Style(style.Width(16), style.Height(16), style.Dynamic(func() style.Attr {
			ink := style.Palette.TextMuted
			if selected() {
				ink = style.Palette.Accent
			}
			return style.Of(style.TextColor(ink), style.Disabled(style.TextColor(ink.Alpha(.65))))
		}))
	})
	return button
}

// pagerState reads the page label and allowed directions under s.mu.
func (s *RegistryState) pagerState() (string, bool, bool) {
	last, lastKnown := uint32(1), true
	currentQuery := s.hasCurrentPaginationBounds() && strings.TrimSpace(s.Query) == s.resultsScope.query
	if s.Results != nil {
		if currentQuery {
			last, lastKnown = registryResultsLastPage(s.Results)
		} else {
			last, lastKnown = 0, false
		}
	}
	page := max(s.Page, 1)
	ready := s.hasCurrentResultsPage() && !s.Loading && s.debounceDeadline.IsZero()
	canPrevious := ready && page > 1
	canNext := ready && (!lastKnown || uint32(page) < last)

	if !lastKnown {
		return locales.RegistryToolbarUnknownPageInfo(page), canPrevious, canNext
	}
	return locales.RegistryToolbarPageInfo(page, int(last)), canPrevious, canNext
}

func renderRegistryPager(t uiapp.Theme, s *RegistryState, revision *ui.Signal[uint64]) {
	ui.Row().Style(style.Height(32), style.Padding(0, 10), style.Gap(4), style.Align(style.Center), style.NoShrink(true), style.Background(style.Palette.
		Surface), style.BorderWidth(1), style.BorderColor(style.Palette.
		Border), style.Radius(6)).Children(func() {
		previous := registryToolButton(icons.MaterialPrevious, locales.RegistryToolbarPrevPage(), 16, nil)
		uiapp.JourneyTraceElementReady("registry.previous-page", previous)
		// Both buttons are disabled during a request. Keep keyboard focus
		// on the page text without adding a stop to the normal Tab order.
		label := ui.NewSignal("")
		anchor := ui.Text(label).TabStop(false).Style(style.FontSize(t.FontSmall), style.FontWeight(500), style.SingleLine(true), style.Padding(0, 4))
		next := registryToolButton(icons.MaterialNext, locales.RegistryToolbarNextPage(), 16, nil)
		uiapp.JourneyTraceElementReady("registry.next-page", next)

		var request uint64
		var direction int
		anchor.OnFocus(func(focused bool) {
			if !focused {
				direction = 0
			}
		})
		move := func(origin ui.Element, delta int) {
			keyboard := origin.FocusVisible()
			s.change(func() {
				_, back, forward := s.pagerState()
				if delta < 0 && !back || delta > 0 && !forward {
					return
				}
				s.Page = max(1, s.Page) + delta
				s.search()
				if keyboard {
					direction, request = delta, s.searchGeneration
				}
			})
			if keyboard && direction != 0 {
				anchor.Focus()
			}
		}
		previous.OnClick(func() { move(previous, -1) })
		next.OnClick(func() { move(next, 1) })
		ui.Watch(revision.Get, func(_, _ uint64) {
			s.mu.Lock()
			name, back, forward := s.pagerState()
			loading, generation := s.Loading, s.searchGeneration
			s.mu.Unlock()
			label.Set(name)
			previous.Disabled(!back)
			next.Disabled(!forward)
			if direction == 0 {
				return
			}
			if generation != request || !anchor.Focused() {
				direction = 0
				return
			}
			if loading {
				return
			}
			// At a boundary or on failure, never reverse direction or
			// activate another command on repeated Enter.
			switch {
			case direction < 0 && back:
				previous.Focus()
			case direction > 0 && forward:
				next.Focus()
			}
			direction = 0
		})
	})
}

func renderRegistryItems(s *RegistryState, items []models.ForgeSearchItem) {
	busy := s.Loading || !s.debounceDeadline.IsZero()
	size := ui.Current().Size()
	t := s.Theme
	endpoint, sptVersion := "", ""
	if workspace, err := s.currentWorkspace(); err == nil && workspace != nil {
		endpoint = workspace.Settings.ForgeEndpoint
		sptVersion = activeSPTVersion(workspace)
	}
	if s.ShellLayout {
		// Change only the grid tracks at the breakpoint. The result cards
		// and their scroller stay mounted, even beneath an open inspector.
		columns := ui.NewMemo(func() int { return cardGridColumns(size.Get().Width) })
		tracks := style.Columns(func() style.TrackList { return style.Repeat(columns.Get(), style.Fr(1)) })
		cardLayoutWithColumns(s.View, tracks).Children(func() {
			for _, item := range items {
				renderRegistryCard(s, item, endpoint)
			}
		})
		return
	}
	row := func(item models.ForgeSearchItem) {
		selected := s.SelectedItem != nil && s.SelectedItem.Kind == item.Kind && s.SelectedItem.ID == item.ID
		e := ui.ButtonBase().Label(item.Name).Disabled(busy).DimDisabled(false).Style(style.Width(style.Fill), style.NoShrink(true), style.MinWidth(0))
		uiapp.JourneyTraceElement("registry.item."+item.Name, e)
		s.bindRegistryTrigger(e, item, false)
		switch s.View {
		case "grid":
			e.Style(style.Height(70), style.Radius(8), style.Padding(8, 10))
		default:
			e.Style(style.Height(36)).Style(style.Padding(4, 8))
		}
		if selected {
			e.Style(style.Background(style.Palette.SurfaceHover)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(.55)))
		} else if s.View != "list" {
			e.Style(style.Background(style.Palette.Surface)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border))
		}
		if !selected {
			e.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
		}
		teaser := ""
		if item.Teaser != nil {
			teaser = *item.Teaser
			e.Tooltip(locales.RegistryItemTooltip(item.Name, teaser))
		}
		subtitle := teaser
		if item.Kind == models.ForgeKindAddon && item.ParentModName != nil && *item.ParentModName != "" {
			subtitle = locales.RegistryBadgeExtends(*item.ParentModName)
		}
		kind := locales.RegistryBadgeMod()
		if item.Kind == models.ForgeKindAddon {
			kind = locales.RegistryBadgeAddon()
			if item.IsDetached != nil && *item.IsDetached {
				kind = locales.RegistryBadgeStandalone()
			}
		}
		label := func() {
			ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(item.Name).Style(style.FontSize(t.FontBody), style.SingleLine(true), style.MinWidth(0), style.Shrink(1), style.Ellipsis("…"))
				ui.Badge(kind).Style(style.NoShrink(true), style.FontSize(10), style.Padding(1, 4))
			})
		}
		e.Children(func() {
			size := float32(24)
			if s.View == "grid" {
				size = 32
			}
			ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				registryAvatar(item.Name, item.Kind, item.Thumbnail, endpoint, size)
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					label()
					ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
						if subtitle != "" {
							ui.Text(subtitle).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MinWidth(0), style.Shrink(1), style.Ellipsis("…"))
						}
						compatibility := s.registryResultCompatibility(item, sptVersion)
						if compatibility == registryCompatibilityUnknown {
							return
						}
						color := style.Palette.TextMuted
						if compatibility == registryCompatible {
							color = style.Palette.Accent
						} else if compatibility == registryIncompatible {
							color = style.Palette.Danger
						}
						ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(color), style.NoShrink(true))
						ui.Text(compatibility.label()).Style(style.FontSize(11), style.TextColor(color), style.SingleLine(true), style.NoShrink(true))
					})
				})
			})
		})
	}
	switch s.View {
	case "grid":
		columns := ui.NewMemo(func() int { return max(1, int((size.Get().Width+8)/228)) })
		tracks := style.Columns(func() style.TrackList { return style.Repeat(columns.Get(), style.Fr(1)) })
		ui.Box().Style(tracks, style.Width(style.Fill), style.Gap(8)).Children(func() {
			for _, item := range items {
				row(item)
			}
		})
	default:
		ui.Column().Style(style.Width(style.Fill), style.Gap(1), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6), style.Background(style.Palette.Surface)).Children(func() {
			for i, item := range items {
				if i > 0 {
					ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
				}
				row(item)
			}
		})
	}
}

func renderRegistryCard(s *RegistryState, item models.ForgeSearchItem, endpoint string) {
	busy := s.Loading || !s.debounceDeadline.IsZero()
	t := s.Theme
	installed := false
	workspace, _ := s.currentWorkspace()
	if workspace != nil && workspace.ActiveLibraryID != nil {
		for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
			if mod.ForgeID != nil && *mod.ForgeID == uint64(item.ID) &&
				mod.ForgeKind != nil && *mod.ForgeKind == item.Kind {
				installed = true
				break
			}
		}
	}
	ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.MinHeight(94), style.NoShrink(true), style.Padding(16), style.Gap(10), style.Radius(t.Radius), style.Background(style.Palette.
		Surface), style.BorderWidth(1), style.BorderColor(style.Palette.
		Border)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(12), style.Align(style.Center)).Children(func() {
			registryAvatar(item.Name, item.Kind, item.Thumbnail, endpoint, 32)
			activate := ui.ButtonBase().Label(item.Name).Disabled(busy).DimDisabled(false).Tooltip(locales.RegistryActionsChooseVersion()).Style(style.Grow(1), style.MinWidth(0), style.Justify(style.Start))
			activate.Children(func() {
				ui.Text(item.Name).Style(style.FontSize(t.FontBody), style.FontWeight(600), style.MinWidth(0), style.Shrink(1), style.SingleLine(true), style.Ellipsis("…")).Tooltip(item.Name)
			})
			label, actionName := locales.RegistryActionsInstall(), locales.RegistryActionsInstallNamed(item.Name)
			if installed {
				label, actionName = locales.RegistryActionsReinstall(), locales.RegistryActionsReinstallNamed(item.Name)
			}
			install := libraryHeaderAction(label, icons.MaterialDownload, !installed, false).Label(actionName).Disabled(busy).DimDisabled(false)
			uiapp.JourneyTraceElement("registry.item."+item.Name, install)
			s.bindRegistryTrigger(activate, item, false)
			s.bindRegistryTrigger(install, item, true)
		})
		ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(0, 0, 0, 44), style.Gap(10)).Children(func() {
			if item.Teaser != nil && *item.Teaser != "" {
				ui.Text(*item.Teaser).Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted), style.Width(style.Fill), style.MinWidth(0), style.MaxLines(2), style.Overflow(style.ClipX)).Tooltip(*item.Teaser)
			}
			if item.Kind == models.ForgeKindAddon {
				ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {

					uiapp.MKBadge(t, locales.RegistryBadgeAddon())
					if item.ParentModName != nil && *item.ParentModName != "" {
						label := locales.RegistryBadgeExtends(*item.ParentModName)
						ui.Text(label).Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MinWidth(0), style.MaxWidth(style.Percent(
							100)), style.Shrink(1), style.Ellipsis("…")).Tooltip(label)
					}
				})
			}
		})
	})
}

type registryCompatibility uint8

const (
	registryCompatibilityUnknown registryCompatibility = iota
	registryCompatible
	registryIncompatible
)

func (v registryCompatibility) label() string {
	switch v {
	case registryCompatible:
		return locales.RegistryStatusSptCompatibleBadge()
	case registryIncompatible:
		return locales.RegistryStatusSptIncompatibleBadge()
	default:
		return locales.RegistryStatusSptUnknown()
	}
}

// A matching list constraint proves that a compatible release exists. The
// relationship is partial, so a missing match says nothing about older releases.
func (s *RegistryState) registryResultCompatibility(item models.ForgeSearchItem, activeSPTVersion string) registryCompatibility {
	if s.Results != nil {
		stale := s.Results.Mods.Stale
		if item.Kind == models.ForgeKindAddon {
			stale = s.Results.Addons.Stale
		}
		if !stale {
			for _, constraint := range item.SPTConstraints {
				if matches, _ := logic.MatchForgeVersionConstraint(constraint, activeSPTVersion); matches {
					return registryCompatible
				}
			}
		}
	}
	return registryItemCompatibility(item, s.Versions, activeSPTVersion)
}

func registryItemCompatibility(item models.ForgeSearchItem, page *models.ForgeVersionsPage, activeSPTVersion string) registryCompatibility {
	if page == nil || page.Stale || page.Kind != item.Kind || page.ItemID != item.ID || strings.TrimSpace(activeSPTVersion) == "" || len(page.Versions) == 0 {
		return registryCompatibilityUnknown
	}
	incompatible := 0
	unknown := false
	for _, version := range page.Versions {
		if version.SPTVersionConstraint == nil {
			unknown = true
			continue
		}
		compatible, known := logic.MatchForgeVersionConstraint(*version.SPTVersionConstraint, activeSPTVersion)
		if !known {
			unknown = true
			continue
		}
		if compatible {
			return registryCompatible
		}
		incompatible++
	}
	completeUnfilteredPage := page.SPTVersionFiltered != nil && !*page.SPTVersionFiltered &&
		page.Pagination.CurrentPage != nil && page.Pagination.LastPage != nil &&
		*page.Pagination.CurrentPage == 1 && *page.Pagination.LastPage == 1
	if completeUnfilteredPage && !unknown && incompatible == len(page.Versions) {
		return registryIncompatible
	}
	return registryCompatibilityUnknown
}

func init() {
	// Network images may not follow redirects to a different origin. The caller
	// also checks each initial URL against the configured Forge origin.
	netimage.SetClient(registryImageClient())
}

func registryImageClient() *http.Client {
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: registryImageTransport{},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 || len(via) == 0 || !sameRegistryOrigin(req.URL, via[0].URL) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

type registryImageTransport struct{}

func (registryImageTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if runtime.GOOS == "js" {
		// Fetch follows redirects itself, before Go can run CheckRedirect.
		req = req.Clone(req.Context())
		req.Header.Set("js.fetch:redirect", "error")
	}
	transport := http.DefaultTransport
	if testnetwork.Enabled() {
		transport = testnetwork.LoopbackOnlyTransport(transport)
	}
	return transport.RoundTrip(req)
}

func registryAvatar(name string, kind models.ForgeKind, thumbnail *string, endpoint string, size float32) {
	fallback := func() {
		background, foreground := style.Palette.SurfaceHover, style.Palette.TextMuted
		if kind == models.ForgeKindAddon {
			background, foreground = style.Palette.Accent.Alpha(.12), style.Palette.Accent
		}
		avatar := ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(4),
			style.Background(background), style.Align(style.Center), style.Justify(style.Center)).
			Label("registry.thumbnail.fallback").AccessHidden(true).Children(func() {
			ui.Icon(icons.MaterialExtension).Style(style.Width(size/2), style.Height(size/2), style.TextColor(foreground))
		})
		uiapp.JourneyTraceElementReady("registry.thumbnail."+name, avatar)
	}
	if thumbnail == nil || !allowedRegistryThumbnail(*thumbnail, endpoint) {
		fallback()
		return
	}
	source := netimage.Load(*thumbnail, netimage.Options{MaxSide: int(size * 3)})
	ui.Show(func() bool { return source.Get() != nil }, func() {
		image := ui.Image(source.Get).Fit(ui.Cover).Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(4)).
			Label(locales.RegistryA11yThumbnail(name))
		uiapp.JourneyTraceElementReady("registry.thumbnail."+name, image)
	}, fallback)
}

func safeRegistryPage(raw string) bool {
	link, err := url.Parse(raw)
	return err == nil && link.Hostname() != "" && link.User == nil &&
		(link.Scheme == "http" || link.Scheme == "https")
}

func allowedRegistryThumbnail(raw, endpoint string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	if u.Scheme == "https" && strings.EqualFold(u.Host, "files.sp-mod.com") {
		return true
	}
	base, err := url.Parse(endpoint)
	return err == nil && base.User == nil && base.Host != "" && sameRegistryOrigin(u, base)
}

func sameRegistryOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

func renderRegistryInspectorHeader(s *RegistryState, view *ui.Signal[registryPresentation]) {
	ui.Row().Style(style.Width(style.Fill), style.Height(44), style.NoShrink(true), style.Padding(4, 20), style.Align(style.Center), style.Gap(4)).Children(func() {
		ui.Text(func() string {
			detail := view.Get().detail
			if detail != nil {
				if s.ShellLayout {
					return locales.RegistryActionsInstallNamed(detail.Name)
				}
				if detail.Kind == models.ForgeKindAddon {
					return locales.RegistryDetailAddonHeading()
				}
			}
			return locales.RegistryDetailModHeading()
		}).Style(style.MinWidth(0), style.Grow(1), style.Shrink(1), style.SingleLine(true), style.Ellipsis("…"), style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
		if expanded := s.scroll.expanded; expanded != nil {
			caption := func() string {
				if expanded.Get() {
					return locales.RegistryDetailCollapse()
				}
				return locales.RegistryDetailExpand()
			}
			ui.ButtonBase().Label(caption).Expanded(expanded).Style(style.Height(28), style.Padding(4, 10), style.Align(style.Center), style.Gap(6), style.Radius(4), style.Hover(style.Background(style.Palette.SurfaceHover))).OnClick(func() { expanded.Set(!expanded.Peek()) }).Children(func() {
				ui.DynamicOn(expanded.Get, func(full bool) {
					icon := icons.MaterialOpenInFull
					if full {
						icon = icons.MaterialCloseFullscreen
					}
					ui.Icon(icon).Style(style.Width(14), style.Height(14)).AccessHidden(true)
				})
				ui.Text(caption).Style(style.FontSize(12))
			})
		}
		c := ui.Current()
		ui.DynamicOn(func() *models.ForgeDetail { return view.Get().detail }, func(d *models.ForgeDetail) {
			if d == nil || d.DetailURL == nil || !safeRegistryPage(*d.DetailURL) {
				return
			}
			target := *d.DetailURL
			more := registryToolButton(icons.MaterialMore, locales.LibraryCardMore(d.Name), 28, nil)
			more.PopoverMenuButton(func(menu *ui.Menu) {
				menu.Item(locales.RegistryActionsOpenInForge()).OnClick(func() { c.OpenURL(target) })
			}, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideBottom, Align: style.End}})
		})
		close := libraryControl(locales.RegistryDetailClose(), registryCloseIcon, false, false, false)
		uiapp.JourneyTraceElementReady("registry.detail-close", close)
		// A shown tooltip otherwise consumes the first Escape at the layer level.
		close.AutoFocus(ui.FocusOptions{PreventScroll: true}).
			OnShortcut(0, ui.KeyEscape, func() { s.dismissInspector(true) }).
			OnClick(func() { s.dismissInspector(false) })
	})
	ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
}

func renderRegistryInspector(s *RegistryState, workspace *models.LibraryWorkspace, scroll *ui.ScrollState, scrim ui.Element) {
	c := ui.Current()
	theme := registryThemeSnapshot()

	size := c.Size()
	pad := func() float32 {
		if size.Get().Width < 640 {
			return theme.Space(3)
		}
		return theme.Space(5)
	}
	// Keep the reading surface mounted but inert behind the version sheet.
	ui.ScrollView().TrackScroll(scroll).Disabled(s.scroll.sheet).DimDisabled(false).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.PaddingX(pad), style.PaddingY(pad)).Label(locales.RegistryA11yDetailContent()).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(theme.Space(4))).Children(func() { renderDetail(s, workspace) })
	})
	if s.Versions != nil && len(s.Versions.Versions) > 0 {
		renderVersionChooser(s, workspace, scrim, pad)
	}
	renderRegistryWarning(s, workspace)
}
