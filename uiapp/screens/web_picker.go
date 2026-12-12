package screens

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

const webPickerReadTimeout = 10 * time.Second

func webPickerPathInput(label string, draft *ui.Signal[string]) *ui.TextInputElement {
	input := ui.TextInput(draft)
	input.Label(label).Style(s.Font("monospace"), s.FontSize(12), s.MinWidth(0), s.Height(32), s.Padding(0, 12))
	return input
}

func webPickerList(label string, parent, rows, footer func()) {
	ui.Column().Style(s.Width(s.Fill), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface)).Label(label).Children(func() {
		up := ui.ButtonBase().Label(locales.PickerParentFolder()).Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 12), s.BorderColor(s.Palette.
			Border), s.BorderWidth(0, 0, 1, 0)).Disabled(parent == nil)

		up.Style(s.Hover(s.Background(s.Palette.SurfaceHover))).OnClick(parent)

		up.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(hostParentIcon).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Text("..").Style(s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1))
				ui.Text(locales.PickerParentFolder()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(160)).Children(rows)
		if footer != nil {
			ui.Row().Style(s.Width(s.Fill), s.Padding(8), s.Justify(s.Center)).Children(footer)
		}
	})
}

var hostParentIcon = libraryIcon(`<path d="M12 20V4m-6 6 6-6 6 6"/>`)

// webPickerEntry returns the folder opener. The optional action is distinct from navigation.
func webPickerEntry(entry uiapp.DirectoryEntry, openerLabel string, selected bool, action func()) ui.Element {
	row := ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Gap(8), s.Align(s.Center), s.Padding(0, 12), s.BorderColor(s.Palette.
		Border), s.BorderWidth(0, 0, 1, 0))
	if selected {
		row.Style(s.Background(s.Palette.Accent.Alpha(.045)))
	}
	var opener ui.Element
	row.Children(func() {
		icon, name := libraryTypeIcon, entry.Name
		if entry.IsDir {
			icon, name = libraryFolderIcon, entry.Name+"/"
		}
		ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		if entry.IsDir {
			opener = ui.ButtonBase().Label(openerLabel).Tooltip(entry.Name).Style(s.Height(30), s.Grow(1), s.MinWidth(0), s.Justify(s.Start))
			opener.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))

			opener.Children(func() {
				ui.Text(name).Style(s.FontSize(12), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			})
		} else {
			ui.Text(name).Style(s.FontSize(12), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0)).Tooltip(name)
		}
		if action != nil {
			action()
		}
	})
	return opener
}
