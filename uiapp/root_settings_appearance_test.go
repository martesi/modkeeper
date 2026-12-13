//go:build !js

package uiapp_test

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestRootAppearancePreviewsAndSavesLatestWithoutWorkspaceCapture(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	store := uiapp.NewDesktopBackend(fixture.App, bus)
	gated := &appearanceSaveGate{
		Backend: store, began: make(chan config.AppearancePatch, 1), release: make(chan error, 1),
	}
	t.Cleanup(func() { close(gated.release) })
	completed := make(chan error, 1)
	var got uiapp.Theme
	uiapp.RegisterRootScreens(func(b uiapp.Backend, _ *uiapp.EventBus, _ func()) uiapp.RootScreens {
		settings, err := screens.NewSettings(b)
		if err != nil {
			return uiapp.RootScreens{Library: func(_ uiapp.Theme) { ui.Text(err.Error()) }}
		}
		settings.SetAsyncCompletionHookForTesting(func(err error) { completed <- err })
		return uiapp.RootScreens{
			Library: func(_ uiapp.Theme) { ui.Text("Library") },
			Settings: func(theme uiapp.Theme) {
				got = theme
				settings.ViewWithTheme(theme)
			},
			SetSettingsChanged: func(changed func(config.AppSettings)) { settings.OnSettingsChanged = changed },
		}
	})
	tester := ui.NewTester(uiapp.NewRootViewWithSystemPreference(gated, bus, false), 1200, 800)
	waitForRoot(t, tester)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	click("Settings")
	revision := fixture.App.Library.Workspace().WorkspaceRevision
	click("Dark")
	if got != uiapp.Dark() {
		t.Fatalf("before persistence, got theme %+v; want dark", got)
	}
	awaitAppearance(t, gated.began)
	gated.release <- errors.New("fixture write failed")
	if err := awaitAppearance(t, completed); err == nil {
		t.Fatal("blocked write did not fail")
	}
	tester.Frame()
	if got != uiapp.Light() || !tester.HasText("Could not save settings: fixture write failed") {
		t.Fatalf("failed save did not restore light with an error: %+v, %q", got, tester.Texts())
	}

	click("Dark")
	awaitAppearance(t, gated.began)
	click("Light")
	swatch := uiapp.MKAccentPalettes()[0]
	want := uiapp.MKLight().WithAccent(swatch.Name)
	click(swatch.Name)
	if got != want {
		t.Fatalf("before persistence, got theme %+v; want light with %s accent", got, swatch.Name)
	}
	gated.release <- nil
	save := awaitAppearance(t, gated.began)
	if save.Theme != config.ThemeLight || save.AccentColor == config.DefaultSettings().AccentColor {
		t.Fatalf("latest request omitted a pending change: %+v", save)
	}
	tester.Frame()
	if got != want {
		t.Fatalf("completion of older request replaced newer preview: %+v", got)
	}
	gated.release <- nil
	if err := awaitAppearance(t, completed); err != nil {
		t.Fatal(err)
	}
	reopened := backend.NewAppAt(fixture.ConfigPath)
	persisted, err := reopened.GetSettings()
	if err != nil || persisted.Theme != save.Theme || persisted.AccentColor != save.AccentColor {
		t.Fatalf("reopened settings = %+v, %v; want appearance %+v", persisted, err, save)
	}
	if after := fixture.App.Library.Workspace().WorkspaceRevision; after != revision+1 {
		t.Fatalf("appearance save captured workspace: revision went from %d to %d", revision, after)
	}
}

type appearanceSaveGate struct {
	uiapp.Backend
	began   chan config.AppearancePatch
	release chan error
}

func (b *appearanceSaveGate) SaveAppearance(patch config.AppearancePatch) (config.AppSettings, error) {
	b.began <- patch
	if err, open := <-b.release; err != nil || !open {
		if !open {
			err = errors.New("fixture stopped")
		}
		return config.AppSettings{}, err
	}
	return b.Backend.SaveAppearance(patch)
}

func awaitAppearance[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case result := <-ch:
		return result
	case <-time.After(2 * time.Second):
		t.Fatal("appearance request did not reach the expected step")
		var zero T
		return zero
	}
}

func TestWindowBackdropSettings(t *testing.T) {
	f := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	gated := &appearanceSaveGate{Backend: uiapp.NewDesktopBackend(f.App, bus), began: make(chan config.AppearancePatch, 1), release: make(chan error, 1)}
	defer close(gated.release)
	completed := make(chan error, 1)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, _ *uiapp.EventBus, _ func()) uiapp.RootScreens {
		settings, err := screens.NewSettings(b)
		if err != nil {
			return uiapp.RootScreens{Library: func(_ uiapp.Theme) { ui.Text(err.Error()) }}
		}
		// A synthetic capable window: the actual composition probe is covered
		// separately, and web/non-Windows entry points never opt in.
		settings.WindowEffects = true
		settings.SetAsyncCompletionHookForTesting(func(err error) { completed <- err })
		return uiapp.RootScreens{
			Library:            func(_ uiapp.Theme) { ui.Text("Library") },
			Settings:           settings.ViewWithTheme,
			SetSettingsChanged: func(changed func(config.AppSettings)) { settings.OnSettingsChanged = changed },
		}
	})
	tt := ui.NewTester(uiapp.NewRootView(gated, bus), 1200, 800)
	waitForRoot(t, tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	selected := func(label string) {
		t.Helper()
		tt.Frame()
		node, ok := tt.AccessByRole(ui.RoleRadio, label)
		if !ok || node.Offscreen || !node.Checked {
			t.Fatalf("expected %q selected, found %+v", label, node)
		}
	}
	click("Settings")
	selected("Off")
	for _, width := range []float32{320, 440} {
		tt.Resize(width, 800)
		panel, ok := tt.Find("Settings panel")
		if !ok {
			t.Fatal("missing Settings panel")
		}
		for _, label := range []string{"Off", "Mica", "Mica Alt", "Acrylic"} {
			node, ok := tt.AccessByRole(ui.RoleRadio, label)
			if !ok || node.Offscreen || node.Bounds.X < panel.X || node.Bounds.X+node.Bounds.W > panel.X+panel.W {
				t.Fatalf("narrow %s %+v outside %+v", label, node, panel)
			}
		}
	}
	revision := f.App.Library.Workspace().WorkspaceRevision
	click("Mica")
	if p := awaitAppearance(t, gated.began); p.WindowBackdrop != config.BackdropMica {
		t.Fatalf("first request=%+v", p)
	}
	click("Acrylic")
	click("Off")
	click("Mica Alt")
	click("Dark")
	click("Pink")
	selected("Mica Alt")
	gated.release <- nil
	last := awaitAppearance(t, gated.began)
	if last.WindowBackdrop != config.BackdropMicaAlt || last.Theme != config.ThemeDark || last.AccentColor == "" {
		t.Fatalf("wrong latest appearance: %+v", last)
	}
	selected("Mica Alt")
	gated.release <- nil
	if err := awaitAppearance(t, completed); err != nil {
		t.Fatal(err)
	}
	selected("Mica Alt")
	verify := func(mode config.WindowBackdrop) {
		t.Helper()
		want := config.DefaultSettings()
		last.Apply(&want)
		want.WindowBackdrop = mode
		saved, err := backend.NewAppAt(f.ConfigPath).GetSettings()
		if err != nil || saved != want || bus.SessionState().Workspace().Settings != want {
			t.Fatalf("disk=%+v (%v) session=%+v want=%+v", saved, err, bus.SessionState().Workspace().Settings, want)
		}
	}
	verify(config.BackdropMicaAlt)
	tt.SetPreferences(ui.Preferences{ReduceTransparency: true})
	if tt.HasText("Mica") || !tt.HasText("Accent Color") {
		t.Fatalf("unexpected reduced transparency controls: %v", tt.Texts())
	}
	tt.SetPreferences(ui.Preferences{})
	selected("Mica Alt")
	click("Off")
	awaitAppearance(t, gated.began)
	gated.release <- errors.New("write denied")
	if err := awaitAppearance(t, completed); err == nil {
		t.Fatal("missing save error")
	}
	selected("Mica Alt")
	verify(config.BackdropMicaAlt)
	click("Off")
	awaitAppearance(t, gated.began)
	gated.release <- nil
	if err := awaitAppearance(t, completed); err != nil {
		t.Fatal(err)
	}
	selected("Off")
	verify(config.BackdropOff)
	if after := f.App.Library.Workspace().WorkspaceRevision; after != revision+1 {
		t.Fatalf("window effects captured unrelated workspace: %d -> %d", revision, after)
	}
}
