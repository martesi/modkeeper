package screens

import (
	"fmt"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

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

func renderRegistryToolbar(c *ui.Context, t uiapp.Theme, s *RegistryState, workspace *models.LibraryWorkspace) {
	theme := c.Theme()
	viewportWidth, _ := c.Size()
	searchWidth := float32(302)
	if viewportWidth < 700 {
		searchWidth = 338
	}
	panel := uiapp.MKPanel(c, t, func() {
		ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			if !s.TitlebarSearch {
				query := s.Query
				search := ui.SearchField(c, &query).MinWidth(192).Width(searchWidth).MaxWidth(searchWidth).Height(32).Grow(1).Label(locales.RegistrySearchLabel()).Placeholder(locales.RegistrySearchPlaceholder())
				uiapp.JourneyTraceElementReady(c, "registry.search", search)
				if query != s.Query {
					s.setQueryLocked(query)
				}
			}
			s.renderSPTFilter(c, t, activeSPTVersion(workspace), strings.TrimSpace(workspace.Settings.ForgeEndpoint))

			if viewportWidth >= cardGridBreakpoint && s.ShellLayout {
				ui.Box(c).Grow(1).MinWidth(0)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				sort := libraryOptions(c, locales.RegistryToolbarSortLabel(), icons.MaterialSort, &s.sortOpen, &s.Sort, []libraryOption{
					{"Relevance", locales.RegistryToolbarSortForgeDefault()},
					{"Name", locales.RegistryToolbarSortName()},
				})
				sort.Border(1, theme.Border)
				if !s.sortOpen && !sort.Hovered() {
					sort.Background(theme.Surface)
				}
				ui.Row(c).Gap(2).Padding(1).Radius(6).Background(theme.SurfaceHover).Border(1, theme.Border).AlignItems(ui.Center).Shrink(0).Children(func() {
					for _, option := range registryViews {
						control := registryToolButton(c, option.icon, option.label(), 28, s.View == option.value, false)
						uiapp.JourneyTraceElement("registry.view."+option.value, control)
						if control.Clicked() {
							s.View = option.value
						}
					}
				})
				renderRegistryPager(c, t, s)
			})
		})
	}).Padding(8).Role(ui.RoleGroup).Label(locales.RegistryA11yControls())
	uiapp.JourneyTraceElementReady(c, "registry.toolbar", panel)
}

func registryToolButton(c *ui.Context, icon *ui.SVG, label string, width float32, selected, disabled bool) ui.Element {
	theme := c.Theme()
	button := ui.ButtonBase(c).Label(label).Tooltip(label).Selected(selected).Disabled(disabled).
		Size(width, 28).Shrink(0).Radius(4).Center()
	ink := theme.TextMuted
	if selected {
		button.Background(theme.Surface).Border(1, theme.Border)
		ink = theme.Accent
	} else if button.Hovered() && !disabled {
		button.Background(theme.SurfaceHover)
	}
	if disabled {
		ink = ink.Alpha(.65)
	}
	button.Children(func() { ui.Icon(c, icon).Size(16, 16).TextColor(ink) })
	return button
}

func renderRegistryPager(c *ui.Context, t uiapp.Theme, s *RegistryState) {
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
	theme := c.Theme()
	ui.Row(c).Height(32).Padding(0, 10).Gap(4).AlignItems(ui.Center).Shrink(0).
		Background(theme.Surface).Border(1, theme.Border).Radius(6).Children(func() {
		previous := registryToolButton(c, icons.MaterialPrevious, locales.RegistryToolbarPrevPage(), 16, false, !canPrevious)
		uiapp.JourneyTraceElementReady(c, "registry.previous-page", previous)
		if canPrevious && previous.Clicked() {
			s.Page = page - 1
			s.search(c)
		}
		pageLabel := locales.RegistryToolbarPageInfo(page, int(last))
		if s.Results != nil && !lastKnown {
			pageLabel = locales.RegistryToolbarUnknownPageInfo(page)
		}
		ui.Text(c, pageLabel).FontSize(t.FontSmall).FontWeight(500).SingleLine().Padding(0, 4)
		next := registryToolButton(c, icons.MaterialNext, locales.RegistryToolbarNextPage(), 16, false, !canNext)
		uiapp.JourneyTraceElementReady(c, "registry.next-page", next)
		if canNext && next.Clicked() {
			s.Page = page + 1
			s.search(c)
		}
	})
}

func renderRegistryItems(c *ui.Context, s *RegistryState, items []models.ForgeSearchItem) {
	t, theme := s.Theme, c.Theme()
	endpoint, sptVersion := "", ""
	if workspace, err := s.currentWorkspace(); err == nil && workspace != nil {
		endpoint = workspace.Settings.ForgeEndpoint
		sptVersion = activeSPTVersion(workspace)
	}
	if s.ShellLayout {
		width, _ := c.Size()
		if s.Detail != nil {
			width *= .55
		}
		cardLayout(c, s.View, width).Children(func() {
			for _, item := range items {
				renderRegistryCard(c.Key(fmt.Sprintf("%s-%d", item.Kind, item.ID)), s, item, endpoint, sptVersion)
			}
		})
		return
	}
	row := func(item models.ForgeSearchItem) {
		selected := s.SelectedItem != nil && s.SelectedItem.Kind == item.Kind && s.SelectedItem.ID == item.ID
		e := ui.ButtonBase(c).Label(item.Name).FillWidth().Shrink(0).MinWidth(0)
		uiapp.JourneyTraceElement("registry.item."+item.Name, e)
		if e.Clicked() {
			s.open(c, item)
		}
		switch s.View {
		case "grid":
			e.Height(70).Radius(8).Padding(8, 10)
		default:
			e.Height(36).Padding(4, 8)
		}
		if selected {
			e.Background(theme.SurfaceHover).Border(1, theme.Accent.Alpha(.55))
		} else if s.View != "list" {
			e.Background(theme.Surface).Border(1, theme.Border)
		}
		if !selected && e.Hovered() {
			e.Background(theme.SurfaceHover)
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
			ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, item.Name).FontSize(t.FontBody).SingleLine().MinWidth(0).Shrink(1).Ellipsis("…")
				ui.Badge(c, kind).Shrink(0).FontSize(10).Padding(1, 4)
			})
		}
		e.Children(func() {
			size := float32(24)
			if s.View == "grid" {
				size = 32
			}
			ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				registryAvatar(c, item.Name, item.Kind, item.Thumbnail, endpoint, size)
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					label()
					ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
						if subtitle != "" {
							ui.Text(c, subtitle).FontSize(11).TextColor(theme.TextMuted).SingleLine().MinWidth(0).Shrink(1).Ellipsis("…")
						}
						compatibility := s.registryResultCompatibility(item, sptVersion)
						if compatibility == registryCompatibilityUnknown {
							return
						}
						color := theme.TextMuted
						if compatibility == registryCompatible {
							color = theme.Accent
						} else if compatibility == registryIncompatible {
							color = theme.Danger
						}
						ui.Box(c).Size(6, 6).Radius(3).Background(color).Shrink(0)
						ui.Text(c, compatibility.label()).FontSize(11).TextColor(color).SingleLine().Shrink(0)
					})
				})
			})
		})
	}
	switch s.View {
	case "grid":
		width, _ := c.Size()
		if s.Detail != nil {
			viewport, _ := c.Size()
			width -= viewport*.45 + 8
		}
		ui.Grid(c).Columns(max(1, int((width+8)/228))).FillWidth().Gap(8).Children(func() {
			for _, item := range items {
				row(item)
			}
		})
	default:
		ui.Column(c).FillWidth().Gap(1).Border(1, theme.Border).Radius(6).Background(theme.Surface).Children(func() {
			for i, item := range items {
				if i > 0 {
					ui.Box(c).FillWidth().Height(1).Background(theme.Border)
				}
				row(item)
			}
		})
	}
}

func renderRegistryCard(c *ui.Context, s *RegistryState, item models.ForgeSearchItem, endpoint, sptVersion string) {
	theme, t := c.Theme(), s.Theme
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
	ui.Column(c).FillWidth().MinWidth(0).MinHeight(94).Shrink(0).Padding(16).Gap(10).Radius(t.Radius).
		Background(theme.Surface).Border(1, theme.Border).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
			registryAvatar(c, item.Name, item.Kind, item.Thumbnail, endpoint, 32)
			activate := ui.ButtonBase(c).Label(item.Name).Tooltip(locales.RegistryActionsChooseVersion()).Grow(1).MinWidth(0).Justify(ui.Start)
			activate.Children(func() {
				ui.Text(c, item.Name).FontSize(t.FontBody).FontWeight(600).MinWidth(0).
					Shrink(1).SingleLine().Ellipsis("…").Tooltip(item.Name)
			})
			label, actionName := locales.RegistryActionsInstall(), locales.RegistryActionsInstallNamed(item.Name)
			if installed {
				label, actionName = locales.RegistryActionsReinstall(), locales.RegistryActionsReinstallNamed(item.Name)
			}
			install := libraryHeaderAction(c, label, icons.MaterialDownload, !installed, false).Label(actionName)
			uiapp.JourneyTraceElement("registry.item."+item.Name, install)
			if activate.Clicked() || install.Clicked() {
				s.open(c, item)
			}
		})
		ui.Column(c).FillWidth().MinWidth(0).Padding(0, 0, 0, 44).Gap(10).Children(func() {
			if item.Teaser != nil && *item.Teaser != "" {
				ui.Text(c, *item.Teaser).FontSize(t.FontSmall).TextColor(theme.TextMuted).FillWidth().MinWidth(0).
					MaxLines(2).ClipX().Tooltip(*item.Teaser)
			}
			ui.Row(c).FillWidth().MinWidth(0).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				if item.Kind == models.ForgeKindAddon {
					uiapp.MKBadge(c, t, locales.RegistryBadgeAddon())
					if item.ParentModName != nil && *item.ParentModName != "" {
						label := locales.RegistryBadgeExtends(*item.ParentModName)
						ui.Text(c, label).FontSize(t.FontSmall).TextColor(theme.TextMuted).
							SingleLine().MinWidth(0).MaxWidthPercent(100).Shrink(1).Ellipsis("…").Tooltip(label)
					}
				}
				if compatibility := s.registryResultCompatibility(item, sptVersion); compatibility != registryCompatibilityUnknown {
					ui.Text(c, compatibility.label()).FontSize(t.FontSmall).TextColor(theme.TextMuted)
				}
				if item.DetailURL != nil && safeRegistryPage(*item.DetailURL) {
					ui.Link(c, locales.RegistryActionsOpenInForge(), *item.DetailURL).FontSize(t.FontSmall)
				}
			})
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

func registryAvatar(c *ui.Context, name string, kind models.ForgeKind, thumbnail *string, endpoint string, size float32) {
	if thumbnail != nil && allowedRegistryThumbnail(*thumbnail, endpoint) {
		if src, _ := netimage.Load(c, *thumbnail, netimage.Options{MaxSide: int(size * 3)}); src != nil {
			image := ui.Image(c, src).Size(size, size).Shrink(0).Radius(4).Fit(ui.Cover).Label(locales.RegistryA11yThumbnail(name))
			uiapp.JourneyTraceElementReady(c, "registry.thumbnail."+name, image)
			return
		}
	}
	theme := c.Theme()
	background, foreground := theme.SurfaceHover, theme.TextMuted
	if kind == models.ForgeKindAddon {
		background, foreground = theme.Accent.Alpha(.12), theme.Accent
	}
	avatar := ui.Box(c).Size(size, size).Shrink(0).Radius(4).Background(background).Center().Label("registry.thumbnail.fallback").AccessHidden(true).Children(func() {
		ui.Icon(c, icons.MaterialExtension).Size(size/2, size/2).TextColor(foreground)
	})
	uiapp.JourneyTraceElementReady(c, "registry.thumbnail."+name, avatar)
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

func renderRegistryInspector(c *ui.Context, s *RegistryState, workspace *models.LibraryWorkspace) {
	theme := c.Theme()
	ui.Row(c).FillWidth().Height(44).Shrink(0).Padding(4, 12).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
		kind := locales.RegistryDetailModHeading()
		if s.Detail.Kind == models.ForgeKindAddon {
			kind = locales.RegistryDetailAddonHeading()
		}
		if s.ShellLayout {
			kind = locales.RegistryActionsInstallNamed(s.Detail.Name)
		}
		ui.Text(c, kind).FontSize(s.Theme.FontSmall).FontWeight(600).TextColor(theme.TextMuted)
		close := libraryControl(c, locales.RegistryDetailClose(), registryCloseIcon, false, false, false)
		uiapp.JourneyTraceElementReady(c, "registry.detail-close", close)
		if close.Clicked() {
			s.clearInspector()
			return
		}
	})
	ui.Box(c).FillWidth().Height(1).Background(theme.Border)
	if s.Detail != nil {
		// The browser inspector spaces its detail sections with space-y-5 and
		// pads the scroll area with p-3 below the small breakpoint and p-4 at
		// and above it. Use the shared spacing steps so the rhythm follows the
		// theme instead of hard-coded screenshot offsets.
		pad := theme.Space(3)
		if width, _ := c.Size(); width >= 640 {
			pad = theme.Space(4)
		}
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Padding(pad).Label(locales.RegistryA11yDetailContent()).Children(func() {
			ui.Column(c).FillWidth().Gap(theme.Space(5)).Children(func() { renderDetail(c, s, workspace) })
		})
		renderRegistryWarning(c, s, workspace)
	}
}
