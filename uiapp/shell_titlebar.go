package uiapp

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
)

const (
	shellTitleBarHeight = 44
	shellControlWidth   = 44
	shellControlsWidth  = 3 * shellControlWidth
)

func shellTitleBar(options MKShellOptions, fill s.Color) {
	c := ui.Current()
	theme := options.Theme
	windowSize := c.Size()
	wide := func() bool { return windowSize.Get().Width > 510 }
	ui.Row().Style(s.Width(s.Fill), s.Height(shellTitleBarHeight), s.NoShrink(true),
		s.Background(func() s.Color {
			if theme.Dark && options.backdropVisible() {
				return fill.Alpha(.60)
			}
			return fill
		}), s.BorderColor(color(theme.Border)), s.BorderWidth(0, 0, 1, 0),
	).Label(locales.CommonWindowTitleBar()).Children(func() {
		mark := ui.Row().Style(s.Height(shellTitleBarHeight), s.Padding(0, 12), s.Gap(10), s.Align(s.Center))
		if options.Window != nil {
			mark.Style(s.Position(s.Absolute), s.Left(0), s.Right(shellControlsWidth), s.Top(0)).DragWindow()
		}
		mark.Children(func() {
			ui.Box().Style(s.Width(24), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Hex("#18181b"))).Children(func() {
				ui.Icon(shellMarkIcon).Style(s.Width(15), s.Height(15), s.TextColor(s.Hex("#ffffff")))
			})
			ui.Show(wide, func() {
				title := options.Title
				if title == "" {
					title = locales.CommonAppName()
				}
				ui.Text(title).Style(s.FontSize(theme.FontBody), s.FontWeight(600), s.SingleLine(true))
			})
		})
		if options.SearchValue != nil && (options.Selected == MKLibrary || options.Selected == MKRegistry) {
			searchWidth := func() float32 {
				width := windowSize.Get().Width
				target := min(384, max(112, width-134))
				if options.Window == nil {
					return target
				}
				markWidth := float32(48)
				if wide() {
					markWidth = 150
				}
				return min(target, max(0, width-shellControlsWidth-8-markWidth))
			}
			searchLeft := func() float32 {
				width, target := windowSize.Get().Width, searchWidth()
				center := (width - target) / 2
				if options.Window == nil {
					return center
				}
				return min(center, width-shellControlsWidth-8-target)
			}
			ui.Row().Label(locales.CommonNavSearchArea()).Style(s.Position(s.Absolute), s.Top(8), s.Left(searchLeft),
				s.Width(searchWidth), s.Height(28), s.Padding(0, 10), s.Gap(8), s.Align(s.Center),
				s.Radius(6), s.BorderWidth(1), s.BorderColor(color(theme.Border)), s.Background(color(theme.Surface)),
			).Children(func() {
				ui.Icon(icons.Search).Style(s.Width(15), s.Height(15), s.TextColor(color(theme.MutedForeground)))
				searchLabel := locales.LibraryToolbarSearchLabel()
				if options.Selected == MKRegistry {
					searchLabel = locales.RegistrySearchLabel()
				}
				value := ui.NewSignal(*options.SearchValue)
				input := ui.TextInput(value).Placeholder(options.SearchPlaceholder).OnSubmit(func() {
					if options.OnSubmitSearch != nil {
						options.OnSubmitSearch(value.Peek())
					}
				}).Element.Key("shell.search-input."+string(options.Selected)).
					Label(searchLabel).
					Style(s.Grow(1), s.MinWidth(0), s.Height(26), s.FontSize(theme.FontSmall), s.BorderWidth(0), s.BorderColor(s.Transparent), s.Background(s.Transparent)).
					OnChange(func() {
						*options.SearchValue = value.Peek()
						if options.OnSearchChange != nil {
							options.OnSearchChange(*options.SearchValue)
						}
					})
				JourneyTraceElement("shell.search", input)
				if options.Selected == MKRegistry {
					JourneyTraceElementReady("registry.search", input)
				}
				if options.SearchShortcut {
					ui.Shortcut(ui.Cmd, ui.KeyF, func() {
						if !c.FocusTakesText() && (options.searchBlocked == nil || !options.searchBlocked()) {
							input.Focus()
						}
					})
				}
			})
		}
		if options.Window != nil {
			shellWindowControls(theme, options.Window)
		}
	})
}

var (
	minimizeWindowIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="M3 8.5h10" stroke="currentColor"/></svg>`))
	maximizeWindowIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="M3.5 3.5h9v9h-9z" fill="none" stroke="currentColor"/></svg>`))
	restoreWindowIcon  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="M3.5 5.5h7v7h-7zM5.5 5.5v-2h7v7h-2" fill="none" stroke="currentColor"/></svg>`))
	closeWindowIcon    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="m3.5 3.5 9 9m0-9-9 9" stroke="currentColor"/></svg>`))
)

func shellWindowControls(theme MKTheme, window *mygo.Window) {
	ui.Row().Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Width(shellControlsWidth), s.Height(shellTitleBarHeight)).Children(func() {
		button := func(key, label string, icon *ui.SVG, toggleMaximize, close bool, action func()) {
			fill, fg := color(theme.SurfaceHover), color(theme.Foreground)
			hoverFG := fg
			if close {
				fill, hoverFG = s.Hex("#c42b1c"), s.Hex("#ffffff")
			}
			over := ui.NewSignal(false)
			control := ui.ButtonBase().Key(key).Label(label).Tooltip(label).
				Style(s.Width(shellControlWidth), s.Height(shellTitleBarHeight), s.NoShrink(true),
					s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(fill)), s.Pressed(s.Background(fill))).
				OnHover(over.Set).OnClick(action)
			if toggleMaximize {
				control.MaximizeButton()
			}
			control.Children(func() {
				ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(func() s.Color {
					if over.Get() {
						return hoverFG
					}
					return fg
				}))
			})
		}

		button("window.minimize", locales.CommonWindowMinimize(), minimizeWindowIcon, false, false, window.Minimize)
		maximized := ui.NewSignal(window.IsMaximized())
		c := ui.Current()
		ui.OnCleanup(window.OnMaximize(func() { c.Post(func() { maximized.Set(true) }) }))
		ui.OnCleanup(window.OnUnmaximize(func() { c.Post(func() { maximized.Set(false) }) }))
		ui.DynamicOn(maximized.Get, func(active bool) {
			label, icon := locales.CommonWindowMaximize(), maximizeWindowIcon
			if active {
				label, icon = locales.CommonWindowRestore(), restoreWindowIcon
			}
			button("window.maximize", label, icon, true, false, window.ToggleMaximize)
		})
		button("window.close", locales.CommonWindowClose(), closeWindowIcon, false, true, window.Close)
	})
}
