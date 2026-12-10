package screens

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
)

func libraryRightControls(c *ui.Context, state *LibraryState) {
	t := c.Theme()
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(6).Children(func() {
		sort := libraryToolbarButton(c, locales.LibraryToolbarSortLabel(), icons.MaterialSort, state.sortOpen).Size(32, 32).
			Background(t.Surface).Border(1, t.Border)
		if sort.Clicked() {
			state.sortOpen = !state.sortOpen
		}
		if state.sortOpen {
			ui.Popover(c, sort, &state.sortOpen, func() {
				ui.Column(c).Width(176).Gap(2).Children(func() { librarySortRows(c, &state.Sort, &state.sortOpen) })
			}).AttachTo(sort, ui.AnchorBottomEnd, ui.AnchorTopEnd)
		}
		sort.HasPopup(ui.PopupMenu).Expanded(state.sortOpen)

		filter := libraryToolbarButton(c, locales.LibraryToolbarFilterLabel(), icons.MaterialFilterList, state.Status != "all" || state.Type != "all").
			Size(32, 32).Background(t.Surface).Border(1, t.Border)
		if filter.Clicked() {
			state.filterOpen = !state.filterOpen
		}
		if state.filterOpen {
			ui.Popover(c, filter, &state.filterOpen, func() {
				ui.Column(c).Width(176).Gap(2).Children(func() {
					libraryFilterRows(c, locales.LibraryToolbarStatusLabel(), &state.Status, &state.filterOpen, libraryStatusOptions())
					libraryFilterRows(c, locales.LibraryToolbarTypeLabel(), &state.Type, &state.filterOpen, libraryTypeOptions())
				})
			}).AttachTo(filter, ui.AnchorBottomEnd, ui.AnchorTopEnd)
		}
		filter.HasPopup(ui.PopupMenu).Expanded(state.filterOpen)

		ui.Row(c).Padding(2).Gap(2).Radius(6).Background(t.SurfaceHover).Border(1, t.Border).
			Children(func() {
				for _, view := range libraryViews() {
					active := state.View == view.value
					button := libraryToolbarButton(c, view.label, view.icon, active).Size(28, 28)
					if active {
						button.Background(t.Surface).Border(1, t.Border)
					}
					libraryPairTrace(c, "view."+view.value, button)
					if button.Clicked() {
						state.View = view.value
					}
				}
			})
	})
}

func libraryToolbarButton(c *ui.Context, label string, icon *ui.SVG, active bool) ui.Element {
	t := c.Theme()
	button := ui.ButtonBase(c).Label(label).Tooltip(label).Selected(active).Center().Radius(6)
	ink := t.TextMuted
	if active {
		ink = t.Accent
	} else if button.Hovered() {
		ink = t.Text
	}
	button.Children(func() { ui.Icon(c, icon).Size(16, 16).TextColor(ink).AccessHidden(true) })
	return button
}

func librarySortRows(c *ui.Context, mode *string, open *bool) {
	key, direction, _ := strings.Cut(*mode, "-")
	for _, option := range []struct{ key, label, asc, desc string }{
		{"name", locales.LibraryToolbarSortName(), locales.LibraryToolbarSortNameAsc(), locales.LibraryToolbarSortNameDesc()},
		{"status", locales.LibraryToolbarStatusLabel(), locales.LibraryToolbarSortStatusAsc(), locales.LibraryToolbarSortStatusDesc()},
	} {
		var icon *ui.SVG
		label := option.label
		if key == option.key {
			label, icon = option.asc, icons.MaterialArrowUp
			if direction == "desc" {
				label, icon = option.desc, icons.MaterialArrowDown
			}
		}
		selection := key
		row := ui.RadioBase(c.Key(option.key), &selection, option.key).Label(label)
		libraryMenuRow(c, row, option.label, icon)
		if row.Clicked() {
			*mode = option.key + "-asc"
			if key == option.key && direction == "asc" {
				*mode = option.key + "-desc"
			}
			*open = false
		}
	}
}

func libraryFilterRows(c *ui.Context, title string, current *string, open *bool, options []libraryOption) {
	ui.Text(c, title).FontSize(11).TextColor(c.Theme().TextMuted).Padding(4, 8, 1)
	for _, option := range options {
		row := ui.RadioBase(c, current, option.value).Label(option.label)
		var icon *ui.SVG
		if *current == option.value {
			icon = icons.MaterialCheck
		}
		libraryMenuRow(c, row, option.label, icon)
		if row.Clicked() {
			*open = false
		}
	}
}

func libraryMenuRow(c *ui.Context, row ui.Element, label string, icon *ui.SVG) {
	t := c.Theme()
	row.FillWidth().Height(28).Padding(0, 8).Radius(4).AlignItems(ui.Center).Justify(ui.SpaceBetween)
	if icon != nil || row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		ui.Text(c, label).FontSize(12)
		if icon != nil {
			ui.Icon(c, icon).Size(14, 14).TextColor(t.Accent).AccessHidden(true)
		}
	})
}
