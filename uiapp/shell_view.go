package uiapp

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
)

var (
	shellLibraryIcon  = icons.BookOpen
	shellRegistryIcon = icons.Compass
	shellTasksIcon    = icons.ListTodo
	shellSettingsIcon = icons.Settings
	shellMarkIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"><path d="m12 3 8 4.5v9L12 21l-8-4.5v-9zM4 7.5l8 4.5 8-4.5M12 12v9"/></svg>`))
	shellMenuIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 6h16M4 12h16M4 18h16"/></svg>`))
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
	shellWidth, shellHeight := c.Size()
	narrow := shellWidth <= 360
	collapsed := narrow || (options.NavigationCollapsed != nil && *options.NavigationCollapsed)
	railWidth := float32(184)
	if collapsed {
		railWidth = 48
	}
	titlebarFill, railFill := color(theme.Surface), color(theme.Background)
	shell := ui.Column(c).Grow(1).Background(color(theme.Background))
	if !theme.Dark {
		titlebarFill, railFill = ui.RGBA(255, 255, 255, 0.60), ui.RGBA(255, 255, 255, 0.50)
		shell.Gradient(color(theme.Background), ui.Hex("#eff1f5"), 180)
	}
	shell.Children(func() {
		if !theme.Dark {
			micaRadius := max(shellWidth, shellHeight) * 0.5
			for _, tint := range []struct {
				center ui.Point
				paint  ui.Color
			}{
				{ui.Point{X: 0.15, Y: 0.15}, ui.RGBA(219, 234, 254, 0.45)},
				{ui.Point{X: 0.85, Y: 0.85}, ui.RGBA(243, 232, 255, 0.30)},
			} {
				ui.Box(c).Absolute().Top(0).Right(0).Bottom(0).Left(0).ZIndex(-1).PassThrough().
					RadialGradient(ui.RadialGradient{
						Center: tint.center, Radius: micaRadius,
						Stops: []ui.GradientStop{{Color: tint.paint}, {Color: tint.paint.Alpha(0), At: 1}},
					})
			}
		}
		ui.Row(c).FillWidth().Height(44).Shrink(0).Background(titlebarFill).
			BorderWidth(0, 0, 1, 0).BorderColor(color(theme.Border)).Label(locales.CommonWindowTitleBar()).Children(func() {
			ui.Row(c).Height(44).Padding(0, 12).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(24, 24).Radius(6).Center().Background(ui.Hex("#18181b")).Children(func() {
					ui.Icon(c, shellMarkIcon).Size(15, 15).TextColor(ui.Hex("#ffffff"))
				})
				if shellWidth > 510 {
					title := options.Title
					if title == "" {
						title = locales.CommonAppName()
					}
					ui.Text(c, title).FontSize(theme.FontBody).FontWeight(600).SingleLine()
				}
			})
			if options.SearchValue != nil && (options.Selected == MKLibrary || options.Selected == MKRegistry) {
				searchWidth := min(384, max(112, shellWidth-134))
				search := ui.Row(c).Label(locales.CommonNavSearchArea()).Absolute().LeftPercent(50).Top(8).
					Translate(-searchWidth/2, 0).Width(searchWidth).Height(28).Padding(0, 10).Gap(8).
					AlignItems(ui.Center).Radius(6).Border(1, color(theme.Border)).
					Background(color(theme.Surface))
				search.Children(func() {
					ui.Icon(c, icons.Search).Size(15, 15).TextColor(color(theme.MutedForeground))
					before := *options.SearchValue
					searchLabel := locales.LibraryToolbarSearchLabel()
					if options.Selected == MKRegistry {
						searchLabel = locales.RegistrySearchLabel()
					}
					input := ui.TextInput(c.Key("shell.search-input."+string(options.Selected)), options.SearchValue).
						Label(searchLabel).Placeholder(options.SearchPlaceholder).
						Grow(1).MinWidth(0).Height(26).FontSize(theme.FontSmall).
						Border(0, ui.Transparent).Background(ui.Transparent)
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
			rail := ui.Column(c).Width(railWidth).Shrink(0).FillHeight().Padding(8, 6).Justify(ui.SpaceBetween).
				Background(railFill).BorderWidth(0, 1, 0, 0).BorderColor(color(theme.Border)).
				Role(ui.RoleNavigation).Label(locales.CommonNavPrimaryNavigation())
			rail.Children(func() {
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					label := locales.CommonNavCollapseNavigation()
					if collapsed {
						label = locales.CommonNavExpandNavigation()
					}
					toggle := ui.ButtonBase(c).Key("shell.navigation-toggle").Label(label).Tooltip(label).
						FillWidth().Height(32).Padding(0, 10).Gap(10).Radius(6).
						Justify(ui.Start).AlignItems(ui.Center).Disabled(narrow || options.NavigationCollapsed == nil)
					if toggle.Hovered() {
						toggle.Background(color(theme.SurfaceHover))
					}
					toggle.Children(func() {
						ui.Icon(c, shellMenuIcon).Size(16, 16).TextColor(color(theme.MutedForeground))
						if !collapsed {
							ui.Text(c, locales.CommonNavHeading()).FontSize(theme.FontSmall).FontWeight(500)
						}
					})
					if toggle.Clicked() && !narrow && options.NavigationCollapsed != nil {
						*options.NavigationCollapsed = !*options.NavigationCollapsed
					}
					ui.Column(c).FillWidth().Gap(4).Children(func() {
						shellNavItem(c, theme, MKLibrary, locales.LibraryHeaderTitle(), shellLibraryIcon, options.Selected == MKLibrary, collapsed, options.OnNavigate)
						shellNavItem(c, theme, MKRegistry, locales.RegistryHeaderTitle(), shellRegistryIcon, options.Selected == MKRegistry, collapsed, options.OnNavigate)
						shellNavItem(c, theme, MKTasks, locales.CommonNavTasks(), shellTasksIcon, options.Selected == MKTasks, collapsed, options.OnNavigate)
					})
				})
				ui.Column(c).FillWidth().Padding(8, 0, 0, 0).
					BorderWidth(1, 0, 0, 0).BorderColor(color(theme.Border)).Children(func() {
					shellNavItem(c, theme, MKSettings, locales.CommonNavSettings(), shellSettingsIcon, options.Selected == MKSettings, collapsed, options.OnNavigate)
				})
			})

			main := ui.Column(c).Grow(1).MinWidth(0).FillHeight()
			main.Children(func() {
				contentRow := ui.Row(c).Grow(1).MinHeight(0).FillWidth().FillHeight().Justify(ui.Center)
				if options.ContentFullWidth {
					contentRow.Padding(theme.SpaceUnit * 5).Justify(ui.Start).AlignItems(ui.Stretch)
				} else if options.ContentTopAligned {
					contentRow.Padding(theme.SpaceUnit*2, 0).AlignItems(ui.Start)
				} else {
					contentRow.Padding(theme.SpaceUnit*5, 0).AlignItems(ui.Center)
				}
				contentRow.Children(func() {
					var content ui.Element
					if options.ContentFullWidth {
						content = ui.Column(c).Width(1300).MaxWidth(1300).MaxWidthPercent(100).Grow(1).MinWidth(0).MinHeight(0).Label(locales.CommonWorkspaceContent())
					} else {
						content = ui.Column(c).Width(1000).MaxWidth(1000).MaxWidthPercent(100).Grow(1).MinWidth(0).MinHeight(0).Label(locales.CommonWorkspaceContent())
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
	element := shellRailItem(c, theme, string(destination), label, icon, selected, collapsed, func() {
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

func shellRailItem(c *ui.Context, theme MKTheme, destination, label string, icon *ui.SVG, selected, collapsed bool, onClick func()) ui.Element {
	e := ui.ButtonBase(c).Label(label).Tooltip(label).FillWidth().Height(32).Radius(6).Padding(0, 10)
	foreground, iconColor := color(theme.MutedForeground), color(theme.MutedForeground)
	if selected || e.Hovered() {
		e.Background(color(theme.SurfaceHover))
		foreground, iconColor = color(theme.Foreground), color(theme.Foreground)
	}
	if selected {
		iconColor = color(theme.Primary)
	}
	if e.Clicked() && onClick != nil {
		onClick()
	}
	e.Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).Size(16, 16).TextColor(iconColor).Label("shell.icon." + destination).AccessHidden(true)
			if !collapsed {
				ui.Text(c, label).FontSize(theme.FontSmall).FontWeight(500).TextColor(foreground)
			}
		})
		indicator := ui.Box(c).Absolute().Left(0).Top(6).Width(3).Height(20).Radius(2).Label("shell.selected-indicator").AccessHidden(true)
		if selected {
			indicator.Background(color(theme.Primary))
		}
	})
	return e
}
