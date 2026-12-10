package screens

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
)

var (
	libraryManageIcon = icons.Settings2
	librarySyncIcon   = icons.RefreshCW
	libraryFolderIcon = libraryIcon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
	libraryAddIcon    = libraryIcon(`<path d="M12 5v14M5 12h14"/>`)
	librarySortIcon   = libraryIcon(`<path d="m3 8 4-4 4 4M7 4v16m6-4 4 4 4-4m-4 4V4"/>`)
	libraryFilterIcon = libraryIcon(`<path d="M3 6h18M6 12h12M10 18h4"/>`)
	libraryTypeIcon   = libraryIcon(`<path d="M20 13l-7-7H5v8l7 7zM8 9h.1m6-5 8 8"/>`)
	libraryBulkIcon   = libraryIcon(`<path d="m3 6 2 2 4-4M12 6h9m-18 6 2 2 4-4m3 2h9m-18 6 2 2 4-4m3 2h9"/>`)
	libraryListIcon   = libraryIcon(`<path d="M8 6h12M8 12h12M8 18h12M4 6h.1M4 12h.1M4 18h.1"/>`)
	libraryGridIcon   = libraryIcon(`<rect x="4" y="4" width="16" height="16" rx="2"/><path d="M4 12h16M12 4v16"/>`)
)

func libraryIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

func libraryHeaderAction(c *ui.Context, label string, icon *ui.SVG, primary, disabled bool) ui.Element {
	theme := c.Theme()
	width, _ := c.Size()
	if width < 650 {
		return libraryControl(c, label, icon, false, primary, disabled)
	}
	button := ui.ButtonBase(c).Label(label).Tooltip(label).Height(32).Padding(6, 10).Radius(6).Shrink(0).
		Border(1, theme.Border).Disabled(disabled)
	ink := theme.Text
	if disabled {
		ink = theme.TextMuted
	} else if primary {
		button.Background(theme.Accent)
		ink = theme.AccentText
	} else if button.Hovered() {
		button.Background(theme.SurfaceHover)
	} else {
		button.Background(theme.Surface)
	}
	button.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).Size(16, 16).TextColor(ink)
			ui.Text(c, label).SingleLine().TextColor(ink)
		})
	})
	return button
}

type libraryAddHover struct {
	hovered   bool
	dismissAt time.Time
}

func libraryAddActions(c *ui.Context, pickArchive, pickFolder func()) {
	if pickFolder == nil {
		if libraryHeaderAction(c, locales.LibraryActionsAddMod(), libraryAddIcon, true, pickArchive == nil).Clicked() && pickArchive != nil {
			pickArchive()
		}
		return
	}
	group := ui.Row(c).Shrink(0).ZIndex(2)
	group.Children(func() {
		add := libraryHeaderAction(c, locales.LibraryActionsAddMod(), libraryAddIcon, true, pickArchive == nil)
		if add.Clicked() && pickArchive != nil {
			pickArchive()
		}
		theme := c.Theme()
		const menuWidth = 148
		anchor := add.Bounds()
		right := min(0, anchor.X+anchor.W-menuWidth)
		menu := ui.Column(c).Absolute().Right(right).Top(32).Width(menuWidth).Padding(4).Radius(6).
			Background(theme.Surface).Border(1, theme.Border)
		anchorHovered, menuHovered := group.Hovered(), menu.Hovered()
		hovered := anchorHovered || menuHovered
		hover := ui.Local(menu, "folder-menu-hover", func() libraryAddHover { return libraryAddHover{} })
		now := c.Now()
		if !hovered && hover.hovered {
			// The menu extends left of the narrow Add button. Allow the pointer to cross that gap.
			hover.dismissAt = now.Add(150 * time.Millisecond)
		}
		hover.hovered = hovered
		remaining := hover.dismissAt.Sub(now)
		if !hovered && remaining > 0 {
			c.After(remaining)
		}
		menu.Hidden(!hovered && remaining <= 0 && !group.FocusWithin()).Children(func() {
			label := locales.LibraryActionsAddFolder()
			folder := ui.ButtonBase(c).Label(label).FillWidth().Height(28).Padding(0, 8).
				AlignItems(ui.Center).Justify(ui.Start).Gap(6).Radius(4)
			if folder.Hovered() {
				folder.Background(theme.SurfaceHover)
			}
			folder.Children(func() {
				ui.Icon(c, libraryFolderIcon).Size(15, 15).TextColor(theme.TextMuted)
				ui.Text(c, label).FontSize(12)
			})
			if folder.Clicked() {
				pickFolder()
			}
		})
	})
}

func libraryControl(c *ui.Context, label string, icon *ui.SVG, selected, primary, disabled bool) ui.Element {
	theme := c.Theme()
	button := ui.ButtonBase(c).Label(label).Tooltip(label).Selected(selected).Size(32, 32).Shrink(0).Center().Radius(4).Disabled(disabled)
	ink := theme.Text
	if primary {
		button.Background(theme.Accent)
		ink = theme.AccentText
	} else if selected {
		button.Background(theme.Accent.Alpha(.18))
		ink = theme.Accent
	} else if button.Hovered() {
		button.Background(theme.SurfaceHover)
	}
	if disabled {
		ink = theme.TextMuted
	}
	button.Children(func() { ui.Icon(c, icon).Size(20, 20).TextColor(ink) })
	return button
}

type libraryOption struct{ value, label string }

func libraryOptions(c *ui.Context, label string, icon *ui.SVG, open *bool, current *string, options []libraryOption) ui.Element {
	anchor := libraryControl(c, label, icon, *open, false, false)
	if anchor.Clicked() {
		*open = !*open
	}
	if !*open {
		return anchor
	}
	ui.Popover(c, anchor, open, func() {
		ui.Column(c).MinWidth(176).Gap(2).Children(func() {
			for _, option := range options {
				row := ui.RadioBase(c, current, option.value).Label(option.label).FillWidth().Padding(6, 8).Radius(4)
				if *current == option.value {
					row.Background(c.Theme().Accent.Alpha(.18))
				}
				row.Children(func() { ui.Text(c, option.label) })
				if row.Clicked() {
					*open = false
				}
			}
		})
	})
	return anchor
}

func librarySortOptions() []libraryOption {
	return []libraryOption{
		{"name-asc", locales.LibraryToolbarSortNameAsc()},
		{"name-desc", locales.LibraryToolbarSortNameDesc()},
		{"updated-desc", locales.LibraryToolbarSortUpdatedDesc()},
		{"installed-desc", locales.LibraryToolbarSortInstalledDesc()},
		{"installed-asc", locales.LibraryToolbarSortInstalledAsc()},
	}
}

func libraryStatusOptions() []libraryOption {
	return []libraryOption{
		{"all", locales.LibraryToolbarFilterAll()},
		{"enabled", locales.LibraryToolbarFilterEnabled()},
		{"disabled", locales.LibraryToolbarFilterDisabled()},
	}
}

func libraryTypeOptions() []libraryOption {
	return []libraryOption{
		{"all", locales.LibraryToolbarTypeFilterAll()},
		{"client", locales.LibraryToolbarTypeFilterClient()},
		{"server", locales.LibraryToolbarTypeFilterServer()},
		{"both", locales.LibraryToolbarTypeFilterBoth()},
		{"unknown", locales.LibraryToolbarTypeFilterUnknown()},
	}
}

type libraryViewOption struct {
	value, label string
	icon         *ui.SVG
}

func libraryViews() []libraryViewOption {
	return []libraryViewOption{
		{"list", locales.LibraryToolbarViewModeList(), libraryListIcon},
		{"grid", locales.LibraryToolbarViewModeGrid(), libraryGridIcon},
	}
}

type libraryBulkOption struct {
	value models.BulkAction
	label string
}

func libraryBulkOptions() []libraryBulkOption {
	return []libraryBulkOption{
		{models.BulkActionEnable, locales.LibraryBulkEnableSelected()},
		{models.BulkActionDisable, locales.LibraryBulkDisableSelected()},
		{models.BulkActionDelete, locales.LibraryBulkDeleteSelected()},
	}
}
