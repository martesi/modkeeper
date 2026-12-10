package screens

import (
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
)

const cardGridBreakpoint = 768

var modPackageIcon = libraryIcon(`<path d="M5 4h5a2 2 0 1 1 4 0h5v5a2 2 0 1 0 0 4v6h-5a2 2 0 1 0-4 0H5v-6a2 2 0 1 0 0-4z"/>`)

func cardLayout(c *ui.Context, view string, width float32) ui.Element {
	if view == "list" {
		return ui.Column(c).FillWidth().Gap(8)
	}
	columns := 1
	if width >= cardGridBreakpoint {
		columns = 2
	}
	return ui.Grid(c).Columns(columns).FillWidth().Gap(12)
}

func libraryCard(c *ui.Context, theme uiapp.Theme, m models.ModSummary, view string, selected bool, selectMod, rowActions func()) ui.Element {
	t := c.Theme()
	surface, border := t.Surface, t.Border
	if selected {
		surface, border = t.Accent.Alpha(.09), t.Accent.Alpha(.50)
	}
	label := locales.LibraryCardGroupName(m.Name)
	if view == "list" {
		label = locales.LibraryListRowName(m.Name)
	}
	card := ui.Column(c).FillWidth().MinWidth(0).MinHeight(90).Shrink(0).Padding(16).Gap(6).
		Radius(theme.Radius).Background(surface).Border(1, border).Label(label)
	card.Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
			selectMod()
			avatar := ui.Box(c).Size(32, 32).Shrink(0).Center().Radius(6).
				Background(t.Accent.Alpha(.08)).Border(1, t.Accent.Alpha(.18)).AccessHidden(true)
			avatar.Children(func() { ui.Icon(c, modPackageIcon).Size(16, 16).TextColor(t.Accent) })
			libraryPairTrace(c, "avatar."+m.Name, avatar)
			ui.Row(c).Grow(1).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				name := ui.Text(c, m.Name).FontSize(theme.FontBody).FontWeight(600).MinWidth(0).
					Shrink(1).SingleLine().Ellipsis("…").Tooltip(m.Name)
				libraryPairTrace(c, "name."+m.Name, name)
				kind := ui.Row(c).Height(20).Padding(0, 8).Shrink(0).AlignItems(ui.Center).
					Radius(4).Background(t.Text.Alpha(.04)).Border(1, t.Border)
				kind.Children(func() {
					ui.Text(c, libraryModTypeLabel(m.Type)).FontSize(11).FontWeight(500).TextColor(t.TextMuted).SingleLine()
				})
				libraryPairTrace(c, "type."+m.Name, kind)
				if m.Version != nil && *m.Version != "" {
					version := *m.Version
					ui.Row(c).MaxWidth(92).Padding(0, 6).Shrink(0).Radius(999).Background(t.Text.Alpha(.1)).Children(func() {
						ui.Text(c, version).FontSize(11).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(version)
					})
				}
			})
			ui.Row(c).Gap(4).Shrink(0).AlignItems(ui.Center).Children(rowActions)
		})
		if m.SourcePath != nil && *m.SourcePath != "" {
			path := *m.SourcePath
			ui.Text(c, path).Margin(0, 0, 0, 60).FillWidth().MinWidth(0).SingleLine().Ellipsis("…").
				FontSize(11).TextColor(t.TextMuted).Tooltip(path)
		}
	})
	libraryPairTrace(c, "row."+m.Name, card)
	return card
}

func libraryModTypeLabel(kind models.ModType) string {
	switch kind {
	case models.ModTypeClient:
		return locales.LibraryListTypeClient()
	case models.ModTypeServer:
		return locales.LibraryListTypeServer()
	case models.ModTypeBoth:
		return locales.LibraryListTypeBoth()
	default:
		return locales.LibraryListTypeUnknown()
	}
}

func libraryModMenu(c *ui.Context, mod models.ModSummary, requestDelete func()) {
	more := libraryControl(c, locales.LibraryCardMore(mod.Name), icons.MaterialMore, false, false, false).Size(28, 28)
	more.PopoverMenuButton(func(menu *ui.Menu) {
		if menu.Item(locales.LibraryCardDelete()).Icon(icons.MaterialDeleteMenuIcon).IconColor(c.Theme().Danger).Chosen() {
			requestDelete()
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
}
