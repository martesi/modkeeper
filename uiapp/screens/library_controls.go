package screens

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
)

var (
	libraryManageIcon = icons.MaterialFolderOpen
	librarySyncIcon   = icons.MaterialSync
	libraryFolderIcon = icons.MaterialCreateFolder
	libraryAddIcon    = icons.MaterialAdd
	libraryTypeIcon   = libraryIcon(`<path d="M20 13l-7-7H5v8l7 7zM8 9h.1m6-5 8 8"/>`)
	libraryListIcon   = icons.MaterialList
	libraryBulkIcon   = icons.MaterialExpandMore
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
			if icon == libraryBulkIcon {
				ui.Text(c, label).SingleLine().TextColor(ink)
			}
			ui.Icon(c, icon).Size(15, 15).TextColor(ink).AccessHidden(true)
			if icon != libraryBulkIcon {
				ui.Text(c, label).SingleLine().TextColor(ink)
			}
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
		{"grid", locales.LibraryToolbarViewModeGrid(), icons.MaterialGrid},
	}
}

type libraryBulkOption struct {
	value models.BulkAction
	label string
	icon  *ui.SVG
}

func libraryBulkOptions() []libraryBulkOption {
	return []libraryBulkOption{
		{models.BulkActionEnable, locales.LibraryBulkEnableSelected(), icons.MaterialCheckCircle},
		{models.BulkActionDisable, locales.LibraryBulkDisableSelected(), icons.MaterialCancel},
		{models.BulkActionDelete, locales.LibraryBulkDeleteSelected(), icons.MaterialDelete},
	}
}

// libraryBulkMenuItem uses a text label and the corresponding Stitch action icon.
func libraryBulkMenuItem(c *ui.Context, action libraryBulkOption) ui.Element {
	t := c.Theme()
	row := ui.ButtonBase(c).Label(action.label).FillWidth().Height(28).Padding(0, 8).Radius(4).
		AlignItems(ui.Center).Justify(ui.Start).Gap(6)
	ink := t.TextMuted
	if action.value == models.BulkActionEnable {
		ink = t.Accent
	}
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		ui.Icon(c, action.icon).Size(15, 15).TextColor(ink).AccessHidden(true)
		ui.Text(c, action.label).FontSize(12)
	})
	return row
}
