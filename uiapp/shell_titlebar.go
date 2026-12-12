package uiapp

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
)

const (
	shellTitleBarHeight = 44
	shellControlWidth   = 44
	shellControlsWidth  = 3 * shellControlWidth
)

func shellTitleBar(c *ui.Context, options MKShellOptions, fill ui.Color) {
	theme := options.Theme
	shellWidth, _ := c.Size()
	ui.Row(c).FillWidth().Height(shellTitleBarHeight).Shrink(0).Background(fill).
		BorderWidth(0, 0, 1, 0).BorderColor(color(theme.Border)).Label(locales.CommonWindowTitleBar()).Children(func() {
		mark := ui.Row(c).Height(shellTitleBarHeight).Padding(0, 12).Gap(10).AlignItems(ui.Center)
		if options.Window != nil {
			mark.Absolute().Left(0).Right(shellControlsWidth).Top(0).DragWindow()
		}
		mark.Children(func() {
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
			search := ui.Row(c).Label(locales.CommonNavSearchArea()).Absolute().Top(8)
			if options.Window == nil {
				search.LeftPercent(50).Translate(-searchWidth/2, 0)
			} else {
				markWidth := float32(48)
				if shellWidth > 510 {
					markWidth = 150
				}
				right := shellWidth - shellControlsWidth - 8
				searchWidth = min(searchWidth, max(0, right-markWidth))
				search.Left(min((shellWidth-searchWidth)/2, right-searchWidth))
			}
			search.Width(searchWidth).Height(28).Padding(0, 10).Gap(8).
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
		if options.Window != nil {
			shellWindowControls(c, theme, options.Window)
		}
	})
}

var (
	minimizeWindowIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="M3 8.5h10" stroke="currentColor"/></svg>`))
	maximizeWindowIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="M3.5 3.5h9v9h-9z" fill="none" stroke="currentColor"/></svg>`))
	restoreWindowIcon  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="M3.5 5.5h7v7h-7zM5.5 5.5v-2h7v7h-2" fill="none" stroke="currentColor"/></svg>`))
	closeWindowIcon    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="m3.5 3.5 9 9m0-9-9 9" stroke="currentColor"/></svg>`))
)

func shellWindowControls(c *ui.Context, theme MKTheme, window *mygo.Window) {
	ui.Row(c).Absolute().Right(0).Top(0).Size(shellControlsWidth, shellTitleBarHeight).Children(func() {
		button := func(key, label string, icon *ui.SVG, toggleMaximize, close bool, action func()) {
			control := ui.ButtonBase(c.Key(key)).Label(label).Tooltip(label).
				Size(shellControlWidth, shellTitleBarHeight).Shrink(0).Center()
			fg := color(theme.Foreground)
			if control.Hovered() || control.Pressed() {
				control.Background(color(theme.SurfaceHover))
				if close {
					control.Background(ui.Hex("#c42b1c"))
					fg = ui.Hex("#ffffff")
				}
			}
			if toggleMaximize {
				control.MaximizeButton()
			}
			control.Children(func() { ui.Icon(c, icon).Size(16, 16).TextColor(fg) })
			if control.Clicked() {
				action()
			}
		}

		button("window.minimize", locales.CommonWindowMinimize(), minimizeWindowIcon, false, false, window.Minimize)
		label, icon := locales.CommonWindowMaximize(), maximizeWindowIcon
		if window.IsMaximized() {
			label, icon = locales.CommonWindowRestore(), restoreWindowIcon
		}
		button("window.maximize", label, icon, true, false, window.ToggleMaximize)
		button("window.close", locales.CommonWindowClose(), closeWindowIcon, false, true, window.Close)
	})
}
