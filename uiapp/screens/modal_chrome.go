package screens

import "github.com/egoist/mygo/ui"

const libraryModalInset = 20

func libraryModalHeader(c *ui.Context, title, subtitle string) {
	theme := c.Theme()
	ui.Column(c).FillWidth().Shrink(0).Padding(16, 52, 12, libraryModalInset).Gap(2).
		Background(theme.Text.Alpha(.015)).BorderWidth(0, 0, 1, 0).BorderColor(theme.Border).Children(func() {
		ui.Text(c, title).FontSize(16).FontWeight(600)
		ui.Text(c, subtitle).FontSize(12).TextColor(theme.TextMuted)
	})
}

func libraryModalFooter(c *ui.Context) ui.Element {
	theme := c.Theme()
	return ui.Row(c).FillWidth().Shrink(0).Wrap().Padding(12, libraryModalInset).Gap(8).AlignItems(ui.Center).
		Background(theme.Text.Alpha(.015)).BorderWidth(1, 0, 0, 0).BorderColor(theme.Border)
}
