package screens

import (
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

type libraryListColumns struct {
	kind, status float32
}

func libraryListHeader(c *ui.Context, theme uiapp.Theme, columns libraryListColumns) {
	label := func(key, text string) func() ui.Element {
		return func() ui.Element {
			element := ui.Text(c, text).FontSize(theme.FontSmall).SingleLine().TextColor(c.Theme().TextMuted)
			libraryPairTrace(c, "header."+key, element)
			return element
		}
	}
	header := columns.row(c, "mod-list-header", true, nil, nil, label("name", "Name"), label("type", "Type"), func() {
		label("status", "Enabled")().FillWidth()
	})
	// Match the Wails header and its surrounding spacing before the first row.
	libraryPairTrace(c, "list.header", header.MinHeight(31).Shrink(0))
}

func libraryListMod(c *ui.Context, theme uiapp.Theme, columns libraryListColumns, m models.ModSummary, selectMod, enableMod func()) ui.Element {
	row := columns.row(c, "mod."+m.ID, false, selectMod, func() {
		libraryPairTrace(c, "avatar."+m.Name, libraryAvatar(c, m.Name, 24))
	}, func() ui.Element {
		name := ui.Text(c, m.Name).FontSize(theme.FontBody).SingleLine().Ellipsis("…").Tooltip(m.Name)
		libraryPairTrace(c, "name."+m.Name, name)
		return name
	}, func() ui.Element {
		kind := ui.Text(c, string(m.Type)).FontSize(theme.FontSmall).SingleLine().TextColor(c.Theme().TextMuted)
		libraryPairTrace(c, "type."+m.Name, kind)
		return kind
	}, enableMod)
	libraryPairTrace(c, "row."+m.Name, row)
	return row
}

func (columns libraryListColumns) row(c *ui.Context, label string, header bool, selection, avatar func(), name, kind func() ui.Element, status func()) ui.Element {
	row := ui.Row(c).FillWidth().Padding(4, 8).Gap(8).AlignItems(ui.Center).Label(label)
	if !header {
		row.MinHeight(36).Shrink(0).Radius(6).Background(c.Theme().Surface).Border(1, c.Theme().Border)
	}
	row.Children(func() {
		for i, draw := range []func(){selection, avatar} {
			slot := ui.Box(c).Width(float32(16 + i*8)).Shrink(0)
			if draw != nil {
				slot.Children(draw)
			}
		}
		name().Grow(1).MinWidth(0)
		kind().Width(columns.kind).Shrink(0)
		slot := ui.Box(c).Width(columns.status).Shrink(0)
		if !header {
			slot.Padding(0, 0, 0, 8)
		}
		slot.Children(status)
	})
	return row
}
