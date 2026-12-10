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
	"github.com/martes/modkeeper/uiapp/logic"
)

var (
	registryPreviousIcon = libraryIcon(`<path d="m15 18-6-6 6-6"/>`)
	registryNextIcon     = libraryIcon(`<path d="m9 18 6-6-6-6"/>`)
	registryDownloadIcon = libraryIcon(`<path d="M12 3v12m-4-4 4 4 4-4M5 16v4h14v-4"/>`)
	registryCloseIcon    = libraryIcon(`<path d="m6 6 12 12M18 6 6 18"/>`)
	registrySortOptions  = []libraryOption{{"Relevance", "Forge default"}, {"Name", "Name (A–Z)"}}
)

func renderRegistryToolbar(c *ui.Context, t uiapp.Theme, s *RegistryState, workspace *models.LibraryWorkspace) {
	theme := c.Theme()
	viewportWidth, _ := c.Size()
	searchWidth := float32(302)
	if viewportWidth < 700 {
		searchWidth = 338
	}
	panel := uiapp.MKPanel(c, t, func() {
		ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Label("Registry controls").Children(func() {
			if !s.TitlebarSearch {
				query := s.Query
				search := ui.SearchField(c, &query).MinWidth(192).Width(searchWidth).MaxWidth(searchWidth).Height(32).Grow(1).Label("Search Forge").Placeholder("Search mods and add-ons…")
				uiapp.JourneyTraceElementReady(c, "registry.search", search)
				if query != s.Query {
					s.setQueryLocked(query)
				}
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				version := activeSPTVersion(workspace)
				label := "SPT filter"
				if version != "" {
					label = "SPT " + version
				}
				badge := ui.Badge(c, label).TextColor(theme.Accent).Background(theme.Accent.Alpha(.10)).Border(1, theme.Accent.Alpha(.28)).Padding(4, 8)
				uiapp.JourneyTraceElementReady(c, "registry.spt-filter", badge)
				values := [...]string{"All", "Mods", "Add-ons"}
				labels := [...]string{"All items", "Mods", "Add-ons"}
				choice := 0
				for i, value := range values {
					if value == s.Kind {
						choice = i
					}
				}
				busy := s.Loading || time.Now().Before(s.RateLimitedUntil)
				parts := ui.SegmentedBase(c, &choice, len(values))
				parts.Track.Padding(2).Gap(2).Border(1, theme.Border).Radius(6).Label("Registry result type").Children(func() {
					for i, label := range labels {
						button := parts.Segment(i).Height(28).Padding(4, 9).Radius(4).Label(label).Disabled(busy)
						if i == choice {
							button.Background(theme.SurfaceHover)
						}
						button.Children(func() { ui.Text(c, label).FontSize(t.FontSmall).SingleLine() })
						uiapp.JourneyTraceElementReady(c, "registry.filter."+label, button)
					}
				})
				if !busy && parts.Track.Changed() && s.Kind != values[choice] {
					s.Kind = values[choice]
					if s.Page > 1 {
						s.Page = 1
						if s.debounceDeadline.IsZero() {
							s.search(c)
						}
					}
				}

			})
			if viewportWidth >= cardGridBreakpoint && s.ShellLayout {
				ui.Box(c).Grow(1).MinWidth(0)
			}
			ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
				libraryOptions(c, "Sort Registry results", librarySortIcon, &s.sortOpen, &s.Sort, registrySortOptions)
				ui.Row(c).Gap(2).Padding(2).Radius(6).Border(1, theme.Border).AlignItems(ui.Center).Shrink(0).Children(func() {
					for _, option := range libraryViews {
						control := libraryControl(c, option.label, option.icon, s.View == option.value, false, false).Size(28, 28)
						uiapp.JourneyTraceElement("registry.view."+option.value, control)
						if control.Clicked() {
							s.View = option.value
						}
					}
				})
				renderRegistryPager(c, t, s)
			})
		})
	}).Padding(8).Label("registry.toolbar.panel")
	uiapp.JourneyTraceElementReady(c, "registry.toolbar", panel)
}

func renderRegistryPager(c *ui.Context, t uiapp.Theme, s *RegistryState) {
	last, lastKnown := uint32(1), true
	if s.Results != nil {
		if s.hasCurrentPaginationBounds() {
			last, lastKnown = registryResultsLastPage(s.Results)
		} else {
			last, lastKnown = 0, false
		}
	}
	total := uint32(0)
	if s.Results != nil {
		mods, addons := s.Results.Mods, s.Results.Addons
		total = value(mods.Pagination.Total, 0) + value(addons.Pagination.Total, 0)
	}
	page := max(s.Page, 1)
	if libraryControl(c, "Previous page", registryPreviousIcon, false, false, s.Loading || page <= 1).Clicked() {
		s.Page = page - 1
		s.search(c)
	}
	pageLabel := fmt.Sprintf("Page %d of %d", page, last)
	if s.Results != nil && !lastKnown {
		pageLabel = fmt.Sprintf("Page %d of ?", page)
	}
	ui.Text(c, pageLabel).FontSize(t.FontSmall).SingleLine()
	next := libraryControl(c, "Next page", registryNextIcon, false, false, s.Loading || s.Results == nil || lastKnown && uint32(page) >= last)
	uiapp.JourneyTraceElementReady(c, "registry.next-page", next)
	if next.Clicked() {
		s.Page = page + 1
		s.search(c)
	}
	if total > 0 {
		ui.Text(c, fmt.Sprintf("(%d)", total)).FontSize(t.FontSmall).TextColor(c.Theme().TextMuted).SingleLine()
	}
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
			e.Tooltip(item.Name + " — " + teaser)
		}
		subtitle := teaser
		if item.Kind == models.ForgeKindAddon && item.ParentModName != nil && *item.ParentModName != "" {
			subtitle = "Extends " + *item.ParentModName
		}
		kind := "Mod"
		if item.Kind == models.ForgeKindAddon {
			kind = "Add-on"
			if item.IsDetached != nil && *item.IsDetached {
				kind = "Standalone"
			}
		}
		label := func() {
			ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, item.Name).FontSize(t.FontBody).SingleLine().MinWidth(0)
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
							ui.Text(c, subtitle).FontSize(11).TextColor(theme.TextMuted).SingleLine().MinWidth(0).Shrink(1)
						}
						compatibility, color := registryItemCompatibility(item, s.Versions, sptVersion), theme.TextMuted
						if compatibility == "SPT Compatible" {
							color = theme.Accent
						} else if compatibility == "SPT Incompatible" {
							color = theme.Danger
						}
						ui.Box(c).Size(6, 6).Radius(3).Background(color).Shrink(0)
						ui.Text(c, compatibility).FontSize(11).TextColor(color).SingleLine().Shrink(0)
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
	installLabel := "Install"
	workspace, _ := s.currentWorkspace()
	if workspace != nil && workspace.ActiveLibraryID != nil {
		for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
			if mod.ForgeID != nil && *mod.ForgeID == uint64(item.ID) &&
				mod.ForgeKind != nil && *mod.ForgeKind == item.Kind {
				installLabel = "Reinstall"
				break
			}
		}
	}
	ui.Column(c).FillWidth().MinWidth(0).MinHeight(94).Shrink(0).Padding(16).Gap(8).Radius(t.Radius).
		Background(theme.Surface).Border(1, theme.Border).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(9).AlignItems(ui.Center).Children(func() {
			registryAvatar(c, item.Name, item.Kind, item.Thumbnail, endpoint, 32)
			activate := ui.ButtonBase(c).Label(item.Name).Tooltip("Choose install version").Grow(1).MinWidth(0).Justify(ui.Start)
			activate.Children(func() {
				ui.Text(c, item.Name).FontSize(t.FontBody).FontWeight(600).MinWidth(0).
					Shrink(1).SingleLine().Ellipsis("…").Tooltip(item.Name)
			})
			install := libraryHeaderAction(c, installLabel, registryDownloadIcon, installLabel == "Install", false).Label(installLabel + " " + item.Name)
			uiapp.JourneyTraceElement("registry.item."+item.Name, install)
			if activate.Clicked() || install.Clicked() {
				s.open(c, item)
			}
		})
		if item.Teaser != nil && *item.Teaser != "" {
			ui.Text(c, *item.Teaser).FontSize(t.FontSmall).TextColor(theme.TextMuted).Margin(0, 0, 0, 44).FillWidth().MinWidth(0)
		}
		ui.Row(c).FillWidth().Wrap().Gap(8).Margin(0, 0, 0, 44).AlignItems(ui.Center).Children(func() {
			if item.Kind == models.ForgeKindAddon {
				uiapp.MKBadge(c, t, "Add-on")
				if item.ParentModName != nil && *item.ParentModName != "" {
					ui.Text(c, "Extends "+*item.ParentModName).FontSize(t.FontSmall).TextColor(theme.TextMuted)
				}
			}
			if sptVersion != "" {
				ui.Text(c, registryItemCompatibility(item, s.Versions, sptVersion)).FontSize(t.FontSmall).TextColor(theme.TextMuted)
			}
			if item.DetailURL != nil && safeRegistryPage(*item.DetailURL) {
				ui.Link(c, "Open in Forge", *item.DetailURL).FontSize(t.FontSmall)
			}
		})
	})
}

func registryItemCompatibility(item models.ForgeSearchItem, page *models.ForgeVersionsPage, activeSPTVersion string) string {
	if page == nil || page.Stale || page.Kind != item.Kind || page.ItemID != item.ID || strings.TrimSpace(activeSPTVersion) == "" || len(page.Versions) == 0 {
		return "Compatibility unknown"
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
			return "SPT Compatible"
		}
		incompatible++
	}
	completeUnfilteredPage := page.SPTVersionFiltered != nil && !*page.SPTVersionFiltered &&
		page.Pagination.CurrentPage != nil && page.Pagination.LastPage != nil &&
		*page.Pagination.CurrentPage == 1 && *page.Pagination.LastPage == 1
	if completeUnfilteredPage && !unknown && incompatible == len(page.Versions) {
		return "SPT Incompatible"
	}
	return "Compatibility unknown"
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
			image := ui.Image(c, src).Size(size, size).Shrink(0).Radius(4).Fit(ui.Cover).Label("registry.thumbnail.image")
			uiapp.JourneyTraceElementReady(c, "registry.thumbnail."+name, image)
			return
		}
	}
	theme := c.Theme()
	letter := "?"
	if runes := []rune(name); len(runes) > 0 {
		letter = strings.ToUpper(string(runes[0]))
	}
	background, foreground := theme.SurfaceHover, theme.TextMuted
	if kind == models.ForgeKindAddon {
		background, foreground = theme.Accent.Alpha(.12), theme.Accent
	}
	avatar := ui.Box(c).Size(size, size).Shrink(0).Radius(4).Background(background).Center().Label("registry.thumbnail.fallback").Children(func() {
		ui.Text(c, letter).FontSize(size * .58).TextColor(foreground)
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
		kind := "MOD DETAILS"
		if s.Detail.Kind == models.ForgeKindAddon {
			kind = "ADD-ON DETAILS"
		}
		if s.ShellLayout {
			kind = "Install " + s.Detail.Name
		}
		ui.Text(c, kind).FontSize(s.Theme.FontSmall).FontWeight(600).TextColor(theme.TextMuted)
		close := libraryControl(c, "Close details", registryCloseIcon, false, false, false)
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
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Padding(pad).Label("Registry detail content").Children(func() {
			ui.Column(c).FillWidth().Gap(theme.Space(5)).Children(func() { renderDetail(c, s, workspace) })
		})
		renderRegistryWarning(c, s, workspace)
	}
}
