package screens

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/uiapp"
)

type settingsCompletionBackend struct {
	uiapp.Backend
	mu        sync.Mutex
	settings  config.AppSettings
	getErr    error
	saveErr   error
	effectErr error
}

func (b *settingsCompletionBackend) GetSettings() (config.AppSettings, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.settings, b.getErr
}

func (b *settingsCompletionBackend) SaveSettings(settings config.AppSettings) (config.AppSettings, error) {
	if b.saveErr != nil {
		return config.AppSettings{}, b.saveErr
	}
	b.mu.Lock()
	b.settings = settings
	b.mu.Unlock()
	return settings, nil
}

func (b *settingsCompletionBackend) ApplyWindowEffect(isDark *bool) error {
	return b.effectErr
}

func TestSettingsAsyncCompletionIncludesSaveAppearanceAndCallback(t *testing.T) {
	for _, test := range []struct {
		name           string
		saveErr        error
		effectErr      error
		wantCallback   bool
		wantErrorText  string
		wantCompletion error
	}{
		{name: "success", wantCallback: true},
		{
			name:           "save error",
			saveErr:        errors.New("settings write failed"),
			wantErrorText:  "Could not save settings: settings write failed",
			wantCompletion: errors.New("settings write failed"),
		},
		{
			name:           "appearance error",
			effectErr:      errors.New("appearance unavailable"),
			wantCallback:   true,
			wantErrorText:  "Settings saved, but applying appearance failed: appearance unavailable",
			wantCompletion: errors.New("appearance unavailable"),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := &settingsCompletionBackend{
				settings: config.DefaultSettings(), saveErr: test.saveErr, effectErr: test.effectErr,
			}
			screen, err := NewSettings(backend)
			if err != nil {
				t.Fatal(err)
			}
			var callbackCalled, invalidated atomic.Bool
			screen.OnSettingsChanged = func(config.AppSettings) { callbackCalled.Store(true) }
			completed := make(chan error, 1)
			screen.SetAsyncCompletionHookForTesting(func(err error) {
				if !invalidated.Load() {
					t.Error("completion fired before requesting a frame")
				}
				if callbackCalled.Load() != test.wantCallback {
					t.Errorf("settings callback called at completion = %v, want %v", callbackCalled.Load(), test.wantCallback)
				}
				if !screen.saveMu.TryLock() {
					t.Error("save completion fired before save serialization lock was released")
				} else {
					screen.saveMu.Unlock()
				}
				completed <- err
			})
			screen.queueSwitch(func() { invalidated.Store(true) }, &screen.installSwitch, false, func(settings *config.AppSettings, next bool) {
				settings.EnableModsOnInstall = next
			})
			select {
			case gotErr := <-completed:
				if !sameError(gotErr, test.wantCompletion) {
					t.Fatalf("completion error = %v, want %v", gotErr, test.wantCompletion)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("settings save wrapper did not signal completion")
			}
			tester := ui.NewTester(screen.View, 900, 700)
			if test.wantErrorText != "" && !tester.HasText(test.wantErrorText) {
				t.Fatalf("save error absent on the next frame: want %q", test.wantErrorText)
			}
		})
	}
}

func TestSettingsAsyncCompletionHookCanBeReplacedConcurrently(t *testing.T) {
	screen, err := NewSettings(&settingsCompletionBackend{settings: config.DefaultSettings()})
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	var group sync.WaitGroup
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			for range 100 {
				screen.SetAsyncCompletionHookForTesting(func(error) { calls.Add(1) })
				screen.notifyAsyncCompletionForTesting(nil)
			}
		}()
	}
	group.Wait()
	if calls.Load() == 0 {
		t.Fatal("concurrent settings completion observer replacement invoked no observers")
	}
}

func TestSettingsEndpointWrapperSignalsAfterAppearanceCallback(t *testing.T) {
	backend := &settingsCompletionBackend{settings: config.DefaultSettings()}
	screen, err := NewSettings(backend)
	if err != nil {
		t.Fatal(err)
	}
	const endpoint = "https://forge.example/api"
	screen.endpointRevision = 1
	screen.endpoint = endpoint
	var callbackCalled, invalidated atomic.Bool
	screen.OnSettingsChanged = func(config.AppSettings) { callbackCalled.Store(true) }
	completed := make(chan error, 1)
	screen.SetAsyncCompletionHookForTesting(func(err error) {
		if !invalidated.Load() {
			t.Error("completion fired before requesting a frame")
		}
		if !callbackCalled.Load() {
			t.Error("endpoint completion fired before appearance callback")
		}
		completed <- err
	})
	screen.saveEndpoint(func() { invalidated.Store(true) }, endpoint, 1)
	select {
	case err := <-completed:
		if err != nil {
			t.Fatalf("endpoint save wrapper failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("endpoint save wrapper did not signal completion")
	}
	backend.mu.Lock()
	savedEndpoint := backend.settings.ForgeEndpoint
	backend.mu.Unlock()
	screen.mu.Lock()
	gotEndpoint, gotPersisted := screen.endpoint, screen.settings.ForgeEndpoint
	screen.mu.Unlock()
	if savedEndpoint != endpoint || gotEndpoint != endpoint || gotPersisted != endpoint {
		t.Fatalf("endpoint state at completion: backend=%q visible=%q persisted=%q", savedEndpoint, gotEndpoint, gotPersisted)
	}
}

func TestSettingsEndpointWrapperReportsBackendAndAppearanceErrors(t *testing.T) {
	for _, test := range []struct {
		name           string
		getErr         error
		saveErr        error
		effectErr      error
		wantCallback   bool
		wantErrorText  string
		wantCompletion error
	}{
		{
			name:           "read error",
			getErr:         errors.New("settings read failed"),
			wantErrorText:  "Could not save Forge endpoint: settings read failed",
			wantCompletion: errors.New("settings read failed"),
		},
		{
			name:           "save error",
			saveErr:        errors.New("settings write failed"),
			wantErrorText:  "Could not save Forge endpoint: settings write failed",
			wantCompletion: errors.New("settings write failed"),
		},
		{
			name:           "appearance error",
			effectErr:      errors.New("appearance unavailable"),
			wantCallback:   true,
			wantErrorText:  "Settings saved, but applying appearance failed: appearance unavailable",
			wantCompletion: errors.New("appearance unavailable"),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			backend := &settingsCompletionBackend{
				settings: config.DefaultSettings(),
				saveErr:  test.saveErr, effectErr: test.effectErr,
			}
			screen, err := NewSettings(backend)
			if err != nil {
				t.Fatal(err)
			}
			backend.mu.Lock()
			backend.getErr = test.getErr
			backend.mu.Unlock()
			const endpoint = "https://forge.example/api"
			screen.endpointRevision = 1
			screen.endpoint = endpoint
			var callbackCalled, invalidated atomic.Bool
			screen.OnSettingsChanged = func(config.AppSettings) { callbackCalled.Store(true) }
			completed := make(chan error, 1)
			screen.SetAsyncCompletionHookForTesting(func(err error) {
				if !invalidated.Load() {
					t.Error("completion fired before requesting a frame")
				}
				if callbackCalled.Load() != test.wantCallback {
					t.Errorf("endpoint callback called at completion = %v, want %v", callbackCalled.Load(), test.wantCallback)
				}
				if !screen.saveMu.TryLock() {
					t.Error("endpoint completion fired before save serialization lock was released")
				} else {
					screen.saveMu.Unlock()
				}
				completed <- err
			})
			screen.saveEndpoint(func() { invalidated.Store(true) }, endpoint, 1)
			select {
			case gotErr := <-completed:
				if !sameError(gotErr, test.wantCompletion) {
					t.Fatalf("endpoint completion error = %v, want %v", gotErr, test.wantCompletion)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("endpoint error wrapper did not signal completion")
			}
			screen.mu.Lock()
			got := screen.endpointErr.text()
			screen.mu.Unlock()
			if got != test.wantErrorText {
				t.Fatalf("endpoint error = %q, want %q", got, test.wantErrorText)
			}
		})
	}
}

func sameError(got, want error) bool {
	if want == nil {
		return got == nil
	}
	return got != nil && strings.Contains(got.Error(), want.Error())
}

type heldSettingsCompletionBackend struct {
	*settingsCompletionBackend
	release chan struct{}
}

func (b *heldSettingsCompletionBackend) SaveSettings(settings config.AppSettings) (config.AppSettings, error) {
	<-b.release
	return b.settingsCompletionBackend.SaveSettings(settings)
}

func TestSettingsSwitchSaveKeepsOpenLanguagePicker(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "success"},
		{name: "failure", err: errors.New("fixture save rejected")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release := make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			defer unblock()
			b := &heldSettingsCompletionBackend{
				settingsCompletionBackend: &settingsCompletionBackend{settings: config.DefaultSettings(), saveErr: tc.err},
				release:                   release,
			}
			screen, err := NewSettings(b)
			if err != nil {
				t.Fatal(err)
			}
			locale := &settingsLocaleFixture{}
			screen.localeApp = locale
			done := make(chan error, 1)
			screen.SetAsyncCompletionHookForTesting(func(err error) { done <- err })
			tester := ui.NewTester(screen.View, 1200, 700)
			click := func(role ui.AccessRole, label string) {
				t.Helper()
				node, ok := tester.AccessByRole(role, label)
				if !ok || node.Offscreen {
					t.Fatalf("missing visible control %q: %+v", label, node)
				}
				tester.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
			}
			click(ui.RoleSwitch, "Warn before installing incompatible Forge versions")
			click(ui.RolePopUpButton, "Interface Language")
			requireMenu := func() {
				t.Helper()
				if option, ok := tester.AccessByRole(ui.RoleListItem, "English"); !ok || option.Offscreen {
					t.Fatal("language picker did not stay open")
				}
			}
			requireMenu()
			unblock()
			select {
			case got := <-done:
				if !errors.Is(got, tc.err) {
					t.Fatalf("save error = %v, want %v", got, tc.err)
				}
			case <-time.After(time.Second):
				t.Fatal("switch save did not settle")
			}
			tester.Frame()
			requireMenu()
			tester.Key(0, ui.KeyEnd)
			tester.Key(0, ui.KeyEnter)
			if locale.chosen != "en" {
				t.Fatal("open menu lost working keyboard navigation")
			}
		})
	}
}
