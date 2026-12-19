package screens

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/internal/licenses"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

const settingsRepository = "https://github.com/martesi/modkeeper"

var settingsExternalLinkIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 2.5h4.5V7M13.5 2.5 7 9m6-1v4.5a1 1 0 0 1-1 1H3.5a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1H8"/></svg>`))

func settingsHeader(theme uiapp.Theme, section *ui.Signal[int], onChange func()) {
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(10), s.Align(s.Baseline), s.MinWidth(0)).Children(func() {
			ui.Text(locales.SettingsHeaderTitle()).Style(s.FontSize(theme.FontHeading), s.LineHeight(28/theme.FontHeading), s.FontWeight(600), s.TextColor(asColor(theme.Foreground)))
			ui.Text(func() string {
				if section.Get() == 1 {
					return locales.SettingsAboutSubtitle()
				}
				return locales.SettingsHeaderSubtitle()
			}).Style(s.FontSize(theme.FontSmall), s.TextColor(asColor(theme.MutedForeground)))
		})

		tabs := ui.TabsBase(section)
		tabs.List.Label(locales.SettingsSections()).OnChange(onChange).
			Style(s.Padding(2), s.Gap(2), s.NoShrink(true), s.Radius(6), s.Background(s.Palette.Surface),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border)).
			Children(func() {
				for _, label := range []string{locales.SettingsGeneral(), locales.SettingsAbout()} {
					tabs.Tab().Label(label).Style(s.Height(28), s.Padding(0, 12), s.Radius(4), s.TextColor(s.Palette.TextMuted),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Checked(s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.TextColor(s.Palette.Text)),
						s.Focused(s.BorderWidth(1), s.BorderColor(s.Palette.Accent))).
						Children(func() { ui.Text(label).Style(s.FontSize(12), s.FontWeight(600)) })
				}
			})
	})
}

func renderSettingsAbout(theme uiapp.Theme) {
	c := ui.Current()
	card := func() ui.Element {
		return ui.Column().Style(s.Width(s.Fill), s.Radius(theme.Radius), s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	}
	row := func(label string, value func()) {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Justify(s.SpaceBetween), s.GapX(16), s.GapY(6), s.Padding(12, 16)).
			Children(func() {
				ui.Text(label).Style(s.FontSize(theme.FontBody), s.FontWeight(600))
				value()
			})
	}
	open := ui.NewSignal(false)
	ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
		card().Label(locales.SettingsAboutPanel()).Children(func() {
			row(locales.SettingsAboutVersion(), func() {
				ui.Text(uiapp.BuildVersion).Selectable().Style(s.Font("monospace"), s.FontSize(12))
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
			row(locales.SettingsAboutRepository(), func() {
				const label = "martesi/modkeeper"
				link := ui.ButtonBase().Role(ui.RoleLink).Label(label).Value(settingsRepository).
					Style(s.Gap(5), s.Align(s.Center), s.Radius(4), s.Padding(2, 4), s.TextColor(s.Palette.Accent),
						s.Hover(s.Underline(true)), s.Focused(s.BorderWidth(1), s.BorderColor(s.Palette.Accent))).
					OnClick(func() { c.OpenURL(settingsRepository) })
				link.Children(func() {
					ui.Text(label).Style(s.Font("monospace"), s.FontSize(12))
					ui.Icon(settingsExternalLinkIcon).Style(s.Width(13), s.Height(13), s.NoShrink(true))
				})
			})
		})
		card().Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Justify(s.SpaceBetween), s.GapX(16), s.GapY(8), s.Padding(12, 16)).
				Children(func() {
					ui.Column().Style(s.Gap(2), s.MinWidth(0)).Children(func() {
						ui.Text(locales.SettingsAboutLicenseTitle()).Style(s.FontSize(theme.FontBody), s.FontWeight(600))
						ui.Text(locales.SettingsAboutLicenseDescription()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
					trigger := ui.Button(locales.SettingsAboutLicenseView()).Style(s.Height(28), s.NoShrink(true))
					trigger.OnClick(func() {
						trigger.Focus(ui.FocusOptions{PreventScroll: true})
						open.Set(true)
					})
				})
		})
	})
	settingsLicenseDialog(open, licenses.ThirdParty)
}

func settingsLicenseDialog(open *ui.Signal[bool], list func() []licenses.Notice) {
	size := ui.Current().Size()
	closeDialog := func() { open.Set(false) }
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		notices := list()
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, .25)))
		panel.Label(locales.SettingsAboutLicenseTitle()).Style(
			s.Width(func() float32 { return min(576, max(0, size.Get().Width-32)) }),
			s.Radius(12), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, .12)})).
			Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Justify(s.SpaceBetween),
					s.Padding(12, 20), s.Background(s.Palette.Text.Alpha(.015)), s.BorderWidth(0, 0, 1, 0),
					s.BorderColor(s.Palette.Border)).Children(func() {
					ui.Text(locales.SettingsAboutLicenseTitle()).Style(s.FontSize(14), s.FontWeight(600))
					uiapp.MKLibraryModalClose(locales.SettingsAboutLicenseClose(), false).
						Style(s.Position(s.Relative), s.Top(0), s.Right(0), s.Width(28), s.Height(28)).
						OnClick(closeDialog)
				})
				if len(notices) == 0 {
					ui.Text(locales.SettingsAboutLicenseEmpty()).Style(s.Padding(20), s.TextColor(s.Palette.TextMuted))
				} else {
					renderLicenseNotices(notices)
				}
				closeButton := libraryModalFooter().Style(s.Justify(s.End))
				closeButton.Children(func() {
					close := ui.Button(locales.CommonActionClose()).Style(s.Height(32), s.Padding(0, 16)).OnClick(closeDialog)
					if len(notices) == 0 {
						close.AutoFocus()
					}
				})
			})
	})
}

func renderLicenseNotices(notices []licenses.Notice) {
	size := ui.Current().Size()
	initial := slices.IndexFunc(notices, func(notice licenses.Notice) bool { return notice.Name == "MyGo" })
	picked := ui.NewSignal(max(0, initial))
	scroll := ui.NewScrollState()
	label := func() string { return notices[picked.Get()].Name }
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8), s.Padding(12, 20),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Text(locales.SettingsAboutLibrary()).Style(s.FontSize(12), s.FontWeight(600), s.NoShrink(true))
		picker := ui.SelectBase(picked)
		picker.Trigger.Label(locales.SettingsAboutLibrary()).Value(label).AutoFocus().
			Style(s.Width(320), s.MinWidth(0), s.Height(32), s.Padding(0, 10), s.Gap(8), s.Radius(6),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface),
				s.Align(s.Center), s.Justify(s.SpaceBetween), s.Focused(s.BorderColor(s.Palette.Accent))).
			OnChange(func() { scroll.ScrollTo(0, 0) }).
			Children(func() {
				ui.Text(label).Style(s.FontSize(12), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0)).TooltipTruncated()
				ui.Icon(selectChevronIcon).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
			})
		picker.Popup(func(panel ui.Element) {
			panel.Style(s.Padding(4), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface))
			ui.ScrollView().Style(s.MaxHeight(220)).Children(func() {
				for i, notice := range notices {
					picker.Item(i).Label(notice.Name).Style(s.Padding(6, 10), s.Radius(4),
						s.Focused(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))).
						Children(func() { ui.Text(notice.Name).Style(s.FontSize(12)) })
				}
			})
		})
	})
	ui.ScrollView().TrackScroll(scroll).Label(locales.SettingsAboutLicenseTitle()).
		Style(s.Width(s.Fill), s.Height(func() float32 { return min(380, max(72, size.Get().Height-196)) })).
		Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(func() {
				ui.Text(func() string { return notices[picked.Get()].Text }).Selectable().Style(
					s.Width(s.Fill), s.MinWidth(0), s.Padding(16), s.Font("monospace"), s.FontSize(12), s.LineHeight(1.6),
					s.Background(s.Palette.Text.Alpha(.02)), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
			})
		})
}
