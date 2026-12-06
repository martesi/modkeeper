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
	if !c.FocusTakesText() {
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			m.openPaletteForSearch()
		} else if c.Shortcut(ui.Cmd, ui.KeyK) {
			m.openPalette()
		}
	}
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
		case MKSettings:
			if screens.Settings != nil {
				screens.Settings(c, m.theme)
			} else {
				MKEmptyState(c, m.theme, "Settings unavailable", "Settings could not be loaded.")
			}
		}
	}
	var taskAnchor ui.Element
	searchPlaceholder := "Search mods…"
	if m.destination == MKRegistry {
		searchPlaceholder = "Search Forge mods & addons…"
	} else if m.destination == MKSettings {
		searchPlaceholder = "Search unavailable here"
	}
	MKShellView(c, MKShellOptions{
		Theme: m.theme, Selected: m.destination,
		NavigationCollapsed: &m.navigationCollapsed,
		SearchPlaceholder:   searchPlaceholder,
		ContentTopAligned:   m.destination == MKSettings,
		ContentFullWidth:    m.destination == MKLibrary || m.destination == MKRegistry || m.destination == MKSettings,
		OnNavigate:          func(destination MKDestination) { m.destination = destination },
		OnOpenTaskCenter:    func() { m.showTasks = true },
		OnTaskCenterAnchor:  func(anchor ui.Element) { taskAnchor = anchor },
		SearchValue:         &m.searchQuery,
		OnSearch: func(_ string) {
			m.openPalette()
		},
		Content: content,
	})
	m.syncLibrarySearchQuery(screens)
	if !registryRendered {
		JourneyTraceClear("registry.detail-close")
	}
	if m.showTasks {
		m.taskPopover(c, taskAnchor, screens.TaskCenter)
	}
	if m.showManage {
		m.manageDialog(c)
	}
	JourneyTrace("root", map[string]any{
		"destination": string(m.destination),
		"manageOpen":  m.showManage,
		"tasksOpen":   m.showTasks,
	})
	m.palette.contextual = m.destination == MKLibrary || m.destination == MKRegistry
	m.palette.registry = m.destination == MKRegistry
	m.palette.SetItems(m.paletteItems())
	if m.destination == MKRegistry {
		m.palette.SetSearchContext("Registry query", "Search Forge mods & addons…")
	} else if m.destination == MKLibrary {
		m.palette.SetSearchContext("Library mods", "Search mods…")
	} else {
		m.palette.SetSearchContext("Search destinations", "Search mods and commands…")
	}
	m.palette.OnQueryChange = func(query string) {
		m.searchQuery = query
		if screens.SetSearchQuery != nil {
			screens.SetSearchQuery(query)
		}
	}
	m.palette.OnLocate = func(id string) {
		if screens.LocateMod != nil {
			screens.LocateMod(id)
		}
	}
	m.palette.View(c, m.theme)
	m.searchQuery = m.palette.Query()
}

func (m *rootModel) taskPopover(c *ui.Context, anchor ui.Element, content func(*ui.Context)) {
	const panelWidth = 397
	theme := m.theme
	padding := theme.SpaceUnit * 3
	gap := theme.SpaceUnit * 2
	width, height := c.Size()
	anchorBounds := anchor.Bounds()
	availableWidth := width - (anchorBounds.X + anchorBounds.W) - gap
	ui.PopoverBase(c, anchor, &m.showTasks, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomRight, ui.AnchorBottomLeft).
			Margin(0, 0, 0, 4).Width(min(panelWidth, max(1, availableWidth+8))).
			MaxHeight(min(600, max(1, height-2*gap))).Padding(padding, padding, padding*2).
			Gap(padding).Radius(theme.Radius).Background(color(theme.Surface).Alpha(1)).
			Border(1, color(theme.Border)).Shadow(0, 2, 6, 0, ui.RGBA(0, 0, 0, 0.12)).
			Label("task-center.popover")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, "Tasks").FontSize(theme.FontBody + 1).FontWeight(600).Label("task-center.title")
			close := ui.ButtonBase(c).Label("Close task center").Tooltip("Close task center").
				Size(24, 24).Center().Radius(theme.SpaceUnit)
			JourneyTraceElement("tasks.close", close)
			if close.Hovered() {
				close.Background(color(theme.SurfaceHover))
			}
			close.Children(func() { ui.Text(c, "×").FontSize(18).TextColor(color(theme.MutedForeground)) })
			if close.Shortcut(0, ui.KeyEscape) || close.Clicked() {
				m.showTasks = false
			}
		})
		if content != nil {
			ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Label("task-center.scroll").
				Children(func() { content(c) })
		}
	})
}

func applyMyGoTheme(c *ui.Context, theme Theme) {
	c.SetTheme(MKMyGoTheme(theme))
}
