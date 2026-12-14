package screens

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
)

const (
	cardGridBreakpoint    = 768
	compactCardBreakpoint = 400
)

var modPackageIcon = libraryIcon(`<path d="M5 4h5a2 2 0 1 1 4 0h5v5a2 2 0 1 0 0 4v6h-5a2 2 0 1 0-4 0H5v-6a2 2 0 1 0 0-4z"/>`)

func cardLayout(view string, width float32) ui.Element {
	return cardLayoutWithColumns(view, s.Columns(s.Repeat(cardGridColumns(width), s.Fr(1))))
}

func cardLayoutWithColumns(view string, columns s.Attr) ui.Element {
	gap := s.Gap(12)
	if view == "list" {
		return ui.Column().Style(s.Width(s.Fill), gap)
	}
	return ui.Box().Style(columns, s.Width(s.Fill), gap)
}

func cardGridColumns(width float32) int {
	if width >= cardGridBreakpoint {
		return 2
	}
	return 1
}

func libraryCard(theme uiapp.Theme, m models.ModSummary, view string, selected bool, selectMod, rowActions func()) ui.Element {
	c := ui.Current()
	surface, border := s.Palette.Surface, s.Palette.Border
	if selected {
		surface, border = s.Palette.Accent.Alpha(.09), s.Palette.Accent.Alpha(.50)
	}
	label := locales.LibraryCardGroupName(m.Name)
	if view == "list" {
		label = locales.LibraryListRowName(m.Name)
	}
	viewportWidth := c.Size().Get().Width
	compact := viewportWidth < compactCardBreakpoint
	rowGap, bodyGap, typePadding := float32(12), float32(8), float32(8)
	if compact {
		rowGap, bodyGap, typePadding = 4, 4, 4
	}
	card := ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.MinHeight(90), s.NoShrink(true), s.Padding(16), s.Gap(6), s.Radius(theme.Radius), s.Background(surface), s.BorderWidth(1), s.BorderColor(border)).Label(label)
	card.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
			selectMod()
			avatar := ui.Box().Style(s.Width(32), s.Height(32), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(6), s.Background(s.Palette.
				Accent.Alpha(.08)), s.BorderWidth(1), s.BorderColor(s.Palette.
				Accent.Alpha(.18))).AccessHidden(true)
			avatar.Children(func() { ui.Icon(modPackageIcon).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent)) })
			libraryPairTrace("avatar."+m.Name, avatar)
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(bodyGap), s.Align(s.Center)).Children(func() {
				name := ui.Text(m.Name).Style(s.FontSize(theme.FontBody), s.FontWeight(600), s.MinWidth(24), s.Shrink(1), s.SingleLine(true), s.Ellipsis("…")).Tooltip(m.Name)
				libraryPairTrace("name."+m.Name, name)
				kindLabel := libraryModTypeLabel(m.Type)
				kindText := kindLabel
				if m.Type == models.ModTypeBoth && compact {
					kindText = locales.LibraryListTypeBothCompact()
				}
				kind := ui.Row().Style(s.Height(20), s.Padding(0, typePadding), s.MinWidth(0), s.NoShrink(true), s.Align(s.Center), s.Radius(4), s.Background(s.Palette.
					Text.Alpha(.04)), s.BorderWidth(1), s.BorderColor(s.Palette.
					Border))
				if m.Type == models.ModTypeBoth && !compact {
					kind.Style(s.Shrink(.15))
				}
				kind.Children(func() {
					ui.Text(kindText).Label(kindLabel).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…")).Tooltip(kindLabel)
				})
				libraryPairTrace("type."+m.Name, kind)
				if m.Version != nil && *m.Version != "" {
					version := *m.Version
					ui.Row().Style(s.MinWidth(40), s.MaxWidth(92), s.Padding(0, 6), s.Shrink(1), s.Radius(999), s.Background(s.Palette.Text.Alpha(.1))).Children(func() {
						ui.Text(version).Style(s.FontSize(11), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…")).Tooltip(version)
					})
				}
			})
			ui.Row().Style(s.Gap(4), s.NoShrink(true), s.Align(s.Center)).Children(rowActions)
		})
		if m.SourcePath != nil && *m.SourcePath != "" {
			path := *m.SourcePath
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(0, 0, 0, 60)).Children(func() {
				ui.Text(path).Style(s.Width(s.Fill), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(11), s.TextColor(s.Palette.
					TextMuted)).Tooltip(path)
			})
		}
	})
	libraryPairTrace("row."+m.Name, card)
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

func libraryModMenu(mod models.ModSummary, requestDelete func(ui.Element)) {
	more := libraryControl(locales.LibraryCardMore(mod.Name), icons.MaterialMore, false, false, false).Style(s.Width(28), s.Height(28))
	more.PopoverMenuButton(func(menu *ui.Menu) {
		menu.Item(locales.LibraryCardDelete()).Icon(icons.MaterialDeleteMenuIcon).IconColor(s.Palette.Danger).OnClick(func() {
			requestDelete(more)
		})
	}, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideBottom, Align: s.End}})
}
