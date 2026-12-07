package uiapp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"runtime"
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
		installedLibraryState, installedRegistryState = library, registry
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

func TestRootAppliesSettingsThemeChange(t *testing.T) {
	fixture := testkit.NewFixture(t)
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.Theme = config.ThemeLight
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	bus := uiapp.NewEventBus()
	var settingsTheme uiapp.Theme
	installRootScreens(&settingsTheme)
	tester := ui.NewTester(uiapp.NewRootViewWithSystemPreference(uiapp.NewDesktopBackend(fixture.App, bus), bus, false), 1200, 800)
	waitForRoot(t, tester)
	if err := tester.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	for range 1000 {
		tester.Frame()
		runtime.Gosched()
		if settingsTheme == uiapp.Dark() {
			return
		}
	}
	t.Fatalf("root did not apply saved dark theme; settings theme=%+v texts=%q", settingsTheme, tester.Texts())
}

func TestRootSettingsSaveChangesRegistryWarningBehavior(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	settingsChanged := make(chan config.AppSettings, 1)
	installRootScreensWithSettingsChanged(new(uiapp.Theme), func(settings config.AppSettings) {
		settingsChanged <- settings
	})
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	externalSettings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	externalSettings.Language = "fr-FR"
	if _, err := fixture.App.SaveSettings(externalSettings); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	switchControl, ok := tester.AccessByRole(ui.RoleSwitch, "Warn before installing incompatible Forge versions")
	if !ok {
		t.Fatal("warning preference switch is missing")
	}
	tester.ClickAt(switchControl.Bounds.X+switchControl.Bounds.W/2, switchControl.Bounds.Y+switchControl.Bounds.H/2)
	select {
	case saved := <-settingsChanged:
		if saved.WarnIncompatibleForgeInstall {
			t.Fatal("settings save callback still reported incompatible-version warnings enabled")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("settings save did not complete through the root settings callback")
	}
	tester.Frame()
	if bus.SessionState().Workspace().Settings.WarnIncompatibleForgeInstall {
		t.Fatal("settings save did not update the root session workspace")
	}
	settingsAfterSave, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settingsAfterSave.Language != "fr-FR" {
		t.Fatalf("save overwrote a setting changed by another session: language=%q", settingsAfterSave.Language)
	}
	registry := installedRegistryState
	item := models.ForgeSearchItem{Kind: models.ForgeKindMod, ID: 7, Name: "Incompatible mod"}
	constraint := ">=9.0.0"
	registry.Results = &models.ForgeSearchResponse{Mods: models.ForgeSearchPage{Items: []models.ForgeSearchItem{item}}, Addons: models.ForgeSearchPage{}}
	registry.SelectedItem = &item
	registry.Detail = &models.ForgeDetail{Name: item.Name, Kind: item.Kind, ID: item.ID}
	registry.Versions = &models.ForgeVersionsPage{Kind: item.Kind, ItemID: item.ID, Versions: []models.ForgeVersion{{Kind: item.Kind, ItemID: item.ID, ID: 8, Version: "9.0.0", SPTVersionConstraint: &constraint}}}
	installRequested := make(chan struct{}, 1)
	registry.OnInstall = func(string, models.ForgeVersion) { installRequested <- struct{}{} }
	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Install 9.0.0"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if tester.HasText("Install anyway") {
		t.Fatalf("Registry displayed the warning after it was disabled: %q", tester.Texts())
	}
	select {
	case <-installRequested:
	case <-time.After(time.Second):
		t.Fatalf("Registry did not dispatch the install after the warning was disabled: %q", tester.Texts())
	}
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

type blockingRegistryOpenBackend struct {
	uiapp.Backend
	entered chan struct{}
	release chan struct{}
}

func (b *blockingRegistryOpenBackend) ForgeSearch(string, uint32, uint32, uint32) (*models.ForgeSearchResponse, error) {
	item := models.ForgeSearchItem{Kind: models.ForgeKindMod, ID: 17, Name: "Responsive Registry item"}
	return &models.ForgeSearchResponse{Mods: models.ForgeSearchPage{Items: []models.ForgeSearchItem{item}}, Addons: models.ForgeSearchPage{}}, nil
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
}

type startupWarningBackend struct {
	uiapp.Backend
	warning string
}

func (b *startupWarningBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	workspace, err := b.Backend.GetLibraryWorkspace()
	if err == nil && workspace != nil {
		workspace.ConfigWarning = &b.warning
	}
	return workspace, err
}

func TestRootRendersSessionStartupWarning(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	backend := &startupWarningBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus), warning: "Keep the recovery backups."}
	registerLibraryOnlyRootScreens()
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	if !tester.HasText("Warning: Keep the recovery backups.") {
		t.Fatalf("root did not render the startup warning: %q", tester.Texts())
	}
}

func TestRootAppliesTaskResetWorkspaceSnapshot(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	backend := uiapp.NewDesktopBackend(fixture.App, bus)
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	if !tester.HasText("Import archives") {
		t.Fatal("fixture should start with an active library")
	}

	if err := publishCurrentWorkspaceReset(bus); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		tester.Frame()
		runtime.Gosched()
		if tester.HasText("Activate a library") {
			break
		}
	}
	if !tester.HasText("Activate a library") {
		t.Fatalf("root Library did not apply reset workspace snapshot: %q", tester.Texts())
	}
	if tester.HasText("Import archives") {
		t.Fatalf("root actions still use pre-reset workspace: %q", tester.Texts())
	}
}

func TestRootResetDuringInitializationIsNotOverwritten(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	settingsBackend := &initializationBlockingBackend{
		Backend: uiapp.NewDesktopBackend(fixture.App, bus),
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	backend := &newerCheckpointBackend{initializationBlockingBackend: settingsBackend}
	registerLibraryOnlyRootScreens()
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	select {
	case <-settingsBackend.entered:
	case <-time.After(time.Second):
		t.Fatal("background initialization did not start")
	}
	if err := publishEmptyWorkspaceReset(bus); err != nil {
		t.Fatal(err)
	}
	close(settingsBackend.release)
	waitForRoot(t, tester)
	if !tester.HasText("Import archives") {
		t.Fatalf("older reset replaced the newer checkpoint workspace: %q", tester.Texts())
	}
	if !tester.HasText("Manage Library") {
		t.Fatalf("screen backend cache did not use the newer checkpoint workspace: %q", tester.Texts())
	}
}

func TestRootUsesBackendWorkspaceWhenOnlyOlderResetExists(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	if err := publishEmptyWorkspaceReset(bus); err != nil {
		t.Fatal(err)
	}
	registerLibraryOnlyRootScreens()
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	if !tester.HasText("Import archives") {
		t.Fatalf("older reset replaced the fetched active workspace: %q", tester.Texts())
	}
	if !tester.HasText("Manage Library") {
		t.Fatalf("screen backend cache did not use the fetched workspace: %q", tester.Texts())
	}
}

func TestRootResetDuringScreenFactoryIsNotOverwritten(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	resetErr := make(chan error, 1)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, factoryBus *uiapp.EventBus, _ func()) uiapp.RootScreens {
		resetErr <- publishCurrentWorkspaceReset(bus)
		return libraryOnlyRootScreens(b, factoryBus)
	})
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	if err := <-resetErr; err != nil {
		t.Fatal(err)
	}
	assertRootWorkspaceReset(t, tester)
}

type initializationBlockingBackend struct {
	uiapp.Backend
	entered chan struct{}
	release chan struct{}
}

type newerCheckpointBackend struct {
	*initializationBlockingBackend
}

func (b *newerCheckpointBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	checkpoint, err := b.initializationBlockingBackend.Backend.GetCheckpoint()
	if err != nil || checkpoint == nil {
		return checkpoint, err
	}
	checkpoint.Epoch = "reset-epoch"
	checkpoint.VersionedWorkspace.ServerEpoch = checkpoint.Epoch
	checkpoint.VersionedWorkspace.WorkspaceRevision = 2
	return checkpoint, nil
}

func (b *initializationBlockingBackend) GetSettings() (config.AppSettings, error) {
	close(b.entered)
	<-b.release
	return config.DefaultSettings(), nil
}

func (b *blockingBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	return &models.LibraryCheckpoint{Epoch: "blocking-epoch", VersionedWorkspace: models.LibraryWorkspace{ServerEpoch: "blocking-epoch", WorkspaceRevision: 1}}, nil
}

func registerLibraryOnlyRootScreens() {
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, _ func()) uiapp.RootScreens {
		return libraryOnlyRootScreens(b, bus)
	})
}

func libraryOnlyRootScreens(b uiapp.Backend, bus *uiapp.EventBus) uiapp.RootScreens {
	state := screens.NewLibraryState()
	tasks, tasksErr := screens.NewTaskCenter(bus, nil, b)
	return uiapp.RootScreens{
		Library: func(c *ui.Context, theme uiapp.Theme) {
			screens.LibraryViewWithActions(c, b, theme, state, nil, nil, nil)
		},
		TaskCenter: func(c *ui.Context) {
			if tasksErr != nil {
				ui.Text(c, "Task Center unavailable: "+tasksErr.Error())
				return
			}
			tasks.View(c)
		},
	}
}

func publishEmptyWorkspaceReset(bus *uiapp.EventBus) error {
	data, err := json.Marshal(map[string]any{
		"reason": "future_cursor",
		"epoch":  "reset-epoch",
		"workspace": &models.LibraryWorkspace{
			ServerEpoch: "reset-epoch", WorkspaceRevision: 1,
			Libraries: []models.LibraryEntry{}, ModsByLibraryID: map[string][]models.ModSummary{},
			ToolsByLibraryID: map[string][]models.ToolSummary{},
		},
	})
	if err != nil {
		return err
	}
	return bus.PublishRaw(uiapp.EventReset, data)
}

func publishCurrentWorkspaceReset(bus *uiapp.EventBus) error {
	current := bus.SessionState().Workspace()
	if current == nil || current.ServerEpoch == "" {
		return errors.New("cannot publish reset before a workspace checkpoint")
	}
	workspace := &models.LibraryWorkspace{
		ServerEpoch: current.ServerEpoch, WorkspaceRevision: current.WorkspaceRevision + 1,
		Libraries: []models.LibraryEntry{}, ModsByLibraryID: map[string][]models.ModSummary{},
		ToolsByLibraryID: map[string][]models.ToolSummary{},
	}
	data, err := json.Marshal(map[string]any{"reason": "server_restart", "epoch": current.ServerEpoch, "workspace": workspace})
	if err != nil {
		return err
	}
	return bus.PublishRaw(uiapp.EventReset, data)
}

func assertRootWorkspaceReset(t *testing.T, tester *ui.Tester) {
	t.Helper()
	if !tester.HasText("Activate a library") {
		t.Fatalf("root did not retain reset workspace: %q", tester.Texts())
	}
	if tester.HasText("Import archives") {
		t.Fatalf("initial workspace overwrote reset in root or screen backend: %q", tester.Texts())
	}
}

func TestRootCommandPalette(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	if !tester.HasText("Library mods") {
		t.Fatalf("Ctrl+K did not open palette: %q", tester.Texts())
	}
	tester.Type("Settings")
	tester.Frame()
	if installedLibraryState.Search != "Settings" || installedRegistryState.Query != "Settings" {
		t.Fatalf("palette query did not reach screen search state: Library=%q Registry=%q", installedLibraryState.Search, installedRegistryState.Query)
	}
	if !tester.HasText("Settings") || tester.HasText("No results") {
		t.Fatalf("palette query did not filter results: %q", tester.Texts())
	}
	tester.KeyDown(ui.KeyEnter)
	tester.Frame()
	if !tester.HasText("Find and configure settings instantly.") {
		t.Fatalf("Enter did not navigate to Settings: %q", tester.Texts())
	}
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	tester.KeyDown(ui.KeyEscape)
	tester.Frame()
	if tester.HasText("Library mods") {
		t.Fatalf("Escape did not close palette: %q", tester.Texts())
	}
}

func TestRootPaletteDefaultsToLocateInstalledMod(t *testing.T) {
	fixture := testkit.NewFixture(t)
	fixture.InstallArchives(fixture.WriteArchive("palette-example", "entry.dll"))
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyK)
	if !tester.HasText("Locate") || tester.HasText("Navigation") {
		t.Fatalf("default palette did not show contextual mod: %q", tester.Texts())
	}
	tester.Key(0, ui.KeyEnter)
	if tester.HasText("Library mods") || installedLibraryState.Search != "" {
		t.Fatalf("Enter did not locate the mod without changing the query: search=%q texts=%q", installedLibraryState.Search, tester.Texts())
	}
}

func TestRootPaletteReopenAndPointerLocate(t *testing.T) {
	fixture := testkit.NewFixture(t)
	fixture.InstallArchives(fixture.WriteArchive("palette-example", "entry.dll"))
	workspace := fixture.Workspace()
	mod := workspace.ModsByLibraryID[*workspace.ActiveLibraryID][0]
	bus := uiapp.NewEventBus()
	var located []string
	uiapp.RegisterRootScreens(func(uiapp.Backend, *uiapp.EventBus, func()) uiapp.RootScreens {
		return uiapp.RootScreens{
			Library:   func(c *ui.Context, _ uiapp.Theme) { ui.Text(c, "Fixture library") },
			LocateMod: func(id string) { located = append(located, id) },
		}
	})
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type(mod.Name)
	tester.Key(0, ui.KeyEnter)
	if len(located) != 1 || located[0] != mod.ID {
		t.Fatalf("keyboard locate = %v, want %q", located, mod.ID)
	}
	if err := tester.Click("shell.search-trigger"); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type(mod.Name)
	if !tester.HasText("Locate") || !tester.Focused("Library mods") {
		t.Fatalf("reopened palette has no focused matching result: %q", tester.Texts())
	}
	tester.ClickAt(600, 428)
	if len(located) != 2 || located[1] != mod.ID || tester.HasText("Library mods") {
		t.Fatalf("pointer locate = %v, palette texts = %q", located, tester.Texts())
	}
}

func TestRootRegistryPaletteEditsRegistryQuery(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	if !tester.HasText("Registry query") || !tester.HasText("Search Forge mods & addons…") {
		t.Fatalf("Registry palette omitted its query context: %q", tester.Texts())
	}
	tester.Type("My query")
	tester.Frame()
	if installedRegistryState.Query != "My query" {
		t.Fatalf("palette query did not update Registry field: %q", installedRegistryState.Query)
	}
}

func TestRootPaletteDoesNotOpenDuringComposition(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Compose("に", 1)
	tester.Key(0, ui.KeyK)
	tester.Frame()
	if tester.HasText("Library mods") {
		t.Fatalf("composition key opened palette: %q", tester.Texts())
	}
}

func TestRootLibraryActionsReachHostCallbacks(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	backend := uiapp.NewDesktopBackend(fixture.App, bus)
	var imported, managed bool
	uiapp.RegisterRootScreens(func(b uiapp.Backend, _ *uiapp.EventBus, manage func()) uiapp.RootScreens {
		state := screens.NewLibraryState()
		return uiapp.RootScreens{
			Library: func(c *ui.Context, theme uiapp.Theme) {
				screens.LibraryViewWithActions(c, b, theme, state, func() { managed = true; manage() }, func() { imported = true }, nil)
			},
		}
	})
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	for _, action := range []string{"Manage Library", "Sync"} {
		if got := countText(tester.Texts(), action); got != 1 {
			t.Fatalf("%q actions = %d, want one: %q", action, got, tester.Texts())
		}
	}
	if !tester.HasText("Import archives") || !tester.HasText("Select archives") {
		t.Fatalf("active empty library is missing header and import-card actions: %q", tester.Texts())
	}
	if err := tester.Click("Import archives"); err != nil {
		t.Fatal(err)
	}
	if !imported {
		t.Fatal("Library import entry did not call the host callback")
	}
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatal(err)
	}
	if !managed {
		t.Fatal("Library manage entry did not call the host callback")
	}
}

func TestRootManageLibraryOpensOneDialogAndCreateForm(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Add library"); err != nil {
		t.Fatal(err)
	}
	if got := countText(tester.Texts(), "Create library"); got != 1 {
		t.Fatalf("create forms = %d, want one: %q", got, tester.Texts())
	}
	if got := countText(tester.Texts(), "Close manage library"); got != 1 {
		t.Fatalf("manage dialogs = %d, want one: %q", got, tester.Texts())
	}
	if _, ok := tester.Find("manage-library.scroll"); !ok {
		t.Fatal("Manage Library dialog is missing its scroll view")
	}
	const narrowWidth = 560
	tester.SetSize(narrowWidth, 600)
	dialog, ok := tester.Find("manage-library.dialog")
	if !ok || dialog.W == 0 || dialog.X < 0 || dialog.X+dialog.W > narrowWidth {
		t.Fatalf("Manage Library dialog extends outside the resized window: %+v, present=%t", dialog, ok)
	}
	for _, name := range []string{"Browse game path", "Create library"} {
		button, ok := tester.AccessByRole(ui.RoleButton, name)
		if !ok || button.Bounds.W < 100 || button.Bounds.X+button.Bounds.W > narrowWidth {
			t.Errorf("%s button must fit in the resized window: bounds=%+v present=%t", name, button.Bounds, ok)
		}
	}
	closeButton, hasClose := tester.AccessByRole(ui.RoleButton, "Close manage library")
	box := closeButton.Bounds
	if !hasClose || box.W != 32 || box.H != 32 ||
		box.X < dialog.X || box.Y < dialog.Y || box.X+box.W > dialog.X+dialog.W || box.Y+box.H > dialog.Y+dialog.H {
		t.Fatalf("close target = %+v present=%t; want 32x32 inside the resized dialog", box, hasClose)
	}
	right := dialog.X + dialog.W - (box.X + box.W/2)
	top := box.Y + box.H/2 - dialog.Y
	if right < 23 || right > 25 || top < 21 || top > 23 {
		t.Errorf("close center inset = right %v, top %v; want about right 24, top 22", right, top)
	}
	if err := tester.Click("Close manage library"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if _, stillOpen := tester.Find("manage-library.dialog"); stillOpen {
		t.Fatal("close button did not dismiss the resized dialog")
	}
}

func countText(texts []string, want string) int {
	count := 0
	for _, text := range texts {
		if text == want {
			count++
		}
	}
	return count
}

type blockingBackend struct {
	uiapp.Backend
	entered chan struct{}
	release chan struct{}
}

func (b *blockingBackend) GetSettings() (config.AppSettings, error) {
	close(b.entered)
	<-b.release
	return config.DefaultSettings(), nil
}
func (b *blockingBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	return &models.LibraryWorkspace{}, nil
}
func (b *blockingBackend) ApplyWindowEffect(*bool) error { return nil }

func TestRootFirstFrameDoesNotBlockOnBackend(t *testing.T) {
	uiapp.RegisterRootScreens(nil)
	backend := &blockingBackend{entered: make(chan struct{}), release: make(chan struct{})}
	bus := uiapp.NewEventBus()
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 800, 600)
	if !tester.HasText("Connecting…") {
		t.Fatalf("first frame was not a loading state: %q", tester.Texts())
	}
	select {
	case <-backend.entered:
	case <-time.After(time.Second):
		t.Fatal("background initialization did not start")
	}
	close(backend.release)
}

func TestRootBoundsBrowserStartupThroughSettings(t *testing.T) {
	backend := &blockingBackend{entered: make(chan struct{}), release: make(chan struct{})}
	uiapp.RegisterRootScreens(nil)
	tester := ui.NewTester(uiapp.NewRootView(backend, nil), 800, 600)
	select {
	case <-backend.entered:
	case <-time.After(time.Second):
		t.Fatal("settings request did not start")
	}
	deadline := time.Now().Add(17 * time.Second)
	for !tester.HasText("Could not connect: browser startup timed out") && time.Now().Before(deadline) {
		tester.Frame()
		runtime.Gosched()
	}
	close(backend.release)
	if !tester.HasText("Could not connect: browser startup timed out") {
		t.Fatalf("stalled settings request did not time out startup: %q", tester.Texts())
	}
}

type startupWaitBackend struct {
	uiapp.Backend
	started chan struct{}
	release chan struct{}
}

type startupFailureBackend struct {
	uiapp.Backend
	started chan struct{}
}

func (b *startupFailureBackend) WaitForStartupCheckpoint() error {
	close(b.started)
	return errors.New("checkpoint unavailable")
}

func TestRootSurfacesBrowserInitializationFailure(t *testing.T) {
	fixture := testkit.NewFixture(t)
	uiapp.RegisterRootScreens(nil)
	backend := &startupFailureBackend{Backend: uiapp.NewDesktopBackend(fixture.App, nil), started: make(chan struct{})}
	tester := ui.NewTester(uiapp.NewRootView(backend, nil), 800, 600)
	select {
	case <-backend.started:
	case <-time.After(time.Second):
		t.Fatal("browser startup checkpoint was not requested")
	}
	deadline := time.Now().Add(time.Second)
	for !tester.HasText("Could not connect: checkpoint unavailable") && time.Now().Before(deadline) {
		tester.Frame()
		runtime.Gosched()
	}
	if !tester.HasText("Could not connect: checkpoint unavailable") {
		t.Fatalf("initialization failure was not rendered: %q", tester.Texts())
	}
}

func (b *startupWaitBackend) WaitForStartupCheckpoint() error {
	close(b.started)
	<-b.release
	return nil
}

func TestRootWaitsForBrowserStartupCheckpointWithoutLeavingConnecting(t *testing.T) {
	fixture := testkit.NewFixture(t)
	uiapp.RegisterRootScreens(nil)
	backend := &startupWaitBackend{Backend: uiapp.NewDesktopBackend(fixture.App, uiapp.NewEventBus()), started: make(chan struct{}), release: make(chan struct{})}
	tester := ui.NewTester(uiapp.NewRootView(backend, uiapp.NewEventBus()), 800, 600)
	select {
	case <-backend.started:
	case <-time.After(time.Second):
		t.Fatal("startup checkpoint wait did not start")
	}
	for range 10 {
		tester.Frame()
		runtime.Gosched()
	}
	if !tester.HasText("Connecting…") {
		t.Fatalf("root left Connecting before checkpoint completed: %q", tester.Texts())
	}
	close(backend.release)
	waitForRoot(t, tester)
}

type stalledAppearanceBackend struct {
	uiapp.Backend
	entered chan struct{}
	release chan struct{}
}

func (b *stalledAppearanceBackend) ApplyWindowEffect(*bool) error {
	close(b.entered)
	<-b.release
	return nil
}

func TestRootBoundsBrowserStartupThroughAppearance(t *testing.T) {
	fixture := testkit.NewFixture(t)
	uiapp.RegisterRootScreens(nil)
	backend := &stalledAppearanceBackend{
		Backend: uiapp.NewDesktopBackend(fixture.App, uiapp.NewEventBus()),
		entered: make(chan struct{}), release: make(chan struct{}),
	}
	tester := ui.NewTester(uiapp.NewRootView(backend, nil), 800, 600)
	select {
	case <-backend.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("startup appearance request did not start")
	}
	deadline := time.Now().Add(17 * time.Second)
	for !tester.HasText("Could not connect: browser startup timed out") && time.Now().Before(deadline) {
		tester.Frame()
		runtime.Gosched()
	}
	close(backend.release)
	if !tester.HasText("Could not connect: browser startup timed out") {
		t.Fatalf("stalled appearance did not time out the whole startup: %q", tester.Texts())
	}
}

type dropAttemptBackend struct {
	uiapp.Backend
	installs int
}

func (b *dropAttemptBackend) InstallModArchives(models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	b.installs++
	return &models.OperationAccepted{Accepted: true, ExecutionID: "drop-execution"}, nil
}

func TestDesktopArchiveDropUsesSessionAdmission(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	backend := &dropAttemptBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus)}
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, _ func()) uiapp.RootScreens {
		return uiapp.RootScreens{
			Library: func(c *ui.Context, _ uiapp.Theme) { ui.Text(c, "Library") },
			HandleFileDrop: func(paths []string) error {
				workspace, err := b.GetLibraryWorkspace()
				if err != nil || workspace.ActiveLibraryID == nil {
					return fmt.Errorf("active library unavailable: %w", err)
				}
				return screens.InstallArchivesWithAdmission(bus.SessionState(), b, models.InstallModArchivesInput{
					TaskID: "desktop-drop", LibraryID: *workspace.ActiveLibraryID, ArchivePaths: paths,
				})
			},
		}
	})
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	state := bus.SessionState()
	if err := uiapp.DispatchDroppedArchives(state, []string{"mod.txt"}); err == nil {
		t.Fatal("unsupported extension was accepted")
	}
	tester.Frame()
	if !tester.HasText("Archive drop rejected: unsupported archive file") {
		t.Fatalf("drop rejection was not shown: %q", tester.Texts())
	}
	generation := state.BeginRecovery()
	if err := uiapp.DispatchDroppedArchives(state, []string{"mod.zip"}); err == nil {
		t.Fatal("drop during recovery was accepted")
	}
	state.ResolveRecovery(generation)
	if backend.installs != 0 {
		t.Fatalf("drop dispatched during recovery: installs=%d", backend.installs)
	}
	attempt, err := state.BeginTask("older-drop", *state.Workspace().ActiveLibraryID, models.TaskOperationInstall)
	if err != nil {
		t.Fatal(err)
	}
	state.MarkTaskAttemptUnknown(attempt.ClientAttemptID)
	if err := uiapp.DispatchDroppedArchives(state, []string{"mod.7z"}); err == nil {
		t.Fatal("drop overlapped an attempt with unknown outcome")
	}
	if backend.installs != 0 {
		t.Fatalf("drop dispatched while prior outcome was unknown: installs=%d", backend.installs)
	}
}

type browserImportBackend struct {
	uiapp.Backend
	installs int
}

func (b *browserImportBackend) UploadArchive(_ context.Context, filename string, archive io.Reader) (string, error) {
	data, err := io.ReadAll(archive)
	if err != nil {
		return "", err
	}
	if filename != "selected.zip" || string(data) != "archive bytes" {
		return "", errors.New("unexpected browser archive upload")
	}
	return "/server/selected.zip", nil
}

func (b *browserImportBackend) InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	b.installs++
	if len(input.ArchivePaths) != 1 || input.ArchivePaths[0] != "/server/selected.zip" || input.ClientAttemptID == "" {
		return nil, errors.New("browser archive was not admitted through the session")
	}
	if b.installs == 1 {
		return nil, errors.New("simulated install failure")
	}
	return &models.OperationAccepted{Accepted: true, ServerEpoch: "test-epoch", ClientAttemptID: input.ClientAttemptID}, nil
}

func TestBrowserRootArchiveImportCanReselectAfterFailedInstall(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	backend := &browserImportBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus)}
	var selectedBackend uiapp.Backend
	var selectionCount int
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, _ func()) uiapp.RootScreens {
		center, centerErr := screens.NewTaskCenter(bus, nil, b)
		selectedBackend = b
		return uiapp.RootScreens{Library: func(c *ui.Context, theme uiapp.Theme) {
			screens.LibraryViewWithActions(c, b, theme, screens.NewLibraryState(), nil, func() {
				selectionCount++
				uploader, ok := b.(uiapp.ArchiveUploader)
				if !ok {
					t.Error("root screen backend does not expose archive upload")
					return
				}
				path, err := uploader.UploadArchive(context.Background(), "selected.zip", bytes.NewBufferString("archive bytes"))
				if err != nil {
					t.Errorf("upload archive: %v", err)
					return
				}
				workspace, err := b.GetLibraryWorkspace()
				if err != nil || workspace.ActiveLibraryID == nil {
					t.Errorf("active library not available: workspace=%+v err=%v", workspace, err)
					return
				}
				taskID := fmt.Sprintf("browser-import-%d", selectionCount)
				attempt, err := b.(interface{ SessionState() *uiapp.SessionState }).SessionState().BeginTask(taskID, *workspace.ActiveLibraryID, models.TaskOperationInstall)
				if err != nil {
					t.Errorf("admit browser archive install: %v", err)
					return
				}
				_, err = b.InstallModArchives(models.InstallModArchivesInput{TaskID: taskID, LibraryID: *workspace.ActiveLibraryID, ClientAttemptID: attempt.ClientAttemptID, ArchivePaths: []string{path}})
				_ = err // Unknown outcomes are retained by the session wrapper.
			}, nil)
		}, TaskCenter: func(c *ui.Context) {
			if centerErr != nil {
				ui.Text(c, centerErr.Error())
				return
			}
			center.View(c)
		}}
	})
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	if _, ok := selectedBackend.(uiapp.ArchiveUploader); !ok {
		t.Fatal("root passed a backend without browser upload capability to screen factory")
	}
	if err := tester.Click("Import archives"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Tasks"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Upload · Library: game") || !tester.HasText("Outcome unknown") {
		t.Fatalf("ambiguous browser install was not immediately visible as unknown: %q", tester.Texts())
	}
	if err := tester.Click("Close task center"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Import archives"); err != nil {
		t.Fatal(err)
	}
	if selectionCount != 2 || backend.installs != 1 {
		t.Fatalf("archive import duplicate was not blocked: selections=%d installs=%d", selectionCount, backend.installs)
	}
}

func waitForRoot(t *testing.T, tester *ui.Tester) {
	t.Helper()
	for range 1000 {
		if tester.HasText("Library") {
			return
		}
		tester.Frame()
		runtime.Gosched()
	}
	t.Fatalf("root did not finish initialization: %q", tester.Texts())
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

func TestRootPaletteKeyboardAndClickTarget(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyK)
	if !tester.Focused("Library mods") {
		t.Fatalf("palette did not focus its search field: %q", tester.Texts())
	}
	tester.Type("Registry")
	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Registry") {
		t.Fatalf("palette item did not navigate: %q", tester.Texts())
	}
}

func TestRootPaletteArrowSelectionAndComposition(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Compose("に", 1)
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Key(0, ui.KeyEscape)
	if !tester.HasText("Library mods") {
		t.Fatal("composition keys closed or activated palette")
	}
	tester.Compose("", 0)
	tester.Type("Registry")
	tester.Key(0, ui.KeyEnter)
	if !tester.HasText("Registry query") && !tester.HasText("Search Forge mods & addons…") {
		t.Fatalf("arrow and Enter did not navigate to Registry: %q", tester.Texts())
	}
}

func TestRootPalettePointerReopensExistingQuery(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("Settings")
	tester.Key(0, ui.KeyEscape)
	if err := tester.Click("shell.search-trigger"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Library mods") || !tester.HasText("Settings") || tester.HasText("Task Center") {
		t.Fatalf("pointer reopen lost the existing query: %q", tester.Texts())
	}
}
