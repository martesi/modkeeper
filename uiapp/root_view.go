package uiapp

import "github.com/egoist/mygo/ui"

func (m *rootModel) view(c *ui.Context) {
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
			ui.Text(c, dropError).TextColor(color(m.theme.Danger))
		}
		if m.configWarning != "" {
			ui.Text(c, "Warning: "+m.configWarning).TextColor(color(m.theme.Warning))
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
			ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Label("task-center.scroll").Children(func() {
				ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
					ui.Column(c).Width(896).MaxWidthPercent(100).MinWidth(0).Label("task-center.page").Children(func() {
						if screens.TaskCenter != nil {
							screens.TaskCenter(c)
						} else {
							MKEmptyState(c, m.theme, "Task Center", "Tasks could not be loaded.")
						}
					})
				})
			})
		case MKSettings:
			if screens.Settings != nil {
				screens.Settings(c, m.theme)
			} else {
				MKEmptyState(c, m.theme, "Settings unavailable", "Settings could not be loaded.")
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
		searchPlaceholder = "Search mods…"
		onSearchChange = screens.SetSearchQuery
	case MKRegistry:
		searchValue = &m.registrySearchQuery
		searchPlaceholder = "Search Forge mods and add-ons…"
		onSearchChange = screens.SetRegistrySearchQuery
		onSearch = screens.SubmitRegistrySearch
	}
	MKShellView(c, MKShellOptions{
		Theme: m.theme, Selected: m.destination,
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
