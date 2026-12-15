package screens

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

// Keep reading and release scroll positions independent. Opening the sheet
// is navigation only; the install handlers belong to individual releases.
func renderVersionChooser(s *RegistryState, workspace *models.LibraryWorkspace, scrim ui.Element, pad func() float32) {
	open := s.scroll.sheet
	versions := s.Versions.Versions
	spt := activeSPTVersion(workspace)
	known, matched := 0, 0
	for _, v := range versions {
		if compatible, ok := logic.MatchForgeVersionConstraint(stringValue(v.SPTVersionConstraint), spt); ok {
			known++
			if compatible {
				matched++
			}
		}
	}
	var choose, closeSheet ui.Element
	surface := registryThemeSnapshot().Resolve(style.Palette.Surface)
	surface.A = 255
	ui.Row().Style(style.Height(57), style.Width(style.Fill), style.NoShrink(true), style.Align(style.Center), style.PaddingX(pad), style.PaddingY(0), style.Gap(8), style.Background(surface), style.BorderWidth(1, 0, 0, 0), style.BorderColor(style.Palette.Border)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(locales.RegistryDetailAvailableReleases(len(versions))).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"))
			if known > 0 {
				ui.Text(locales.RegistryDetailCompatibleReleases(matched, spt)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…"))
			}
		})
		choose = ui.PrimaryButton("").Label(locales.RegistryDetailChooseVersion()).Expanded(open).Style(style.Height(32), style.NoShrink(true), style.Padding(4, 14), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(locales.RegistryDetailChooseVersion()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.AccentText))
			ui.DynamicOn(open.Get, func(up bool) {
				icon := icons.MaterialExpandLess
				if up {
					icon = icons.MaterialExpandMore
				}
				ui.Icon(icon).Style(style.Width(16), style.Height(16), style.TextColor(style.Palette.AccentText)).AccessHidden(true)
			})
		}).OnClick(func() { open.Set(!open.Peek()) })
	})
	// Keep the filter pinned even when it hides most releases.
	size := style.Height(style.Percent(68))
	if len(versions) == 1 {
		size = style.MaxHeight(style.Percent(68))
	}
	ui.Column().Hidden(func() bool { return !open.Get() }).Style(style.Position(style.Absolute), style.Bottom(57), style.Left(0), style.Right(0), size, style.Background(surface), style.BorderWidth(1, 0, 0, 0), style.BorderColor(style.Palette.Border)).OnPointer(func(ui.PointerEvent) {}).Children(func() {
		renderReleases(s, workspace, scrim, pad, &closeSheet, open)
	})
	// Card Install opens directly on release choices. Do not refocus
	// after workspace refresh, Match, or an install warning.
	if s.scroll.focusSheet {
		closeSheet.AutoFocus(ui.FocusOptions{PreventScroll: true})
		s.scroll.focusSheet = false
	}
	// A workspace refresh remounts the body. Ignore the initial watch call
	// so a refreshed sheet cannot steal focus from Install or the switch.
	was := open.Peek()
	ui.Watch(open.Get, func(shown, _ bool) {
		if shown == was {
			return
		}
		was = shown
		if shown {
			closeSheet.Focus(ui.FocusOptions{PreventScroll: true})
		} else {
			choose.Focus(ui.FocusOptions{PreventScroll: true})
		}
	})
}
