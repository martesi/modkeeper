package screens

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func renderRegistryProgress(busy, hasResults bool) {
	// Reserve the track so the results and their scroll position do not shift.
	track := ui.Row().Style(s.Width(s.Fill), s.Height(2), s.NoShrink(true)).AccessHidden(!busy)
	if busy {
		track.Role(ui.RoleStatus).Label(locales.RegistryStatusLoading())
	}
	if busy && hasResults {
		track.Style(s.Background(s.Palette.Border), s.Radius(1)).Children(func() {
			ui.Box().Style(s.Width(s.Percent(36)), s.Height(2), s.Radius(1), s.Background(s.Palette.Accent)).AccessHidden(true)
		})
	}
}

func renderRegistrySkeleton(t uiapp.Theme, view string) {
	c := ui.Current()
	width := c.Size().Get().Width
	ui.ScrollView().Style(s.Grow(1), s.MinWidth(0)).AccessHidden(true).Children(func() {
		cardLayout(view, width).AccessHidden(true).Children(func() {
			for range 4 {
				ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Height(102), s.NoShrink(true), s.Padding(16), s.Gap(10), s.Radius(t.Radius), s.Background(s.Palette.
					Surface), s.BorderWidth(1), s.BorderColor(s.Palette.
					Border)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
						ui.Box().Style(s.Width(32), s.Height(32), s.NoShrink(true), s.Radius(4), s.Background(s.Palette.SurfaceHover))
						ui.Box().Style(s.Width(s.Percent(40)), s.Height(10), s.Radius(3), s.Background(s.Palette.SurfaceHover))
					})
					ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 0, 44), s.Gap(8)).Children(func() {
						ui.Box().Style(s.Width(s.Percent(82)), s.Height(8), s.Radius(3), s.Background(s.Palette.SurfaceHover))
						ui.Box().Style(s.Width(s.Percent(57)), s.Height(8), s.Radius(3), s.Background(s.Palette.SurfaceHover))
					})
				})
			}
		})
	})
}
