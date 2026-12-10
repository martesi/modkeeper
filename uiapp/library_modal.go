package uiapp

import (
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/locales"
)

var libraryDialogCloseIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"><path d="m6 6 12 12M18 6 6 18"/></svg>`))

// MKLibraryModalPanel styles the shared Manage Library and Add Mod frame.
func MKLibraryModalPanel(c *ui.Context, backdrop, panel ui.Element, theme MKTheme, label string) ui.Element {
	width, height := c.Size()
	backdrop.FillWidth().FillHeight().Background(ui.RGBA(0, 0, 0, .20))
	surface := color(theme.Surface)
	surface.A = 255
	return panel.Width(min(640, max(0, width-48))).MaxHeight(max(0, height-48)).
		Radius(theme.Radius).Background(surface).Border(1, color(theme.BorderStrong)).
		Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, .12)).Label(label)
}

// MKLibraryModalClose places the close action over the shared modal header.
func MKLibraryModalClose(c *ui.Context, label string, disabled bool) ui.Element {
	button := ui.ButtonBase(c).Label(label).Tooltip(locales.CommonActionClose()).Absolute().Right(16).Top(14).
		Size(32, 32).Center().Radius(6).Disabled(disabled)
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() { ui.Icon(c, libraryDialogCloseIcon).Size(14, 14).TextColor(c.Theme().TextMuted) })
	return button
}
