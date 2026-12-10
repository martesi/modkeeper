package uiapp

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/icons"
)

var (
	shellLibraryIcon  = icons.BookOpen
	shellRegistryIcon = icons.Compass
	shellTasksIcon    = icons.ListTodo
	shellSettingsIcon = icons.Settings
)

// MKDestination identifies one of the app's top-level destinations.
type MKDestination string

const (
	MKLibrary  MKDestination = "Library"
	MKRegistry MKDestination = "Registry"
	MKSettings MKDestination = "Settings"
	MKTasks    MKDestination = "Tasks"
)

// MKShellOptions configures the shell and exposes navigation actions to its owner.
type MKShellOptions struct {
	Theme               MKTheme
	Title               string
	Selected            MKDestination
	OnNavigate          func(MKDestination)
	Content             func(*ui.Context)
	SearchPlaceholder   string
	SearchValue         *string
	OnSearchChange      func(string)
	OnSubmitSearch      func(*ui.Context, string)
	SearchShortcut      bool
	ContentTopAligned   bool
	ContentFullWidth    bool
	NavigationCollapsed *bool
}

// MKShellView lays out a full-width titlebar above the navigation and screen row.
func MKShellView(c *ui.Context, options MKShellOptions) ui.Element {
	theme := options.Theme
	c.SetTheme(MKMyGoTheme(theme))
	shellWidth, _ := c.Size()
	narrow := shellWidth <= 360
	collapsed := narrow || (options.NavigationCollapsed != nil && *options.NavigationCollapsed)
	railWidth := float32(184)
	if collapsed {
		railWidth = 48
	}
	shell := ui.Column(c).Grow(1).Background(color(theme.Background))
	shell.Children(func() {
		ui.Row(c).FillWidth().Height(44).BorderWidth(0, 0, 1, 0).BorderColor(color(theme.Border)).Label("shell.titlebar").Children(func() {
			ui.Row(c).Width(184).Height(44).Padding(6, 8).Gap(12).AlignItems(ui.Center).Children(func() {
				label, icon := "Collapse navigation", icons.PanelLeftClose
				if collapsed {
					label, icon = "Expand navigation", icons.PanelLeftOpen
				}
				toggle := ui.ButtonBase(c).Key("shell.navigation-toggle").Label(label).Tooltip(label).Size(32, 32).Center().Radius(theme.Radius).Disabled(narrow || options.NavigationCollapsed == nil)
				toggle.Children(func() { ui.Icon(c, icon).Size(16, 16).TextColor(color(theme.MutedForeground)) })
				if toggle.Clicked() && options.NavigationCollapsed != nil && !narrow {
					*options.NavigationCollapsed = !*options.NavigationCollapsed
				}
				if shellWidth > 510 {
					ui.Text(c, "ModKeeper").FontSize(theme.FontBody)
				}
			})
			if options.SearchValue != nil && (options.Selected == MKLibrary || options.Selected == MKRegistry) {
				searchWidth := min(320, max(112, shellWidth-134))
				search := ui.Row(c).Label("shell.search").Absolute().LeftPercent(50).Top(5).
					Translate(-searchWidth/2, 0).Width(searchWidth).Height(32).Padding(0, 8).Gap(6).
					AlignItems(ui.Center).Radius(theme.Radius).Border(1, color(theme.Border)).
					Background(color(theme.Surface))
				search.Children(func() {
					ui.Icon(c, icons.Search).Size(16, 16).TextColor(color(theme.MutedForeground))
					before := *options.SearchValue
					searchLabel := "Search mods"
					if options.Selected == MKRegistry {
						searchLabel = "Search Forge"
					}
					input := ui.TextInput(c.Key("shell.search-input."+string(options.Selected)), options.SearchValue).
						Label(searchLabel).Placeholder(options.SearchPlaceholder).
						Grow(1).MinWidth(0).Height(30).Border(0, color(theme.Border)).
						Background(color(theme.Surface))
					JourneyTraceElement("shell.search", input)
					if options.Selected == MKRegistry {
						JourneyTraceElementReady(c, "registry.search", input)
					}
					if options.SearchShortcut && !c.FocusTakesText() && c.Shortcut(ui.Cmd, ui.KeyF) {
						input.Focus()
					}
					if before != *options.SearchValue && options.OnSearchChange != nil {
						options.OnSearchChange(*options.SearchValue)
					}
					if options.OnSubmitSearch != nil && input.Submitted() {
						options.OnSubmitSearch(c, *options.SearchValue)
					}
				})
			}
		})

		ui.Row(c).Grow(1).MinHeight(0).FillWidth().FillHeight().Children(func() {
			rail := ui.Column(c).Width(railWidth).Shrink(0).Grow(0).FillHeight().Background(color(theme.Background)).BorderWidth(0, 1, 0, 0).BorderColor(color(theme.Border)).Role(ui.RoleNavigation).Label("Main navigation")
			rail.Children(func() {
				ui.Column(c).FillWidth().Grow(1).Padding(theme.SpaceUnit).Gap(theme.SpaceUnit).Children(func() {
					shellNavItem(c, theme, MKLibrary, "Library", shellLibraryIcon, options.Selected == MKLibrary, collapsed, options.OnNavigate)
					shellNavItem(c, theme, MKRegistry, "Registry", shellRegistryIcon, options.Selected == MKRegistry, collapsed, options.OnNavigate)
					shellNavItem(c, theme, MKTasks, "Tasks", shellTasksIcon, options.Selected == MKTasks, collapsed, options.OnNavigate)
					shellNavItem(c, theme, MKSettings, "Settings", shellSettingsIcon, options.Selected == MKSettings, collapsed, options.OnNavigate)
				})
			})

			main := ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(color(theme.Background))
			main.Children(func() {
				contentRow := ui.Row(c).Grow(1).MinHeight(0).FillWidth().FillHeight().Justify(ui.Center)
				if options.ContentFullWidth {
					contentRow.Padding(12, 16).Justify(ui.Start).AlignItems(ui.Stretch)
				} else if options.ContentTopAligned {
					contentRow.Padding(theme.SpaceUnit*2, 0).AlignItems(ui.Start)
				} else {
					contentRow.Padding(theme.SpaceUnit*5, 0).AlignItems(ui.Center)
				}
				contentRow.Children(func() {
					var content ui.Element
					if options.ContentFullWidth {
						content = ui.Column(c).Width(1300).MaxWidth(1300).MaxWidthPercent(100).Grow(1).MinWidth(0).MinHeight(0).Label("shell.content-panel")
					} else {
						content = ui.Column(c).Width(1000).MaxWidth(1000).MaxWidthPercent(100).Grow(1).MinWidth(0).MinHeight(0).Label("shell.content-panel")
					}
					if options.Content != nil {
						content.Children(func() { options.Content(c) })
					}
				})
			})
		})
	})
	return shell
}

func shellNavItem(c *ui.Context, theme MKTheme, destination MKDestination, label string, icon *ui.SVG, selected, collapsed bool, onNavigate func(MKDestination)) {
	element := shellRailItem(c, theme, label, icon, selected, collapsed, func() {
		if onNavigate != nil {
			onNavigate(destination)
		}
	})
	current := ui.CurrentNone
	if selected {
		current = ui.CurrentPage
	}
	element.Current(current)
	journeyTraceNav(c, "shell.nav."+strings.ToLower(string(destination)), element)
}

func shellRailItem(c *ui.Context, theme MKTheme, label string, icon *ui.SVG, selected, collapsed bool, onClick func()) ui.Element {
	e := ui.ButtonBase(c).Label(label).Tooltip(label).FillWidth().Height(36).Radius(theme.Radius)
	if collapsed {
		e.Padding(8, 0, 8, 9.5)
	} else {
		e.Padding(8, 0, 8, 12)
	}
	foreground := color(theme.MutedForeground)
	if selected || e.Hovered() {
		e.Background(color(theme.SurfaceHover))
		foreground = color(theme.Foreground)
	}
	if e.Clicked() && onClick != nil {
		onClick()
	}
	e.Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).Size(20, 20).TextColor(foreground).Label("shell.icon." + label)
			if !collapsed {
				ui.Text(c, label).FontWeight(600).TextColor(foreground)
			}
		})
		indicator := ui.Box(c).Absolute().Right(0).Top(10).Width(3).Height(16).Radius(2).Label("shell.selected-indicator")
		if selected {
			indicator.Background(color(theme.Primary))
		}
	})
	return e
}
