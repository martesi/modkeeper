package screens

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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

func (s *RegistryState) renderSPTFilter(t uiapp.Theme, activeVersion, endpoint string, revision *ui.Signal[uint64]) {
	s.mu.Lock()
	filter := &s.sptFilter
	if filter.endpoint != endpoint {
		*filter = registrySPTFilter{endpoint: endpoint, request: filter.request + 1}
	}
	selection := filter.selection
	limited := time.Now().Before(s.RateLimitedUntil)
	s.mu.Unlock()
	value, open := ui.NewSignal(selection), ui.NewSignal(false)
	picker := ui.SelectBaseOpen(value, open)
	coolingDown := ui.NewSignal(limited)
	ui.Watch(revision.Get, func(_, _ uint64) {
		s.mu.Lock()
		active := time.Now().Before(s.RateLimitedUntil)
		s.mu.Unlock()
		coolingDown.Set(active)
	})
	label := func() string {
		if effective := registryBrowseVersion(value.Get(), activeVersion); effective != "" {
			return locales.RegistryBadgeSpt(effective)
		}
		if value.Get() == registryAllSPTVersions {
			return locales.RegistryToolbarSptAll()
		}
		return locales.RegistryToolbarSptLibrary()
	}
	trigger := picker.Trigger.Style(style.Height(28), style.Padding(0, 10), style.Gap(6), style.NoShrink(true),
		style.Align(style.Center), style.Radius(6), style.Background(style.Palette.Surface),
		style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Hover(style.Background(style.Palette.SurfaceHover)),
		style.Focused(style.BorderColor(style.Palette.Accent))).
		Label(locales.RegistryToolbarSptFilterLabel()).Value(label).Tooltip(locales.RegistryToolbarSptFilterHelp()).
		Disabled(coolingDown.Get)
	trigger.Children(func() {
		ui.Icon(icons.MaterialSell).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Accent))
		ui.Text(label).Style(style.FontSize(t.FontSmall), style.FontWeight(500), style.SingleLine(true))
		ui.Icon(selectChevronIcon).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted))
	})
	trigger.OnChange(func() {
		s.change(func() {
			filter.selection = value.Peek()
			s.debounceDeadline = time.Time{}
			s.search()
		})
	})
	ui.Watch(open.Get, func(shown, _ bool) {
		if !shown {
			return
		}
		s.change(func() {
			if filter.versions == nil && !filter.loading {
				s.loadSPTVersions()
			}
		})
	})
	picker.Popup(func(panel ui.Element) {
		panel.Style(style.Padding(4), style.MinWidth(190), style.Radius(6), style.BorderWidth(1),
			style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface))
		ui.ScrollView().Style(style.MaxHeight(320)).Children(func() {
			ui.Dynamic(func() {
				_ = revision.Get()
				s.mu.Lock()
				defer s.mu.Unlock()
				option := func(selection, label string) {
					row := picker.Item(selection).Label(label).Style(style.Padding(6, 10), style.Radius(4),
						style.Focused(style.TextColor(style.Palette.AccentText), style.Background(style.Palette.Accent)))
					row.Children(func() { ui.Text(label).Style(style.FontSize(t.FontSmall), style.SingleLine(true)) })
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
					ui.Text(locales.RegistryToolbarSptLoading()).Style(style.Padding(6, 10), style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
				case filter.failed:
					ui.Text(locales.RegistryToolbarSptUnavailable()).Style(style.Padding(6, 10), style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
				}
				ui.Text(locales.RegistryToolbarSptFilterHelp()).Style(style.Padding(6, 10), style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
			})
		})
	})
	uiapp.JourneyTraceElementReady("registry.spt-filter", trigger)
}

func (s *RegistryState) loadSPTVersions() {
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
		s.Refresh()
	}()
}
