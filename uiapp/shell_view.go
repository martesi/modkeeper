package uiapp

import (
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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

// ShellContentOrigin reads the leading edge of the whole workspace in
// window DIPs, before page padding and any maximum content width.
type ShellContentOrigin func() ui.Point

// MKShellOptions configures the shell and exposes navigation actions to its owner.
type MKShellOptions struct {
	Theme               MKTheme
	Window              *mygo.Window
	Title               string
	Selected            MKDestination
	OnNavigate          func(MKDestination)
	Content             func()
	SearchPlaceholder   string
	SearchValue         *string
	OnSearchChange      func(string)
	OnSubmitSearch      func(string)
	SearchShortcut      bool
	searchBlocked       func() bool
	showBackdrop        func() bool
	ContentTopAligned   bool
	ContentFullWidth    bool
	NavigationCollapsed *bool
	page                *ui.Signal[MKDestination]
	pageContent         func(MKDestination, ShellContentOrigin)
	pageSearch          func(MKDestination, *MKShellOptions)
}

func (o MKShellOptions) backdropVisible() bool {
	return o.showBackdrop != nil && o.showBackdrop()
}

// MKShellView lays out a full-width titlebar above the navigation and screen row.
func MKShellView(options MKShellOptions) ui.Element {
	c := ui.Current()
	theme := options.Theme
	page := options.page
	if page == nil {
		page = ui.NewSignal(options.Selected)
	}
	c.SetTheme(MKMyGoTheme(theme))
	windowSize := c.Size()
	narrow := func() bool { return windowSize.Get().Width <= 360 }
	preferredCollapsed := ui.NewSignal(options.NavigationCollapsed != nil && *options.NavigationCollapsed)
	collapsed := func() bool { return narrow() || preferredCollapsed.Get() }
	targetWidth := func() float32 {
		if collapsed() {
			return 48
		}
		return 184
	}
	// Move both panes in the same layout pass. Crossing the narrow breakpoint
	// must settle immediately, even in the middle of a user toggle.
	railWidth := ui.NewAnimated(ui.Untrack(targetWidth), ui.Animation{
		Duration: 160 * time.Millisecond, Ease: ui.CubicBezier(.33, 0, .67, 1),
	})
	ui.Watch(narrow, func(_, _ bool) { railWidth.Jump(targetWidth()) })
	titlebarFill, railFill := color(theme.Surface), color(theme.Background)
	if !theme.Dark {
		titlebarFill, railFill = s.RGBA(255, 255, 255, 0.60), s.RGBA(255, 255, 255, 0.50)
	}
	shell := ui.Column().Style(s.Grow(1), s.Dynamic(func() s.Attr {
		if options.backdropVisible() {
			return s.Background(s.Transparent)
		}
		if !theme.Dark {
			return s.Of(s.Background(color(theme.Background)), ui.GradientFill(ui.LinearGradient{From: color(theme.Background), To: s.Hex("#eff1f5"), Angle: 180}))
		}
		return s.Background(color(theme.Background))
	}))
	shell.Children(func() {
		if !theme.Dark {
			for _, tint := range []struct {
				center ui.Point
				paint  s.Color
			}{
				{ui.Point{X: 0.15, Y: 0.15}, s.RGBA(219, 234, 254, 0.45)},
				{ui.Point{X: 0.85, Y: 0.85}, s.RGBA(243, 232, 255, 0.30)},
			} {
				ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0), s.ZIndex(-1), s.Dynamic(func() s.Attr {
					if options.backdropVisible() {
						return s.Attr{}
					}
					size := windowSize.Get()
					return ui.GradientFill(ui.RadialGradient{
						Center: tint.center, Radius: max(size.Width, size.Height) * 0.5,
						Stops: []ui.GradientStop{{Color: tint.paint}, {Color: tint.paint.Alpha(0), At: 1}},
					})
				})).PassThrough(true)

			}
		}
		titleOptions := options
		if options.pageSearch == nil {
			shellTitleBar(titleOptions, titlebarFill)
		} else {
			ui.DynamicOn(page.Get, func(destination MKDestination) {
				current := titleOptions
				current.Selected = destination
				options.pageSearch(destination, &current)
				shellTitleBar(current, titlebarFill)
			})
		}

		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			rail := ui.Column().Style(s.Width(railWidth.Get), s.NoShrink(true), s.Height(s.Fill), s.Padding(8, 6), s.Justify(s.SpaceBetween), s.Background(func() s.Color {
				if theme.Dark && options.backdropVisible() {
					return railFill.Alpha(.55)
				}
				return railFill
			}), s.BorderColor(color(theme.Border)), s.BorderWidth(0, 1, 0, 0)).
				Role(ui.RoleNavigation).Label(locales.CommonNavPrimaryNavigation())
			rail.Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					label := func() string {
						if collapsed() {
							return locales.CommonNavExpandNavigation()
						}
						return locales.CommonNavCollapseNavigation()
					}
					toggle := ui.ButtonBase().Key("shell.navigation-toggle").Label(label).Tooltip(label).
						Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 10), s.Gap(10), s.Radius(6),
							s.Justify(s.Start), s.Align(s.Center), s.Hover(s.Background(color(theme.SurfaceHover)))).
						AccessDisabled(narrow).Disabled(options.NavigationCollapsed == nil)
					toggle.Children(func() {
						ui.Icon(shellMenuIcon).Style(s.Width(16), s.Height(16), s.TextColor(color(theme.MutedForeground)))
					})
					toggle.OnClick(func() {
						if options.NavigationCollapsed != nil && !narrow() {
							next := !preferredCollapsed.Peek()
							*options.NavigationCollapsed = next
							preferredCollapsed.Set(next)
							railWidth.Set(targetWidth())
						}
					})
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						shellNavItem(theme, MKLibrary, locales.LibraryHeaderTitle(), shellLibraryIcon, page, options.OnNavigate)
						shellNavItem(theme, MKRegistry, locales.RegistryHeaderTitle(), shellRegistryIcon, page, options.OnNavigate)
						shellNavItem(theme, MKTasks, locales.CommonNavTasks(), shellTasksIcon, page, options.OnNavigate)
					})
				})
				ui.Column().Style(s.Width(s.Fill), s.Padding(8, 0, 0, 0), s.BorderColor(color(theme.Border)), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					shellNavItem(theme, MKSettings, locales.CommonNavSettings(), shellSettingsIcon, page, options.OnNavigate)
				})
			})

			main := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill))
			// Keep all page content opaque; only the title and navigation use DWM.
			if options.showBackdrop != nil {
				main.Style(s.Dynamic(func() s.Attr {
					if options.backdropVisible() {
						return s.Background(color(theme.Background))
					}
					return s.Attr{}
				}))
			}
			main.Children(func() {
				contentRow := ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.Center))
				if options.ContentFullWidth {
					contentRow.Style(s.Padding(theme.SpaceUnit*5), s.Justify(s.Start), s.Align(s.Stretch))
				} else if options.ContentTopAligned {
					contentRow.Style(s.Padding(theme.SpaceUnit*2, 0), s.Align(s.Start))
				} else {
					contentRow.Style(s.Padding(theme.SpaceUnit*5, 0), s.Align(s.Center))
				}
				contentRow.Children(func() {
					var content ui.Element
					if options.ContentFullWidth {
						content = ui.Column().Style(s.Width(s.Fill), s.MaxWidth(1300), s.MinWidth(0), s.MinHeight(0)).Label(locales.CommonWorkspaceContent())
					} else {
						content = ui.Column().Style(s.Width(s.Fill), s.MaxWidth(1000), s.MinWidth(0), s.MinHeight(0)).Label(locales.CommonWorkspaceContent())
					}
					if options.pageContent != nil {
						origin := func() ui.Point { return ui.Point{X: railWidth.Get(), Y: shellTitleBarHeight} }
						content.Children(func() {
							ui.DynamicOn(page.Get, func(destination MKDestination) {
								options.pageContent(destination, origin)
							})
						})
					} else if options.Content != nil {
						content.Children(options.Content)
					}
				})
			})
		})
	})
	return shell
}

func shellNavItem(theme MKTheme, destination MKDestination, label string, icon *ui.SVG, page *ui.Signal[MKDestination], onNavigate func(MKDestination)) {
	selected := func() bool { return page.Get() == destination }
	element := shellRailItem(theme, string(destination), label, icon, selected, func() {
		if onNavigate != nil {
			onNavigate(destination)
		}
	})
	ui.Effect(func() {
		current := ui.CurrentNone
		if selected() {
			current = ui.CurrentPage
		}
		element.Current(current)
	})
	journeyTraceNav("shell.nav."+strings.ToLower(string(destination)), element)
}

func shellRailItem(theme MKTheme, destination, label string, icon *ui.SVG, selected func() bool, onClick func()) ui.Element {
	e := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Width(s.Fill), s.Height(32), s.Radius(6), s.Padding(0, 10), s.Overflow(s.Clip))
	over := ui.NewSignal(false)
	foreground := func() s.Color {
		if selected() || over.Get() {
			return color(theme.Foreground)
		}
		return color(theme.MutedForeground)
	}
	iconColor := func() s.Color {
		if selected() {
			return color(theme.Primary)
		}
		return foreground()
	}
	e.Style(s.Hover(s.Background(color(theme.SurfaceHover)))).OnHover(over.Set).OnClick(onClick)
	e.Style(s.Dynamic(func() s.Attr {
		if selected() {
			return s.Background(color(theme.SurfaceHover))
		}
		return s.Background(s.Transparent)
	}))
	e.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Icon(icon).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(iconColor)).Label("shell.icon." + destination).AccessHidden(true)
			// Reveal the label under the button clip without moving the icon.
			ui.Text(label).Style(s.SingleLine(true), s.NoShrink(true), s.FontSize(theme.FontSmall), s.FontWeight(500), s.TextColor(foreground)).AccessHidden(true)
		})
		ui.Show(selected, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(6), s.Width(3), s.Height(20), s.Radius(2), s.Background(color(theme.Primary))).Label("shell.selected-indicator").AccessHidden(true)
		})
	})
	return e
}
