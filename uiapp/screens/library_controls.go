package screens

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
)

var (
	libraryManageIcon = icons.MaterialFolderOpen
	librarySyncIcon   = icons.MaterialSync
	libraryPurgeIcon  = libraryIcon(`<path d="m14 3-3 7m-3 0 6 3m-7-1-3 6 8 3 3-7"/><path d="m8 15-2 4m5-3-2 4"/>`)
	libraryFolderIcon = icons.MaterialCreateFolder
	libraryAddIcon    = icons.MaterialAdd
	libraryTypeIcon   = libraryIcon(`<path d="M20 13l-7-7H5v8l7 7zM8 9h.1m6-5 8 8"/>`)
	libraryListIcon   = icons.MaterialList
	libraryBulkIcon   = icons.MaterialExpandMore
)

func libraryIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

func libraryHeaderAction(label string, icon *ui.SVG, primary, disabled bool) ui.Element {
	c := ui.Current()
	size := c.Size()
	wide := func() bool { return size.Get().Width >= 650 }
	iconSize := func() float32 {
		if wide() {
			return 15
		}
		return 20
	}
	ink := s.Palette.Text
	fill := s.Palette.Surface
	if primary {
		ink, fill = s.Palette.AccentText, s.Palette.Accent
	}
	if disabled {
		ink, fill = s.Palette.TextMuted, s.Palette.Surface
	}
	button := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Height(32), s.NoShrink(true), s.Background(fill),
		s.Dynamic(func() s.Attr {
			if wide() {
				return s.Of(s.Padding(6, 10), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
			}
			return s.Of(s.Width(32), s.Radius(4), s.Align(s.Center), s.Justify(s.Center))
		})).Disabled(disabled)
	if !primary && !disabled {
		button.Style(
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Pressed(s.Background(s.Palette.SurfacePressed)),
			uiapp.MKButtonColorMotion(),
		)
	}
	button.Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			if icon == libraryBulkIcon {
				ui.Show(wide, func() { ui.Text(label).Style(s.SingleLine(true), s.TextColor(ink)) })
			}
			ui.Icon(icon).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(ink)).AccessHidden(true)
			if icon != libraryBulkIcon {
				ui.Show(wide, func() { ui.Text(label).Style(s.SingleLine(true), s.TextColor(ink)) })
			}
		})
	})
	return button
}

func libraryAddActions(pickArchive, pickFolder func(), disabled ...bool) {
	busy := len(disabled) > 0 && disabled[0]
	if pickFolder == nil {
		libraryHeaderAction(locales.LibraryActionsAddMod(), libraryAddIcon, true, busy || pickArchive == nil).OnClick(pickArchive)
		return
	}
	if busy {
		pickArchive, pickFolder = nil, nil
	}
	librarySplitAction(locales.LibraryActionsAddMod(), libraryAddIcon, true,
		locales.LibraryActionsMoreAdd(), locales.LibraryActionsAddFolder(), libraryFolderIcon, false, pickArchive, pickFolder)
}

func librarySplitAction(label string, icon *ui.SVG, primary bool, moreLabel, itemLabel string, itemIcon *ui.SVG, danger bool, run, secondary func()) {
	c := ui.Current()
	shown := ui.NewSignal(false)
	group := ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.ZIndex(2))
	width := c.Size()
	wide := func() bool { return width.Get().Width >= 650 }
	var overGroup, overMenu, dismissed bool
	var leave func()
	ui.OnCleanup(func() {
		if leave != nil {
			leave()
		}
	})
	update := func() {
		if leave != nil {
			leave()
			leave = nil
		}
		if dismissed || secondary == nil {
			return
		}
		if overGroup || overMenu || group.FocusWithin() {
			shown.Set(true)
			return
		}
		// Crossing the small gap below the trigger must not hide the menu.
		leave = c.After(150*time.Millisecond, func() {
			if !overGroup && !overMenu && !group.FocusWithin() {
				shown.Set(false)
			}
		})
	}
	group.OnHover(func(in bool) {
		overGroup = in
		if in {
			dismissed = false
		}
		update()
	}).OnFocusLeave(func() {
		dismissed = false
		shown.Set(false)
	})
	group.Children(func() {
		ink, iconInk, fill := s.Palette.Text, s.Palette.TextMuted, s.Palette.Surface
		hover, pressed, divider := s.Palette.SurfaceHover, s.Palette.SurfacePressed, s.Palette.Border
		if primary {
			ink, iconInk, fill = s.Palette.AccentText, s.Palette.AccentText, s.Palette.Accent
			hover, pressed, divider = s.Palette.AccentHover, s.Palette.AccentPressed, s.Palette.AccentText.Alpha(.24)
		}
		segment := func(name string, disabled bool, radii s.Attr) ui.Element {
			btn := ui.ButtonBase().Label(name).Disabled(disabled).Style(s.Height(32), radii,
				s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(fill), s.TextColor(ink),
				s.BorderWidth(1), s.BorderColor(divider), s.FontSize(12), uiapp.MKButtonColorMotion())
			if !disabled {
				btn.Style(s.Hover(s.Background(hover)), s.Pressed(s.Background(pressed)))
			} else {
				btn.Style(s.Opacity(.55))
			}
			return btn
		}
		closeMenu := func() {
			dismissed = true
			shown.Set(false)
		}
		main := segment(label, run == nil, s.Radius(6, 0, 0, 6)).
			Style(s.Dynamic(func() s.Attr {
				if wide() {
					return s.Padding(0, 10)
				}
				return s.Width(32)
			}))
		main.OnClick(func() {
			closeMenu()
			if run != nil {
				run()
			}
		}).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Icon(icon).Style(s.Width(15), s.Height(15), s.TextColor(iconInk)).AccessHidden(true)
				ui.Show(wide, func() { ui.Text(label).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(ink)) })
			})
		})
		more := segment(moreLabel, secondary == nil, s.Radius(0, 6, 6, 0)).
			Style(s.Width(27), s.BorderWidth(1, 1, 1, 0)).
			HasPopup(ui.PopupMenu).Expanded(shown)
		more.Children(func() {
			ui.Icon(libraryBulkIcon).Style(s.Width(15), s.Height(15), s.TextColor(iconInk)).AccessHidden(true)
		})
		const menuWidth = 156
		anchorSize := group.Size()
		menu := ui.Column().Role(ui.RoleMenu).Label(moreLabel).
			Style(s.Position(s.Absolute), s.Top(37), s.Right(func() float32 {
				_ = width.Get()
				_ = anchorSize.Get()
				bounds := group.Bounds()
				return min(0, bounds.X+bounds.W-menuWidth)
			}), s.Width(menuWidth), s.Padding(4), s.Radius(8), s.Background(s.Palette.Background),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, .18)})).
			Hidden(func() bool { return !shown.Get() })
		menu.OnHover(func(in bool) { overMenu = in; update() })
		itemInk := s.Palette.Text
		if danger {
			itemInk = s.Palette.Danger
		}
		var item ui.Element
		menu.Children(func() {
			item = ui.ButtonBase().Role(ui.RoleMenuItem).Label(itemLabel).Disabled(secondary == nil).
				Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 8), s.Gap(7), s.Align(s.Center),
					s.Justify(s.Start), s.Radius(4), s.TextColor(itemInk),
					s.Hover(s.Background(itemInk.Alpha(.08))), s.Focused(s.Background(itemInk.Alpha(.10))))
			item.Children(func() {
				ui.Icon(itemIcon).Style(s.Width(15), s.Height(15)).AccessHidden(true)
				ui.Text(itemLabel).Style(s.FontSize(12), s.SingleLine(true))
			})
			item.OnClick(func() {
				closeMenu()
				more.Focus()
				if secondary != nil {
					secondary()
				}
			})
		})
		openMenu := func() {
			if secondary != nil {
				dismissed = false
				shown.Set(true)
				c.Post(func() {
					if shown.Peek() {
						item.Focus()
					}
				})
			}
		}
		more.OnClick(openMenu)
		more.OnFocus(func(in bool) {
			if in {
				update()
			}
		})
		main.OnFocus(func(in bool) {
			if in {
				update()
			}
		})
		group.OnKey(func(k ui.KeyEvent) bool {
			switch k.Key {
			case ui.KeyEscape:
				if shown.Peek() {
					closeMenu()
					more.Focus()
					return true
				}
			case ui.KeyDown:
				if secondary != nil {
					openMenu()
					return true
				}
			}
			return false
		})
	})
}

func libraryControl(label string, icon *ui.SVG, selected, primary, disabled bool) ui.Element {
	button := ui.ButtonBase().Label(label).Tooltip(label).Checked(selected).Style(s.Width(32), s.Height(32),
		s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(4)).Disabled(disabled)
	ink := s.Palette.Text
	switch {
	case primary:
		button.Style(s.Background(s.Palette.Accent))
		ink = s.Palette.AccentText
	case selected:
		button.Style(s.Background(s.Palette.Accent.Alpha(.18)))
		ink = s.Palette.Accent
	default:
		button.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
	}
	if disabled {
		ink = s.Palette.TextMuted
	}
	button.Children(func() { ui.Icon(icon).Style(s.Width(20), s.Height(20), s.TextColor(ink)) })
	return button
}

type libraryOption struct{ value, label string }

func libraryOptions(anchor ui.Element, open *bool, current *string, options []libraryOption, refresh func()) {
	shown, choice := ui.NewSignal(*open), ui.NewSignal(*current)
	anchor.Checked(shown).
		OnClick(func() { shown.Set(!shown.Peek()) })
	ui.Watch(shown.Get, func(value, _ bool) { *open = value })
	ui.Popover(anchor, shown, func(panel ui.Element) {
		panel.Style(s.MinWidth(176), s.Gap(2)).Children(func() {
			for _, option := range options {
				row := ui.RadioBase(choice, option.value).Label(option.label).
					Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(4), s.Checked(s.Background(s.Palette.Accent.Alpha(.18))))
				row.Children(func() { ui.Text(option.label) })
				row.OnChange(func() {
					*current = choice.Peek()
					shown.Set(false)
					refresh()
				})
			}
		})
	})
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
func libraryBulkMenuItem(action libraryBulkOption) ui.Element {
	row := ui.ButtonBase().Label(action.label).Style(s.Width(s.Fill), s.Height(28), s.Padding(0, 8), s.Radius(4), s.Align(s.Center), s.Justify(s.Start), s.Gap(6))
	ink := s.Palette.TextMuted
	if action.value == models.BulkActionEnable {
		ink = s.Palette.Accent
	}
	row.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
	row.Children(func() {
		ui.Icon(action.icon).Style(s.Width(15), s.Height(15), s.TextColor(ink)).AccessHidden(true)
		ui.Text(action.label).Style(s.FontSize(12))
	})
	return row
}
