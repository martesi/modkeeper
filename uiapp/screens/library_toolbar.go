package screens

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
)

func libraryRightControls(state *LibraryState, sortMode *ui.Signal[string]) {
	ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(6)).Children(func() {
		sort := libraryToolbarButton(locales.LibraryToolbarSortLabel(), icons.MaterialSort, false).
			Style(s.Width(32), s.Height(32), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		menu := sort.MenuBase(ui.NewSignal(false))
		menu.Popup(func(panel ui.Element) {
			// A neighboring button's hover tip can appear above this menu.
			// Escape from the focused menu must still close it in one press.
			panel.OnShortcut(0, ui.KeyEscape, menu.Close)
			panel.Style(s.Width(176), s.Gap(2), s.Padding(4), s.Radius(8), s.Background(s.Palette.Background),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.18)})).
				Children(func() { librarySortRows(state, menu, sortMode) })
		}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4})

		filter := libraryToolbarButton(locales.LibraryToolbarFilterLabel(), icons.MaterialFilterList, state.Status != "all" || state.Type != "all").
			Style(s.Width(32), s.Height(32), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		filterOpen := ui.NewSignal(state.filterOpen)
		filter.OnClick(func() { filterOpen.Set(!filterOpen.Peek()) })
		ui.Watch(filterOpen.Get, func(value, _ bool) { state.filterOpen = value })
		ui.Popover(filter, filterOpen, func(panel ui.Element) {
			panel.Style(s.Width(176), s.Gap(2)).Children(func() {
				libraryFilterRows(locales.LibraryToolbarStatusLabel(), &state.Status, filterOpen, libraryStatusOptions(), state.Refresh)
				libraryFilterRows(locales.LibraryToolbarTypeLabel(), &state.Type, filterOpen, libraryTypeOptions(), state.Refresh)
			})
		}, ui.Placement{Side: ui.SideBottom, Align: s.End})
		filter.HasPopup(ui.PopupMenu).Expanded(filterOpen)

		ui.Row().Style(s.Padding(2), s.Gap(2), s.Radius(6), s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).
			Children(func() {
				for _, view := range libraryViews() {
					active := state.View == view.value
					button := libraryToolbarButton(view.label, view.icon, active).Style(s.Width(28), s.Height(28))
					if active {
						button.Style(s.Background(s.Palette.Surface)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
					}
					libraryPairTrace("view."+view.value, button)
					button.OnClick(func() {
						state.View = view.value
						state.Refresh()
					})
				}
			})
	})
}

func libraryToolbarButton(label string, icon *ui.SVG, active bool) ui.Element {
	button := ui.ButtonBase().Label(label).Tooltip(label).Checked(active).Style(s.Align(s.Center), s.Justify(s.Center), s.Radius(6))
	over := ui.NewSignal(false)
	button.OnHover(over.Set)
	ink := func() s.Color {
		if active {
			return s.Palette.Accent
		}
		if over.Get() {
			return s.Palette.Text
		}
		return s.Palette.TextMuted
	}
	button.Children(func() { ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(ink)).AccessHidden(true) })
	return button
}

func librarySortRows(state *LibraryState, menu *ui.MenuParts, sortMode *ui.Signal[string]) {
	key, direction, _ := strings.Cut(state.Sort, "-")
	selection := ui.NewSignal(key)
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
		row := menu.RadioItem(selection, option.key).Key(option.key).Label(label).FocusRingOffset(0)
		libraryMenuRow(row, option.label, icon)
		row.OnClick(func() {
			state.Sort = option.key + "-asc"
			if key == option.key && direction == "asc" {
				state.Sort = option.key + "-desc"
			}
			sortMode.Set(state.Sort)
		})
	}
}

func libraryFilterRows(title string, current *string, open *ui.Signal[bool], options []libraryOption, refresh func()) {
	ui.Text(title).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted)).Style(s.Padding(4, 8, 1))
	selected := ui.NewSignal(*current)
	for _, option := range options {
		row := ui.RadioBase(selected, option.value).Label(option.label)
		var icon *ui.SVG
		if *current == option.value {
			icon = icons.MaterialCheck
		}
		libraryMenuRow(row, option.label, icon)
		row.OnClick(func() {
			*current = option.value
			open.Set(false)
			refresh()
		})
	}
}

func libraryMenuRow(row ui.Element, label string, icon *ui.SVG) {
	row.Style(s.Width(s.Fill), s.Height(28), s.Padding(0, 8), s.Radius(4), s.Align(s.Center),
		s.Justify(s.SpaceBetween), s.Hover(s.Background(s.Palette.SurfaceHover)))
	if icon != nil {
		row.Style(s.Background(s.Palette.SurfaceHover))
	}
	row.Children(func() {
		ui.Text(label).Style(s.FontSize(12))
		if icon != nil {
			ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent)).AccessHidden(true)
		}
	})
}
