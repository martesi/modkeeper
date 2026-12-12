package screens

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

const webPickerReadTimeout = 10 * time.Second

func webPickerPathInput(c *ui.Context, label string, draft *string) ui.Element {
	return ui.TextInput(c, draft).Label(label).Font("monospace").FontSize(12).MinWidth(0).Height(32).Padding(0, 12)
}

func webPickerList(c *ui.Context, label string, parent, rows, footer func()) {
	theme := c.Theme()
	ui.Column(c).FillWidth().Radius(6).Border(1, theme.Border).Background(theme.Surface).Label(label).Children(func() {
		up := ui.ButtonBase(c).Label(locales.PickerParentFolder()).FillWidth().Height(32).Padding(0, 12).Disabled(parent == nil).
			BorderWidth(0, 0, 1, 0).BorderColor(theme.Border)
		if up.Hovered() {
			up.Background(theme.SurfaceHover)
		}
		up.Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, hostParentIcon).Size(14, 14).TextColor(theme.TextMuted).Shrink(0)
				ui.Text(c, "..").Font("monospace").FontSize(12).TextColor(theme.TextMuted).Grow(1)
				ui.Text(c, locales.PickerParentFolder()).FontSize(11).TextColor(theme.TextMuted)
			})
		})
		if parent != nil && up.Clicked() {
			parent()
		}
		ui.Scroll(c).FillWidth().MaxHeight(160).Children(rows)
		if footer != nil {
			ui.Row(c).FillWidth().Padding(8).Justify(ui.Center).Children(footer)
		}
	})
}

var hostParentIcon = libraryIcon(`<path d="M12 20V4m-6 6 6-6 6 6"/>`)

// webPickerEntry returns the folder opener. The optional action is distinct from navigation.
func webPickerEntry(c *ui.Context, entry uiapp.DirectoryEntry, openerLabel string, selected bool, action func()) ui.Element {
	theme := c.Theme()
	row := ui.Row(c).FillWidth().Height(32).Gap(8).AlignItems(ui.Center).Padding(0, 12).
		BorderWidth(0, 0, 1, 0).BorderColor(theme.Border)
	if selected {
		row.Background(theme.Accent.Alpha(.045))
	}
	var opener ui.Element
	row.Children(func() {
		icon, name := libraryTypeIcon, entry.Name
		if entry.IsDir {
			icon, name = libraryFolderIcon, entry.Name+"/"
		}
		ui.Icon(c, icon).Size(14, 14).TextColor(theme.TextMuted).Shrink(0)
		if entry.IsDir {
			opener = ui.ButtonBase(c).Label(openerLabel).Tooltip(entry.Name).Height(30).Grow(1).MinWidth(0).Justify(ui.Start)
			if opener.Hovered() {
				opener.Background(theme.SurfaceHover)
			}
			opener.Children(func() {
				ui.Text(c, name).FontSize(12).SingleLine().Ellipsis("…").MinWidth(0)
			})
		} else {
			ui.Text(c, name).FontSize(12).SingleLine().Ellipsis("…").Tooltip(name).Grow(1).MinWidth(0)
		}
		if action != nil {
			action()
		}
	})
	return opener
}
