//go:build !js

package uiapp_test

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type switchSaveGate struct {
	uiapp.Backend
	began   chan config.AppSettings
	release chan error
}

func (b *switchSaveGate) SaveSettings(settings config.AppSettings) (config.AppSettings, error) {
	b.began <- settings
	err, ok := <-b.release
	if !ok {
		return config.AppSettings{}, errors.New("fixture stopped")
	}
	if err != nil {
		return config.AppSettings{}, err
	}
	return b.Backend.SaveSettings(settings)
}

func TestRootWarningSwitchKeepsLastClickDuringSave(t *testing.T) {
	testRootSwitchDuringSave(t, locales.SettingsRegistryWarnIncompatibleLabel(), func(s *config.AppSettings) *bool { return &s.WarnIncompatibleForgeInstall })
}

func TestRootInstallSwitchKeepsLastClickDuringSave(t *testing.T) {
	testRootSwitchDuringSave(t, locales.SettingsInstallEnableLabel(), func(s *config.AppSettings) *bool { return &s.EnableModsOnInstall })
}

func testRootSwitchDuringSave(t *testing.T, label string, field func(*config.AppSettings) *bool) {
	install := label == locales.SettingsInstallEnableLabel()
	for _, tc := range []struct {
		name    string
		initial bool
	}{{"off-to-on", false}, {"on-to-off", true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := testkit.NewFixture(t)
			initial, err := f.App.GetSettings()
			if err != nil {
				t.Fatal(err)
			}
			*field(&initial) = tc.initial
			if _, err := f.App.SaveSettings(initial); err != nil {
				t.Fatal(err)
			}
			bus := uiapp.NewEventBus()
			gated := &switchSaveGate{Backend: uiapp.NewDesktopBackend(f.App, bus), began: make(chan config.AppSettings, 6), release: make(chan error, 1)}
			defer close(gated.release)
			done := make(chan error, 6)
			uiapp.RegisterRootScreens(func(b uiapp.Backend, _ *uiapp.EventBus, _ func()) uiapp.RootScreens {
				settings, err := screens.NewSettings(b)
				if err != nil {
					return uiapp.RootScreens{Library: func(_ uiapp.Theme) { ui.Text(err.Error()) }}
				}
				settings.SetAsyncCompletionHookForTesting(func(err error) { done <- err })
				return uiapp.RootScreens{
					Library:            func(_ uiapp.Theme) { ui.Text("Library") },
					Settings:           settings.ViewWithTheme,
					SetSettingsChanged: func(changed func(config.AppSettings)) { settings.OnSettingsChanged = changed },
				}
			})
			tester := ui.NewTester(uiapp.NewRootView(gated, bus), 1200, 800)
			waitForRoot(t, tester)
			if err := tester.Click("Settings"); err != nil {
				t.Fatal(err)
			}
			check := func(want bool) ui.AccessInfo {
				t.Helper()
				tester.Frame()
				node, ok := tester.AccessByRole(ui.RoleSwitch, label)
				if !ok || node.Offscreen || node.Checked != want {
					t.Fatalf("%s: want visible checked=%t, got %+v", label, want, node)
				}
				return node
			}
			click := func(want bool) {
				t.Helper()
				node := check(!want)
				if install && tc.initial {
					if !node.Focused {
						focusRootControl(t, tester, label)
					}
					tester.Key(0, ui.KeySpace)
				} else {
					tester.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
				}
				check(want)
			}
			pending := func(want bool) {
				t.Helper()
				if got := awaitAppearance(t, gated.began); *field(&got) != want {
					t.Fatalf("pending write = %v, want %v", *field(&got), want)
				}
			}
			if install {
				stop := bus.Observe(func(e uiapp.Event) {
					testkit.RecordBusEvent(f.Events, e.Kind, e.Sequence, e.Data, func(err error) { t.Error(err) })
				})
				defer stop()
			}
			want := !tc.initial
			click(want)
			pending(want)
			if bus.SessionState().Workspace().Settings != initial {
				t.Fatal("uncommitted switch reached the session")
			}
			if install {
				checkNewModEnabled(t, f, "during-save", tc.initial)
			}
			click(tc.initial)
			gated.release <- nil
			pending(tc.initial)
			check(tc.initial) // The first write just committed the opposite value.
			click(want)
			click(tc.initial)
			click(want)
			gated.release <- nil
			pending(want)
			check(want) // No input since click five; the older Off/On must not flash.
			focusRootControl(t, tester, label)
			before := check(want)
			if !before.Focused {
				t.Fatal("fixture did not focus switch before save")
			}
			gated.release <- nil
			if err := awaitAppearance(t, done); err != nil {
				t.Fatal(err)
			}
			if got := check(want); !got.Focused {
				t.Fatalf("switch remounted or lost focus on save: before %+v after %+v", before, got)
			}
			expected := initial
			*field(&expected) = want
			verify := func() {
				t.Helper()
				settings, err := backend.NewAppAt(f.ConfigPath).GetSettings()
				if err != nil || settings != expected || bus.SessionState().Workspace().Settings != expected {
					t.Fatalf("want %+v, disk=%+v (%v) session=%+v", expected, settings, err, bus.SessionState().Workspace().Settings)
				}
			}
			verify()
			if install {
				checkNewModEnabled(t, f, "after-save", want)
			}
			click(tc.initial)
			pending(tc.initial)
			// Exercise both the untouched page and a new mount while saving.
			if tc.initial {
				for _, page := range []string{"Library", "Settings"} {
					if err := tester.Click(page); err != nil {
						t.Fatal(err)
					}
				}
				check(tc.initial)
			}
			verify()
			failure := errors.New("fixture write failed")
			gated.release <- failure
			if err := awaitAppearance(t, done); !errors.Is(err, failure) {
				t.Fatalf("save failure: %v", err)
			}
			check(want)
			if !tester.HasText(locales.SettingsErrorSave(failure.Error())) {
				t.Fatalf("missing save error: %q", tester.Texts())
			}
			verify()
		})
	}
}

// A switch preview must never be the policy consulted during a real install.
func checkNewModEnabled(t *testing.T, f *testkit.Fixture, name string, enabled bool) {
	t.Helper()
	f.InstallArchives(f.WriteArchive(name, "payload.txt"))
	w := f.Workspace()
	for _, m := range w.ModsByLibraryID[*w.ActiveLibraryID] {
		if m.Name == name {
			if m.IsEnabled != enabled {
				t.Fatalf("%s: enabled=%v, want %v", name, m.IsEnabled, enabled)
			}
			return
		}
	}
	t.Fatalf("missing installed fixture %q", name)
}
