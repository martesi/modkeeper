//go:build !js

package uiapp

import (
	"testing"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
)

func TestWindowBackdropComposition(t *testing.T) {
	for _, theme := range []Theme{MKLight(), MKDark()} {
		model := rootModel{revision: ui.NewSignal(uint64(0))}
		mounted := ui.NewSignal(false)
		requested := mygo.VibrancyMica
		source := mygo.ThemeSystem
		var materialWrites, themeWrites int
		tt := ui.NewTester(func() {
			ui.Show(mounted.Get, func() {
				model.bindWindowBackdrop(ui.Current(), func(v mygo.Vibrancy) {
					materialWrites++
					requested = v
				}, func(s mygo.ThemeSource) {
					themeWrites++
					source = s
				})
				MKShellView(MKShellOptions{Theme: theme, showBackdrop: model.showBackdrop, ContentFullWidth: true, Content: func() {
					ui.Box().Style(s.Position(s.Absolute), s.Top(36), s.Left(36), s.Width(68), s.Height(68), s.Background(color(theme.SurfaceHover))).Label("Opaque foreground fixture")
				}})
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
			contentOK := (!visible && content == 255) || (visible && content > 0 && content < 255)
			if (title < 255) != visible || (rail < 255) != visible || !contentOK {
				t.Errorf("dark=%t, material=%q visible=%t: title/rail/content alpha=%d/%d/%d", theme.Dark, want, visible, title, rail, content)
			}
			panel, ok := tt.Find("Opaque foreground fixture")
			if !ok || panel.W != 68 || panel.H != 68 {
				t.Fatalf("missing foreground fixture: %+v", panel)
			}
			if got := pixels.RGBAAt(int(panel.X+panel.W/2), int(panel.Y+panel.H/2)).A; got != 255 {
				t.Errorf("foreground surface became translucent: alpha=%d", got)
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
		beforeMaterial, beforeTheme := materialWrites, themeWrites
		focused := tt.Image().RGBAAt(550, 300)
		for _, active := range []bool{false, true} {
			tt.SetWindowActive(active)
			check(mygo.VibrancyTabbed, true)
			if got := tt.Image().RGBAAt(550, 300); got != focused {
				t.Errorf("activation changed client paint: active=%t, got %v, want %v", active, got, focused)
			}
			if materialWrites != beforeMaterial || themeWrites != beforeTheme {
				t.Error("activation reapplied the requested material or theme")
			}
		}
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
		MKShellView(MKShellOptions{Theme: MKLight(), showBackdrop: model.showBackdrop})
	}, 450, 450)
	tt.Frame()
	if requested != mygo.VibrancyNone || model.showBackdrop != nil || model.windowEffects == nil || model.windowEffects() {
		t.Fatalf("material offered without a composition surface: %q", requested)
	}
	if a := tt.Image().RGBAAt(330, 300).A; a != 255 {
		t.Fatalf("unsupported composition lost solid client paint: alpha=%d", a)
	}
}
