package uiapp

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/locales"
)

func (m *rootModel) view(window *mygo.Window) {
	m.mu.RLock()
	screens := m.screens
	m.mu.RUnlock()
	if screens.SetWindowEffects != nil {
		screens.SetWindowEffects(m.windowEffects)
	}
	if screens.SyncSessionState != nil {
		ui.Effect(func() {
			_ = m.revision.Get()
			screens.SyncSessionState(m.state)
		})
	}
	applyMyGoTheme(m.theme)
	content := func(destination MKDestination, origin ShellContentOrigin) {
		if destination != MKRegistry {
			JourneyTraceClear("registry.detail-close")
		}
		ui.DynamicOn(func() string {
			_ = m.revision.Get()
			m.mu.RLock()
			defer m.mu.RUnlock()
			return m.dropError
		}, func(dropError string) {
			if dropError != "" {
				ui.Text(locales.CommonArchiveDropRejected(dropError)).Style(s.TextColor(color(m.theme.Danger)))
			}
		})
		if m.configWarning != "" {
			ui.Text(locales.CommonWarningDetail(m.configWarning)).Style(s.TextColor(color(m.theme.Warning)))
		}
		if screens.ManageActivationStatus != nil {
			ui.Show(func() bool { return !m.showManage.Get() }, screens.ManageActivationStatus)
		}
		switch destination {
		case MKLibrary:
			if screens.Library != nil {
				screens.Library(m.theme)
			}
		case MKRegistry:
			if screens.Registry != nil {
				screens.Registry(m.theme, origin)
			}
		case MKTasks:
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Label(locales.TaskCenterContent()).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
					ui.Column().Style(s.Width(896), s.MaxWidth(s.Percent(100)), s.MinWidth(0)).Label(locales.TaskCenterPage()).Children(func() {
						if screens.TaskCenter != nil {
							screens.TaskCenter()
						} else {
							MKEmptyState(m.theme, locales.TaskCenterTitle(), locales.TasksLoadFailed())
						}
					})
				})
			})
		case MKSettings:
			if screens.Settings != nil {
				screens.Settings(m.theme)
			} else {
				MKEmptyState(m.theme, locales.SettingsUnavailable(), locales.SettingsLoadFailed())
			}
		}
	}
	MKShellView(MKShellOptions{
		Theme: m.theme, Window: window, showBackdrop: m.showBackdrop,
		NavigationCollapsed: &m.navigationCollapsed,
		SearchShortcut:      true,
		searchBlocked:       m.showManage.Peek,
		ContentTopAligned:   true,
		ContentFullWidth:    true,
		OnNavigate:          m.destination.Set,
		page:                m.destination,
		pageContent:         content,
		pageSearch: func(destination MKDestination, options *MKShellOptions) {
			switch destination {
			case MKLibrary:
				if screens.LibrarySearchQuery != nil {
					m.searchQuery = screens.LibrarySearchQuery()
				}
				options.SearchValue = &m.searchQuery
				options.SearchPlaceholder = locales.LibraryToolbarSearchPlaceholder()
				options.OnSearchChange = screens.SetSearchQuery
			case MKRegistry:
				options.SearchValue = &m.registrySearchQuery
				options.SearchPlaceholder = locales.RegistrySearchPlaceholder()
				options.OnSearchChange = screens.SetRegistrySearchQuery
				options.OnSubmitSearch = screens.SubmitRegistrySearch
			}
		},
	})
	m.manageDialog()
	ui.Effect(func() {
		destination := m.destination.Get()
		JourneyTrace("root", map[string]any{
			"destination": string(destination),
			"manageOpen":  m.showManage.Get(),
			"tasksOpen":   destination == MKTasks,
		})
	})
}

func applyMyGoTheme(theme Theme) {
	c := ui.Current()
	c.SetTheme(MKMyGoTheme(theme))
}
