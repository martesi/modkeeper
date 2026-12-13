//go:build !js

package uiapp

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
)

func TestWindowBackdropComposition(t *testing.T) {
	for _, theme := range []Theme{MKLight(), MKDark()} {
		model := rootModel{revision: ui.NewSignal(uint64(0))}
		mounted := ui.NewSignal(false)
		requested := mygo.VibrancyMica
		source := mygo.ThemeSystem
		tt := ui.NewTester(func() {
			ui.Show(mounted.Get, func() {
				model.bindWindowBackdrop(ui.Current(), func(v mygo.Vibrancy) { requested = v }, func(s mygo.ThemeSource) { source = s })
				MKShellView(MKShellOptions{Theme: theme, showBackdrop: model.showBackdrop})
			})
		}, 760, 540)
		tt.SetVibrancy(true)
		mounted.Set(true)
		tt.Frame()
		check := func(want mygo.Vibrancy, visible bool) {
			t.Helper()
			tt.Frame()
			if requested != want {
				t.Fatalf("requested %q, want %q", requested, want)
			}
			pixels := tt.Image()
			title, rail, content := pixels.RGBAAt(550, 20).A, pixels.RGBAAt(110, 300).A, pixels.RGBAAt(550, 300).A
			if (title < 255) != visible || (rail < 255) != visible || content != 255 {
				t.Fatalf("dark=%t, material=%q visible=%t: title/rail/content alpha=%d/%d/%d", theme.Dark, want, visible, title, rail, content)
			}
		}
		check(mygo.VibrancyNone, false)
		tt.SetVibrancy(false)
		model.settings.Theme = config.ThemeLight
		expected := mygo.ThemeLight
		if theme.Dark {
			model.settings.Theme = config.ThemeDark
			expected = mygo.ThemeDark
		}
		set := func(choice config.WindowBackdrop) {
			model.settings.WindowBackdrop = choice
			model.revision.Set(model.revision.Peek() + 1)
			tt.Frame()
		}
		set(config.BackdropMica)
		check(mygo.VibrancyMica, false)
		if source != expected {
			t.Fatalf("source=%q want %q", source, expected)
		}
		tt.SetVibrancy(true)
		check(mygo.VibrancyMica, true)
		set(config.BackdropMicaAlt)
		check(mygo.VibrancyTabbed, true)
		tt.SetWindowActive(false)
		check(mygo.VibrancyTabbed, false)
		tt.SetWindowActive(true)
		check(mygo.VibrancyTabbed, true)
		set(config.BackdropAcrylic)
		check(mygo.VibrancyAcrylic, true)
		tt.SetVibrancy(false)
		check(mygo.VibrancyAcrylic, false)
		tt.SetVibrancy(true)
		check(mygo.VibrancyAcrylic, true)
		for _, p := range []ui.Preferences{{ReduceTransparency: true}, {HighContrast: true}} {
			tt.SetPreferences(p)
			check(mygo.VibrancyNone, false)
			tt.SetPreferences(ui.Preferences{})
			check(mygo.VibrancyAcrylic, true)
		}
		set(config.BackdropOff)
		check(mygo.VibrancyNone, false)
		set("unknown")
		check(mygo.VibrancyNone, false)
	}
}

func TestWindowBackdropRejectedComposition(t *testing.T) {
	model := rootModel{revision: ui.NewSignal(uint64(0)), settings: config.AppSettings{WindowBackdrop: config.BackdropMica}}
	requested := mygo.VibrancyMica
	tt := ui.NewTester(func() {
		model.bindWindowBackdrop(ui.Current(), func(v mygo.Vibrancy) { requested = v }, func(s mygo.ThemeSource) { t.Fatalf("source=%q", s) })
	}, 450, 450)
	tt.Frame()
	if requested != mygo.VibrancyNone || model.showBackdrop != nil || model.windowEffects == nil || model.windowEffects() {
		t.Fatalf("material offered without a composition surface: %q", requested)
	}
}
