package screens

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
)

const registryAllSPTVersions = "all"

type registrySPTFilter struct {
	selection string
	endpoint  string
	versions  []string
	loading   bool
	failed    bool
	wasOpen   bool
	request   uint64
}

func registryBrowseVersion(selection, active string) string {
	switch selection {
	case "":
		return active
	case registryAllSPTVersions:
		return ""
	default:
		return selection
	}
}

func (s *RegistryState) renderSPTFilter(c *ui.Context, t uiapp.Theme, activeVersion, endpoint string) {
	filter := &s.sptFilter
	if filter.endpoint != endpoint {
		*filter = registrySPTFilter{endpoint: endpoint, request: filter.request + 1}
	}
	value := filter.selection
	picker := ui.SelectBase(c, &value)
	theme := c.Theme()
	label := locales.RegistryToolbarSptLibrary()
	if effective := registryBrowseVersion(value, activeVersion); effective != "" {
		label = locales.RegistryBadgeSpt(effective)
	} else if value == registryAllSPTVersions {
		label = locales.RegistryToolbarSptAll()
	}
	trigger := picker.Trigger.Height(28).Padding(0, 10).Gap(6).Shrink(0).AlignItems(ui.Center).
		Radius(6).Background(theme.Surface).Border(1, theme.Border).
		Label(locales.RegistryToolbarSptFilterLabel()).Value(label).Tooltip(locales.RegistryToolbarSptFilterHelp()).
		Disabled(time.Now().Before(s.RateLimitedUntil))
	if trigger.Hovered() {
		trigger.Background(theme.SurfaceHover)
	}
	if trigger.Focused() {
		trigger.BorderColor(theme.Accent)
	}
	trigger.Children(func() {
		ui.Icon(c, icons.MaterialSell).Size(14, 14).TextColor(theme.Accent)
		ui.Text(c, label).FontSize(t.FontSmall).FontWeight(500).SingleLine()
		ui.Icon(c, selectChevronIcon).Size(12, 12).TextColor(theme.TextMuted)
	})
	if picker.Open() && !filter.wasOpen && filter.versions == nil && !filter.loading {
		s.loadSPTVersions(c)
	}
	filter.wasOpen = picker.Open()
	picker.Popup(func(panel ui.Element) {
		panel.Padding(4).MinWidth(190).Radius(6).Border(1, theme.Border).Background(theme.Surface)
		ui.Scroll(c).MaxHeight(320).Children(func() {
			option := func(selection, label string) {
				row := picker.Item(selection).Label(label).Padding(6, 10).Radius(4)
				if row.Highlighted() {
					row.TextColor(theme.AccentText).Background(theme.Accent)
				}
				row.Children(func() { ui.Text(c, label).FontSize(t.FontSmall).SingleLine() })
			}
			option("", locales.RegistryToolbarSptLibrary())
			option(registryAllSPTVersions, locales.RegistryToolbarSptAll())
			for _, version := range filter.versions {
				option(version, locales.RegistryBadgeSpt(version))
			}
			if activeVersion != "" && !slices.Contains(filter.versions, activeVersion) && activeVersion != registryAllSPTVersions {
				option(activeVersion, locales.RegistryBadgeSpt(activeVersion))
			}
			switch {
			case filter.loading:
				ui.Text(c, locales.RegistryToolbarSptLoading()).Padding(6, 10).FontSize(t.FontSmall).TextColor(theme.TextMuted)
			case filter.failed:
				ui.Text(c, locales.RegistryToolbarSptUnavailable()).Padding(6, 10).FontSize(t.FontSmall).TextColor(theme.TextMuted)
			}
			ui.Text(c, locales.RegistryToolbarSptFilterHelp()).Padding(6, 10).FontSize(t.FontSmall).TextColor(theme.TextMuted)
		})
	})
	uiapp.JourneyTraceElementReady(c, "registry.spt-filter", trigger)
	if value != filter.selection {
		filter.selection = value
		s.debounceDeadline = time.Time{}
		s.search(c)
	}
}

func (s *RegistryState) loadSPTVersions(c *ui.Context) {
	filter := &s.sptFilter
	provider, ok := s.Backend.(uiapp.RegistrySPTVersionsProvider)
	if !ok {
		filter.failed = true
		return
	}
	filter.loading, filter.failed = true, false
	filter.request++
	request := filter.request
	done := s.beginAsyncWork()
	go func() {
		defer done()
		versions, err := provider.ForgeSPTVersions()
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.sptFilter.request != request {
			return
		}
		s.sptFilter.loading = false
		if err != nil {
			s.sptFilter.failed = true
		} else {
			s.sptFilter.versions = slices.DeleteFunc(versions, func(version string) bool {
				return strings.TrimSpace(version) == "" || version == registryAllSPTVersions
			})
		}
		c.Invalidate()
	}()
}
