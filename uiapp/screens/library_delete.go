package screens

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
)

// Own the request on this mount. A workspace change discards the pending
// operation instead of silently retargeting it to a changed selection.
func libraryDeleteDialog(theme uiapp.Theme, mods []models.ModSummary, remove func([]string)) func(ui.Element, []string) {
	var targets []models.ModSummary
	open := ui.NewSignal(false)
	cancel := func() { open.Set(false) }
	ui.Dialog(open, func(panel ui.Element) {
		title, action := locales.LibraryRemoveQuestion(len(targets)), locales.LibraryRemoveCount(len(targets))
		if len(targets) == 1 {
			title, action = locales.LibraryCardDeleteQuestion(targets[0].Name), locales.LibraryBulkConfirmDelete()
		}
		panel.Label(title).Style(s.Width(440), s.MaxWidth(s.Percent(94)), s.Padding(18), s.Gap(14))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Icon(icons.MaterialDelete).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.Danger))
			ui.Text(title).Style(s.Grow(1), s.MinWidth(0), s.FontSize(15), s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"))
			ui.Button("×").Label(locales.CommonActionClose()).OnClick(cancel)
		})
		ui.Text(locales.LibraryRemoveScope()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(s.Fill))
		ui.ScrollView().Style(s.Background(s.RGBA(128, 128, 128, 0.07)), s.Radius(6), s.Width(s.Fill), s.Height(min(float32(160), float32(52*len(targets))))).Children(func() {
			for _, m := range targets {
				ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Text(m.Name).Style(s.FontWeight(600), s.FontSize(12), s.SingleLine(true), s.Ellipsis("…")).Tooltip(m.Name)
						if m.InstalledPath != nil {
							ui.Text("mods/"+m.ID).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).Tooltip(*m.InstalledPath)
						}
					})
					if m.Version != nil {
						ui.Text(*m.Version).Style(s.FontSize(11), s.MaxWidth(92), s.SingleLine(true), s.Ellipsis("…")).Tooltip(*m.Version)
					}
				})
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			ui.Button(locales.LibraryBulkCancelDelete()).AutoFocus().OnClick(cancel)
			ui.PrimaryButton(action).Style(uiapp.MKDangerButtonStyle(theme)).OnClick(func() {
				if !open.Peek() {
					return
				}
				ids := make([]string, 0, len(targets))
				for _, mod := range targets {
					ids = append(ids, mod.ID)
				}
				cancel()
				remove(ids)
			})
		})
	})
	return func(trigger ui.Element, ids []string) {
		requested := make(map[string]bool, len(ids))
		for _, id := range ids {
			requested[id] = true
		}
		targets = nil
		for _, m := range mods {
			if requested[m.ID] {
				targets = append(targets, m)
			}
		}
		if len(targets) == 0 || len(targets) != len(ids) {
			return
		}
		trigger.Focus(ui.FocusOptions{PreventScroll: true})
		open.Set(true)
	}
}
