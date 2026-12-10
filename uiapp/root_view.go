package uiapp

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/locales"
)

func (m *rootModel) view(c *ui.Context, window *mygo.Window) {
	m.mu.RLock()
	screens := m.screens
	dropError := m.dropError
	m.mu.RUnlock()
	if screens.SyncSessionState != nil {
		screens.SyncSessionState(m.state)
	}
	applyMyGoTheme(c, m.theme)
	registryRendered := false
	content := func(c *ui.Context) {
		if dropError != "" {
			ui.Text(c, locales.CommonArchiveDropRejected(dropError)).TextColor(color(m.theme.Danger))
		}
		if m.configWarning != "" {
			ui.Text(c, locales.CommonWarningDetail(m.configWarning)).TextColor(color(m.theme.Warning))
		}
		if !m.showManage && screens.ManageActivationStatus != nil {
			screens.ManageActivationStatus(c)
		}
		switch m.destination {
		case MKLibrary:
			if screens.Library != nil {
				screens.Library(c, m.theme)
			}
		case MKRegistry:
			if screens.Registry != nil {
				registryRendered = true
				screens.Registry(c, m.theme)
			}
		case MKTasks:
			ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Label(locales.TaskCenterContent()).Children(func() {
				ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
					ui.Column(c).Width(896).MaxWidthPercent(100).MinWidth(0).Label(locales.TaskCenterPage()).Children(func() {
						if screens.TaskCenter != nil {
							screens.TaskCenter(c)
						} else {
							MKEmptyState(c, m.theme, locales.TaskCenterTitle(), locales.TasksLoadFailed())
						}
					})
				})
			})
		case MKSettings:
			if screens.Settings != nil {
				screens.Settings(c, m.theme)
			} else {
				MKEmptyState(c, m.theme, locales.SettingsUnavailable(), locales.SettingsLoadFailed())
			}
		}
	}
	var searchValue *string
	var onSearchChange func(string)
	var onSearch func(*ui.Context, string)
	searchPlaceholder := ""
	switch m.destination {
	case MKLibrary:
		if screens.LibrarySearchQuery != nil {
			m.searchQuery = screens.LibrarySearchQuery()
		}
		searchValue = &m.searchQuery
		searchPlaceholder = locales.LibraryToolbarSearchPlaceholder()
		onSearchChange = screens.SetSearchQuery
	case MKRegistry:
		searchValue = &m.registrySearchQuery
		searchPlaceholder = locales.RegistrySearchPlaceholder()
		onSearchChange = screens.SetRegistrySearchQuery
		onSearch = screens.SubmitRegistrySearch
	}
	MKShellView(c, MKShellOptions{
		Theme: m.theme, Selected: m.destination, Window: window,
		NavigationCollapsed: &m.navigationCollapsed,
		SearchPlaceholder:   searchPlaceholder,
		SearchValue:         searchValue,
		OnSearchChange:      onSearchChange,
		OnSubmitSearch:      onSearch,
		SearchShortcut:      !m.showManage,
		ContentTopAligned:   true,
		ContentFullWidth:    true,
		OnNavigate:          func(destination MKDestination) { m.destination = destination },
		Content:             content,
	})
	if !registryRendered {
		JourneyTraceClear("registry.detail-close")
	}
	if m.showManage {
		m.manageDialog(c)
	}
	JourneyTrace("root", map[string]any{
		"destination": string(m.destination),
		"manageOpen":  m.showManage,
		"tasksOpen":   m.destination == MKTasks,
	})
}

func applyMyGoTheme(c *ui.Context, theme Theme) {
	c.SetTheme(MKMyGoTheme(theme))
}
