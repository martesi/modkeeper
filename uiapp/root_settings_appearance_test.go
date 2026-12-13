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

	// In a short window, scrolling is required to reach the accent controls.
	tester.Resize(530, 410)
	name := uiapp.MKAccentPalettes()[1].Name
	scroll, ok := tester.AccessByRole(ui.RoleScroll, "Settings scroll")
	if !ok || scroll.Bounds.H == 0 {
		t.Fatal("Settings scroller is missing")
	}
	tester.Scroll(ui.Point{X: scroll.Bounds.X + 30, Y: scroll.Bounds.Y + 50}, 0, 120)
	tester.Frame()
	before, ok := tester.AccessNamed(name)
	if !ok || before.Bounds.H < 20 {
		t.Fatalf("could not scroll to %s accent: %+v", name, before)
	}
	assertAccentPosition := func(phase string) {
		t.Helper()
		node, ok := tester.AccessNamed(name)
		if !ok || node.Bounds != before.Bounds || !node.Focused {
			t.Fatalf("%s: accent moved or lost focus: before=%+v after=%+v", phase, before.Bounds, node)
		}
	}
	for _, result := range []error{errors.New("fixture write failed"), nil} {
		click(name)
		awaitAppearance(t, gated.began)
		assertAccentPosition("before saving")
		gated.release <- result
		if got := awaitAppearance(t, completed); !errors.Is(got, result) {
			t.Fatalf("appearance save error = %v, want %v", got, result)
		}
		tester.Frame()
		assertAccentPosition("after saving")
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
