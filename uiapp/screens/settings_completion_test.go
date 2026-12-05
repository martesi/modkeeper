package screens

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
			var callbackCalled atomic.Bool
			screen.OnSettingsChanged = func(config.AppSettings) { callbackCalled.Store(true) }
			completed := make(chan error, 1)
			screen.SetAsyncCompletionHookForTesting(func(err error) {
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
			screen.save(func(settings *config.AppSettings) { settings.Theme = config.ThemeDark })
			select {
			case gotErr := <-completed:
				if !sameError(gotErr, test.wantCompletion) {
					t.Fatalf("completion error = %v, want %v", gotErr, test.wantCompletion)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("settings save wrapper did not signal completion")
			}
			screen.mu.Lock()
			gotErrorText := screen.err
			screen.mu.Unlock()
			if gotErrorText != test.wantErrorText {
				t.Fatalf("settings error state = %q, want %q", gotErrorText, test.wantErrorText)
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
	screen.endpointDraft = endpoint
	screen.endpointDirty = true
	var callbackCalled atomic.Bool
	screen.OnSettingsChanged = func(config.AppSettings) { callbackCalled.Store(true) }
	completed := make(chan error, 1)
	screen.SetAsyncCompletionHookForTesting(func(err error) {
		if !callbackCalled.Load() {
			t.Error("endpoint completion fired before appearance callback")
		}
		completed <- err
	})
	screen.saveEndpoint(endpoint, 1)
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
	gotEndpoint, gotDraft, gotDirty := screen.endpoint, screen.endpointDraft, screen.endpointDirty
	screen.mu.Unlock()
	if savedEndpoint != endpoint || gotEndpoint != endpoint || gotDraft != "" || gotDirty {
		t.Fatalf("endpoint state at completion: backend=%q endpoint=%q draft=%q dirty=%v", savedEndpoint, gotEndpoint, gotDraft, gotDirty)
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
			wantErrorText:  "Could not save settings: settings read failed",
			wantCompletion: errors.New("settings read failed"),
		},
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
			screen.endpointDraft = endpoint
			screen.endpointDirty = true
			var callbackCalled atomic.Bool
			screen.OnSettingsChanged = func(config.AppSettings) { callbackCalled.Store(true) }
			completed := make(chan error, 1)
			screen.SetAsyncCompletionHookForTesting(func(err error) {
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
			screen.saveEndpoint(endpoint, 1)
			select {
			case gotErr := <-completed:
				if !sameError(gotErr, test.wantCompletion) {
					t.Fatalf("endpoint completion error = %v, want %v", gotErr, test.wantCompletion)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("endpoint error wrapper did not signal completion")
			}
			screen.mu.Lock()
			gotErrorText := screen.err
			screen.mu.Unlock()
			if gotErrorText != test.wantErrorText {
				t.Fatalf("endpoint error state = %q, want %q", gotErrorText, test.wantErrorText)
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
