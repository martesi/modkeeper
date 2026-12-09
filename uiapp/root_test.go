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
	"github.com/martes/modkeeper/uiapp/testkit"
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
		registry := &screens.RegistryState{Backend: b}
		registry.OnManageLibraries = manage
		library := screens.NewLibraryState()
		manageState := screens.NewManageLibraryState()
		installedLibraryState, installedRegistryState, installedManageState = library, registry, manageState
		settings, settingsErr := screens.NewSettings(b)
		return uiapp.RootScreens{
			Library: func(c *ui.Context, theme uiapp.Theme) {
				screens.LibraryViewWithActions(c, b, theme, library, manage, nil, nil)
			},
			Registry: func(c *ui.Context, theme uiapp.Theme) { registry.Theme = theme; screens.RegistryView(c, registry) },
			Settings: func(c *ui.Context, theme uiapp.Theme) {
				*settingsTheme = theme
				if settingsErr == nil {
					settings.ViewWithTheme(c, theme)
				} else {
					ui.Text(c, "Settings unavailable")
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
			OnManageOpen:  manageState.Open,
			ManageLibrary: func(c *ui.Context, theme uiapp.Theme) { screens.ManageLibraryViewWithState(c, b, theme, manageState) },
			TaskCenter: func(c *ui.Context) {
				if taskCenterErr != nil {
					ui.Text(c, "Task Center unavailable: "+taskCenterErr.Error())
					return
				}
				installedTaskCenter.View(c)
			},
			SetSearchQuery: func(query string) {
				library.Search = query
				registry.Query = query
			},
			RegisterTask: func(taskID, libraryID string, operation models.TaskOperation) {
				if installedTaskCenter != nil {
					installedTaskCenter.Register(taskID, libraryID, operation)
				}
			},
		}
	})
}

func TestRootManagePolicyKeyboardSelectsNextRuntimeOption(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatal(err)
	}

	selection, found := tester.AccessByRole(ui.RolePopUpButton, "Target runtime")
	if !found || selection.Value != string(models.TargetWindows) {
		t.Fatalf("starting runtime selection = %+v, found=%v; want Windows", selection, found)
	}
	focusRootControl(t, tester, "Target runtime")
	tester.Key(0, ui.KeyDown) // open on the current Windows choice
	selection, found = tester.AccessByRole(ui.RolePopUpButton, "Target runtime")
	if !found || !selection.Expanded || selection.Value != string(models.TargetWindows) {
		t.Fatalf("ArrowDown should open the Windows selection: %+v, found=%v", selection, found)
	}
	tester.Key(0, ui.KeyDown) // move the highlight to Linux without choosing it
	linux, found := tester.AccessByRole(ui.RoleOption, string(models.TargetLinux))
	selection, selectionFound := tester.AccessByRole(ui.RolePopUpButton, "Target runtime")
	if !found || !linux.Focused || !selectionFound || !selection.Expanded || selection.Value != string(models.TargetWindows) {
		t.Fatalf("second ArrowDown should highlight Linux while Windows remains selected: option=%+v found=%v selection=%+v found=%v",
			linux, found, selection, selectionFound)
	}
	tester.Key(0, ui.KeyEnter)
	selection, found = tester.AccessByRole(ui.RolePopUpButton, "Target runtime")
	if !found || selection.Expanded || selection.Value != string(models.TargetLinux) {
		t.Fatalf("Enter did not choose the highlighted Linux runtime: %+v, found=%v", selection, found)
	}
}

type blockingRegistryOpenBackend struct {
	uiapp.Backend
	entered chan struct{}
	release chan struct{}
}

func (b *blockingRegistryOpenBackend) ForgeSearch(string, uint32, uint32, uint32) (*models.ForgeSearchResponse, error) {
	item := models.ForgeSearchItem{Kind: models.ForgeKindMod, ID: 17, Name: "Responsive Registry item"}
	return &models.ForgeSearchResponse{Mods: models.ForgeSearchPage{Items: []models.ForgeSearchItem{item}}, Addons: models.ForgeSearchPage{}, ScopeToken: "root-test-scope-token"}, nil
}

func (b *blockingRegistryOpenBackend) ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, _, _, _, _ string) (*models.ForgeSearchResponse, bool, error) {
	response, err := b.ForgeSearch(query, modPage, addonPage, perPage)
	return response, true, err
}

func (b *blockingRegistryOpenBackend) ForgeModDetail(string, uint32) (*models.ForgeDetail, error) {
	close(b.entered)
	<-b.release
	return &models.ForgeDetail{Name: "Responsive Registry item", Kind: models.ForgeKindMod, ID: 17}, nil
}

func TestRootRegistryOpenDoesNotBlockFrameWhileBackendIsPending(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	blocking := &blockingRegistryOpenBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus), entered: make(chan struct{}), release: make(chan struct{})}
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, _ func()) uiapp.RootScreens {
		registry := &screens.RegistryState{Backend: blocking, Theme: uiapp.Light(), Kind: "All", Sort: "Relevance", View: "list", Page: 1}
		return uiapp.RootScreens{
			Library:  func(c *ui.Context, _ uiapp.Theme) { ui.Text(c, "Responsive Library") },
			Registry: func(c *ui.Context, theme uiapp.Theme) { registry.Theme = theme; screens.RegistryView(c, registry) },
		}
	})
	defer close(blocking.release)
	tester := ui.NewTester(uiapp.NewRootView(blocking, bus), 1200, 800)
	waitForRoot(t, tester)
	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "Responsive Registry item")
	if err := tester.Click("Responsive Registry item"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-blocking.entered:
	case <-time.After(time.Second):
		t.Fatal("Registry detail request did not start")
	}
	if err := tester.Click("Library"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Responsive Library") {
		t.Fatalf("root frame stopped responding during Registry open: %q", tester.Texts())
	}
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

func TestRootNavigationAndResolvedTheme(t *testing.T) {
	tests := []struct {
		name       string
		mode       config.ThemeMode
		systemDark bool
		wantDark   bool
	}{
		{name: "dark app on light system", mode: config.ThemeDark, systemDark: false, wantDark: true},
		{name: "light app on dark system", mode: config.ThemeLight, systemDark: true, wantDark: false},
		{name: "system mode on dark system", mode: config.ThemeSystem, systemDark: true, wantDark: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := testkit.NewFixture(t)
			settings, err := fixture.App.GetSettings()
			if err != nil {
				t.Fatal(err)
			}
			settings.Theme, settings.AccentColor = tt.mode, "pink"
			if _, err := fixture.App.SaveSettings(settings); err != nil {
				t.Fatal(err)
			}
			bus := uiapp.NewEventBus()
			backend := uiapp.NewDesktopBackend(fixture.App, bus)
			var settingsTheme uiapp.Theme
			installRootScreens(&settingsTheme)
			tester := ui.NewTester(uiapp.NewRootViewWithSystemPreference(backend, bus, tt.systemDark), 1200, 800)
			waitForRoot(t, tester)
			if !tester.HasText("Library") {
				t.Fatalf("Library missing: %q", tester.Texts())
			}
			if !tester.HasText("Search mods…") {
				t.Fatalf("Library search placeholder missing: %q", tester.Texts())
			}
			if err := tester.Click("Settings"); err != nil {
				t.Fatal(err)
			}
			if !tester.HasText("Search unavailable here") {
				t.Fatalf("Settings search placeholder missing: %q", tester.Texts())
			}
			if !tester.HasText("Find and configure settings instantly.") {
				t.Fatalf("Settings missing: %q", tester.Texts())
			}
			settingsIntro, ok := tester.Find("Find and configure settings instantly.")
			if !ok || settingsIntro.Y < 44 || settingsIntro.Y > 90 {
				t.Fatalf("Settings intro bounds = %+v, found=%v; want near the titlebar at y=44-90", settingsIntro, ok)
			}
			if settingsTheme != resolvedThemeForTest(tt.mode, tt.systemDark, settings.AccentColor) {
				t.Fatalf("Settings received theme %+v, root resolved %+v", settingsTheme, resolvedThemeForTest(tt.mode, tt.systemDark, settings.AccentColor))
			}
			if err := tester.Click("Registry"); err != nil {
				t.Fatal(err)
			}
			if !tester.HasText("Registry") {
				t.Fatalf("Registry missing: %q", tester.Texts())
			}
			if !tester.HasText("Search Forge mods & addons…") {
				t.Fatalf("Registry search placeholder missing: %q", tester.Texts())
			}

			resolved := uiapp.MKResolveTheme(string(tt.mode), tt.systemDark, settings.AccentColor)
			if resolved.Dark != tt.wantDark {
				t.Fatalf("resolved dark=%v, want %v", resolved.Dark, tt.wantDark)
			}
			if ratio := contrast(resolved.Foreground, resolved.Background); ratio < 4.5 {
				t.Fatalf("root and Settings text contrast %.2f:1, want >= 4.5:1 (text rendering unavailable; checked active theme tokens)", ratio)
			}
			if theme := uiapp.MKResolveTheme(string(tt.mode), tt.systemDark, settings.AccentColor); theme != settingsTheme {
				t.Fatalf("root theme tokens %+v differ from resolved screen tokens %+v", theme, settingsTheme)
			}
		})
	}
}

func TestRootTaskCenterEmptyLayout(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	if err := tester.Click("Tasks"); err != nil {
		t.Fatal(err)
	}
	bounds := func(name string) ui.Rect {
		t.Helper()
		rect, ok := tester.Find(name)
		if !ok {
			t.Fatalf("%q is not visible: %q", name, tester.Texts())
		}
		return rect
	}
	anchor, panel := bounds("Task center"), bounds("task-center.popover")
	if gap := panel.X - anchor.X - anchor.W; gap < 4 || gap > 16 || math.Abs(float64(panel.Y+panel.H-anchor.Y-anchor.H)) > 2 {
		t.Fatalf("task popover %+v is not beside and bottom-aligned with Tasks %+v", panel, anchor)
	}
	title, close := bounds("task-center.title"), bounds("Close task center")
	if close.X <= title.X+title.W || math.Abs(float64(close.Y+close.H/2-title.Y-title.H/2)) > 2 || close.W > 32 {
		t.Fatalf("close control %+v is not compact and inline with title %+v", close, title)
	}
	if bounds("task-center.history").Y <= title.Y || !tester.HasText("Recent tasks") || !tester.HasText("No events yet.") {
		t.Fatalf("task popover lacks the empty history card: %q", tester.Texts())
	}
}

func TestRootTaskCenterCanBeDismissed(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	backend := uiapp.NewDesktopBackend(fixture.App, bus)
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	tasks := installedTaskCenter
	tasks.Register("task-dismiss", "library", models.TaskOperationSync)
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "task-dismiss", LibraryID: "library", Operation: models.TaskOperationSync, Sequence: 1, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	tasks.ProcessPending()
	if err := tester.Click("Tasks"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tester.Find("task-center.title"); !ok {
		t.Fatalf("task center did not open: %q", tester.Texts())
	}
	if _, ok := tester.Find("task-center.popover"); !ok {
		t.Fatal("task center is not rendered in its rail-anchored popover")
	}
	if _, ok := tester.Find("task-center.scroll"); !ok {
		t.Fatal("task center content is not scrollable")
	}
	if err := tester.Click("Dismiss Sync for library"); err != nil {
		t.Fatal(err)
	}
	if len(tasks.History()) != 0 {
		t.Fatalf("task dismissal left history: %+v", tasks.History())
	}
	if err := tester.Click("Close task center"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tester.Find("task-center.popover"); ok {
		t.Fatalf("task center did not close: %q", tester.Texts())
	}
	if !tester.Focused("Tasks") {
		t.Fatalf("closing Task Center did not restore focus to its launcher: %q", tester.Texts())
	}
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
	framesRendered := 0
	tester := ui.NewTester(func(c *ui.Context) {
		framesRendered++
		if framesRendered > 2000 {
			ui.Text(c, "Library")
		}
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
	tester := ui.NewTester(func(c *ui.Context) { ui.Text(c, "Connecting…") }, 800, 600)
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
	tester := ui.NewTester(func(c *ui.Context) { ui.Text(c, connectionError) }, 800, 600)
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
