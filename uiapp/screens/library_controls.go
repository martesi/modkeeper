package screens

import (
	"time"

	s "github.com/egoist/mygo/style"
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

// The Stitch button timing applies to color only; reduced motion keeps instant state feedback.
var libraryNeutralActionMotion = ui.Transition{
	Colors:    true,
	Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut},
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
			s.When(func() bool { return !c.Preferences().ReduceMotion }, ui.Animate(&libraryNeutralActionMotion)),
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

func libraryAddActions(pickArchive, pickFolder func()) {
	if pickFolder == nil {
		libraryHeaderAction(locales.LibraryActionsAddMod(), libraryAddIcon, true, pickArchive == nil).OnClick(pickArchive)
		return
	}
	c := ui.Current()
	shown := ui.NewSignal(false)
	var cancel func()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	group := ui.Row().Style(s.NoShrink(true), s.ZIndex(2))
	group.Children(func() {
		add := libraryHeaderAction(locales.LibraryActionsAddMod(), libraryAddIcon, true, pickArchive == nil).OnClick(pickArchive)
		const menuWidth = 148
		anchorSize := add.Size()
		windowSize := c.Size()
		right := func() float32 {
			_ = anchorSize.Get()
			_ = windowSize.Get()
			anchor := add.Bounds()
			return min(0, anchor.X+anchor.W-menuWidth)
		}
		menu := ui.Column().Style(s.Position(s.Absolute), s.Right(right), s.Top(32), s.Width(menuWidth),
			s.Padding(4), s.Radius(6), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).
			Hidden(func() bool { return !shown.Get() })
		var overGroup, overMenu bool
		update := func() {
			if cancel != nil {
				cancel()
				cancel = nil
			}
			if overGroup || overMenu || group.FocusWithin() {
				shown.Set(true)
				return
			}
			// The pointer can leave the Add button before reaching a wider menu.
			cancel = c.After(150*time.Millisecond, func() {
				if !overGroup && !overMenu && !group.FocusWithin() {
					shown.Set(false)
				}
			})
		}
		group.OnHover(func(in bool) { overGroup = in; update() }).OnFocusLeave(update)
		add.OnFocus(func(bool) { update() })
		menu.OnHover(func(in bool) { overMenu = in; update() })
		menu.Children(func() {
			label := locales.LibraryActionsAddFolder()
			folder := ui.ButtonBase().Label(label).Style(s.Width(s.Fill), s.Height(28), s.Padding(0, 8),
				s.Align(s.Center), s.Justify(s.Start), s.Gap(6), s.Radius(4), s.Hover(s.Background(s.Palette.SurfaceHover))).
				OnClick(pickFolder)
			folder.Children(func() {
				ui.Icon(libraryFolderIcon).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
				ui.Text(label).Style(s.FontSize(12))
			})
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

func libraryOptions(label string, icon *ui.SVG, open *bool, current *string, options []libraryOption, refresh func()) ui.Element {
	shown, choice := ui.NewSignal(*open), ui.NewSignal(*current)
	anchor := libraryControl(label, icon, false, false, false).Checked(shown).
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
