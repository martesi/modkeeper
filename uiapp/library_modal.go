package uiapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/locales"
)

var libraryDialogCloseIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"><path d="m6 6 12 12M18 6 6 18"/></svg>`))

// MKLibraryModalPanel styles the shared Manage Library and Add Mod frame.
func MKLibraryModalPanel(backdrop, panel ui.Element, theme MKTheme, label string) ui.Element {
	size := ui.Current().Size()
	backdrop.Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.RGBA(0, 0, 0, .20)))
	surface := color(theme.Surface)
	surface.A = 255
	return panel.Style(
		s.Width(func() float32 { return min(640, max(0, size.Get().Width-48)) }),
		s.MaxHeight(func() float32 { return max(0, size.Get().Height-48) }),
		s.Radius(theme.Radius), s.Background(surface), s.BorderWidth(1), s.BorderColor(color(theme.BorderStrong)),
		s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, .12)}),
	).Label(label)
}

// MKLibraryModalClose places the close action over the shared modal header.
func MKLibraryModalClose(label string, disabled bool) ui.Element {
	button := ui.ButtonBase().Label(label).Tooltip(locales.CommonActionClose()).Style(s.Position(s.Absolute), s.Right(16), s.Top(14), s.Width(32), s.Height(32), s.Align(s.Center), s.Justify(s.Center), s.Radius(6)).Disabled(disabled)
	button.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
	button.Children(func() {
		ui.Icon(libraryDialogCloseIcon).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
	})
	return button
}
