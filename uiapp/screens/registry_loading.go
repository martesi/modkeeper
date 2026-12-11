package screens

import (
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func renderRegistryProgress(c *ui.Context, busy, hasResults bool) {
	theme := c.Theme()
	// Reserve the track so the results and their scroll position do not shift.
	track := ui.Row(c).FillWidth().Height(2).Shrink(0).AccessHidden(!busy)
	if busy {
		track.Role(ui.RoleStatus).Label(locales.RegistryStatusLoading())
	}
	if busy && hasResults {
		track.Background(theme.Border).Radius(1).Children(func() {
			ui.Box(c).WidthPercent(36).Height(2).Radius(1).Background(theme.Accent).AccessHidden(true)
		})
	}
}

func renderRegistrySkeleton(c *ui.Context, t uiapp.Theme, view string) {
	theme := c.Theme()
	width, _ := c.Size()
	ui.Scroll(c).Grow(1).MinWidth(0).AccessHidden(true).Children(func() {
		cardLayout(c, view, width).AccessHidden(true).Children(func() {
			for range 4 {
				ui.Column(c).FillWidth().MinWidth(0).Height(102).Shrink(0).Padding(16).Gap(10).
					Radius(t.Radius).Background(theme.Surface).Border(1, theme.Border).Children(func() {
					ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(32, 32).Shrink(0).Radius(4).Background(theme.SurfaceHover)
						ui.Box(c).WidthPercent(40).Height(10).Radius(3).Background(theme.SurfaceHover)
					})
					ui.Column(c).FillWidth().Padding(0, 0, 0, 44).Gap(8).Children(func() {
						ui.Box(c).WidthPercent(82).Height(8).Radius(3).Background(theme.SurfaceHover)
						ui.Box(c).WidthPercent(57).Height(8).Radius(3).Background(theme.SurfaceHover)
					})
				})
			}
		})
	})
}
