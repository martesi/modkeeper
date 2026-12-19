package screens

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const libraryModalInset = 20

func libraryModalHeader(title, subtitle string) {
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(16, 52, 12, libraryModalInset), s.Gap(2), s.Background(s.Palette.
		Text.Alpha(.015)), s.BorderColor(s.Palette.
		Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Text(title).Style(s.FontSize(16), s.FontWeight(600))
		ui.Text(subtitle).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
}

func libraryModalFooter() ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Wrap(true), s.Padding(12, libraryModalInset), s.Gap(8), s.Align(s.Center), s.Background(s.Palette.
		Text.Alpha(.015)), s.BorderColor(s.Palette.
		Border), s.BorderWidth(1, 0, 0, 0))
}
