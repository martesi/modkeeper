package uiapp_test

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
)

var installedTaskCenter *screens.TaskCenter
var installedLibraryState *screens.LibraryState
var installedRegistryState *screens.RegistryState
var installedManageState *screens.ManageLibraryState

func installRootScreens(settingsTheme *uiapp.Theme) {
	installRootScreensWithSettingsChanged(settingsTheme, nil)
}

func installRootScreensWithSettingsChanged(settingsTheme *uiapp.Theme, onSettingsChanged func(config.AppSettings)) {
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		var taskCenterErr error
		installedTaskCenter, taskCenterErr = screens.NewTaskCenter(bus, nil, b)
		registry := &screens.RegistryState{Backend: b, ShellLayout: true, TitlebarSearch: true}
		registry.OnManageLibraries = manage
		library := screens.NewLibraryState()
		library.TitlebarSearch = true
		manageState := screens.NewManageLibraryState()
		installedLibraryState, installedRegistryState, installedManageState = library, registry, manageState
		settings, settingsErr := screens.NewSettings(b)
		return uiapp.RootScreens{
			Library: func(theme uiapp.Theme) {
				screens.LibraryViewWithActions(b, theme, library, manage, nil, nil)
			},
			Registry: func(theme uiapp.Theme) { registry.Theme = theme; screens.RegistryView(registry) },
			Settings: func(theme uiapp.Theme) {
				*settingsTheme = theme
				if settingsErr == nil {
					settings.ViewWithTheme(theme)
				} else {
					ui.Text("Settings unavailable")
				}
			},
			SetSettingsChanged: func(changed func(config.AppSettings)) {
				if settings != nil {
					settings.OnSettingsChanged = func(saved config.AppSettings) {
						changed(saved)
						if onSettingsChanged != nil {
							onSettingsChanged(saved)
						}
					}
				}
			},
			OnManageOpen:           manageState.Open,
			OnManageClose:          manageState.Close,
			ManageActivationStatus: manageState.ViewActivationStatus,
			ManageLibrary:          func(theme uiapp.Theme) { screens.ManageLibraryViewWithState(b, theme, manageState) },
			TaskCenter: func() {
				if taskCenterErr != nil {
					ui.Text("Task Center unavailable: " + taskCenterErr.Error())
					return
				}
				installedTaskCenter.View()
			},
			SetSearchQuery: func(query string) {
				library.Search = query
				library.Refresh()
			},
			LibrarySearchQuery: func() string { return library.Search },
			SyncSessionState: func(*uiapp.SessionState) {
				library.Refresh()
				manageState.Refresh()
				registry.Refresh()
			},
			SetRegistrySearchQuery: registry.SetQuery,
			SubmitRegistrySearch:   registry.SubmitSearch,
			RegisterTask: func(taskID, libraryID string, operation models.TaskOperation) {
				if installedTaskCenter != nil {
					installedTaskCenter.Register(taskID, libraryID, operation)
				}
			},
		}
	})
}

func waitForRootText(t *testing.T, tester *ui.Tester, text string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for !tester.HasText(text) {
		if time.Now().After(deadline) {
			t.Fatalf("%q did not appear: %q", text, tester.Texts())
		}
		tester.Frame()
		runtime.Gosched()
	}
}

func focusRootControl(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	for range 100 {
		if tester.Focused(label) {
			return
		}
		tester.Key(0, ui.KeyTab)
	}
	t.Fatalf("keyboard focus did not reach %q: %q", label, tester.Texts())
}

func waitForRoot(t *testing.T, tester *ui.Tester) {
	t.Helper()
	if _, err := waitForRootWithClock(tester, 10*time.Second, time.Now); err != nil {
		t.Fatal(err)
	}
}

func waitForRootWithClock(tester *ui.Tester, timeout time.Duration, now func() time.Time) (int, error) {
	started := now()
	deadline := started.Add(timeout)
	frames := 0
	for {
		if tester.HasText("Library") {
			return frames, nil
		}
		texts := tester.Texts()
		for _, text := range texts {
			if strings.HasPrefix(text, "Could not connect:") {
				return frames, fmt.Errorf("root startup failed: %s", text)
			}
		}
		observedAt := now()
		if !observedAt.Before(deadline) {
			return frames, fmt.Errorf("root did not finish initialization before %s deadline (elapsed %s, frames %d): rendered text=%q", timeout, observedAt.Sub(started), frames, texts)
		}
		tester.Frame()
		frames++
		runtime.Gosched()
	}
}

func TestWaitForRootAllowsMoreThan1000Frames(t *testing.T) {
	ready := ui.NewSignal(false)
	tester := ui.NewTester(func() {
		// Tester advances its clock by 16 ms per frame without rebuilding the view.
		ui.Current().After(32*time.Second, func() { ready.Set(true) })
		ui.Show(ready.Get, func() { ui.Text("Library") })
	}, 800, 600)
	now := deterministicRootWaitClock()
	frames, err := waitForRootWithClock(tester, time.Second, now)
	if err != nil {
		t.Fatal(err)
	}
	if frames <= 1000 {
		t.Fatalf("readiness completed after %d frames; want more than 1,000", frames)
	}
}

func TestWaitForRootTimeoutReportsDiagnostics(t *testing.T) {
	tester := ui.NewTester(func() { ui.Text("Connecting…") }, 800, 600)
	_, err := waitForRootWithClock(tester, 2*time.Millisecond, deterministicRootWaitClock())
	if err == nil {
		t.Fatal("wait unexpectedly succeeded without Library readiness")
	}
	for _, diagnostic := range []string{"2ms deadline", "frames", "rendered text", "Connecting…"} {
		if !strings.Contains(err.Error(), diagnostic) {
			t.Errorf("timeout error %q does not include %q", err, diagnostic)
		}
	}
}

func TestWaitForRootReturnsConnectionFailurePromptly(t *testing.T) {
	const connectionError = "Could not connect: backend offline"
	tester := ui.NewTester(func() { ui.Text(connectionError) }, 800, 600)
	frames, err := waitForRootWithClock(tester, time.Second, deterministicRootWaitClock())
	if err == nil || err.Error() != "root startup failed: "+connectionError {
		t.Fatalf("connection failure = %v; want the rendered startup error", err)
	}
	if frames != 0 {
		t.Fatalf("connection failure was not detected on the first poll: %d frames", frames)
	}
}

func deterministicRootWaitClock() func() time.Time {
	now := time.Time{}
	return func() time.Time {
		now = now.Add(time.Microsecond)
		return now
	}
}

func contrast(foreground, background uiapp.Color) float64 {
	a, b := luminance(foreground), luminance(background)
	if a < b {
		a, b = b, a
	}
	return (a + 0.05) / (b + 0.05)
}

func luminance(color uiapp.Color) float64 {
	channel := func(value uint8) float64 {
		v := float64(value) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	r, g, b := channel(uint8(color>>24)), channel(uint8(color>>16)), channel(uint8(color>>8))
	return 0.2126*r + 0.7152*g + 0.0722*b
}

func resolvedThemeForTest(mode config.ThemeMode, systemDark bool, accent string) uiapp.Theme {
	return uiapp.MKResolveTheme(string(mode), systemDark, accent)
}
