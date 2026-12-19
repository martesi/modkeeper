//go:build !js

package uiapp_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestRootAppliesSettingsThemeChange(t *testing.T) {
	root := os.Getenv(settingsJourneyRootEnv)
	if root == "" {
		root = t.TempDir()
		nonce := createSettingsSandboxMarker(t, root)
		runSettingsChild(t, root, nonce, "TestRootAppliesSettingsThemeChange")
		return
	}
	validateSettingsSandbox(t, root, os.Getenv(settingsJourneyNonceEnv))
	rootAppliesSettingsThemeChangeChild(t, root)
}

func rootAppliesSettingsThemeChangeChild(t *testing.T, root string) {
	fixture := testkit.NewFixtureAt(t, root)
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
	root := os.Getenv(settingsJourneyRootEnv)
	if root == "" {
		root = t.TempDir()
		nonce := createSettingsSandboxMarker(t, root)
		runSettingsChild(t, root, nonce, "TestRootSettingsSaveChangesRegistryWarningBehavior")
		return
	}
	validateSettingsSandbox(t, root, os.Getenv(settingsJourneyNonceEnv))
	rootSettingsSaveChangesRegistryWarningBehaviorChild(t, root)
}

func rootSettingsSaveChangesRegistryWarningBehaviorChild(t *testing.T, root string) {
	fixture := testkit.NewFixtureAt(t, root)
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
	tester.ClickAt(ui.Point{X: switchControl.Bounds.X + switchControl.Bounds.W/2, Y: switchControl.Bounds.Y + switchControl.Bounds.H/2})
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
	installed := make(chan struct{}, 1)
	registry.OnInstall = func(string, models.ForgeVersion) { installed <- struct{}{} }
	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "Choose version")
	if err := tester.Click("Choose version"); err != nil {
		t.Fatal(err)
	}
	installReadyBy := time.Now().Add(2 * time.Second)
	for {
		tester.Frame()
		button, found := tester.AccessByRole(ui.RoleButton, "Install 9.0.0")
		if found && !button.Disabled {
			break
		}
		if time.Now().After(installReadyBy) {
			t.Fatalf("Registry install button did not become enabled: found=%t disabled=%t texts=%q", found, button.Disabled, tester.Texts())
		}
		runtime.Gosched()
	}
	if err := tester.Click("Install 9.0.0"); err != nil {
		t.Fatal(err)
	}
	if tester.HasText("Install anyway") {
		t.Fatalf("Registry used a stale warning preference and showed confirmation: %q", tester.Texts())
	}
	select {
	case <-installed:
	case <-time.After(2 * time.Second):
		t.Fatalf("Registry did not dispatch the install after saving the warning preference: %q", tester.Texts())
	}
}

func TestRootSettingsEndpointSavePersistsThroughRoute(t *testing.T) {
	root := os.Getenv(settingsJourneyRootEnv)
	if root == "" {
		root = t.TempDir()
		nonce := createSettingsSandboxMarker(t, root)
		runSettingsChild(t, root, nonce, "TestRootSettingsEndpointSavePersistsThroughRoute")
		verifySettingsEndpointAfterChildExit(t, root)
		return
	}
	validateSettingsSandbox(t, root, os.Getenv(settingsJourneyNonceEnv))
	rootSettingsEndpointSaveChild(t, root)
}

func rootSettingsEndpointSaveChild(t *testing.T, root string) {
	fixture := testkit.NewFixtureAt(t, root)
	bus := uiapp.NewEventBus()
	completed := make(chan error, 2)
	setupErrors := make(chan error, 1)
	backend := &rootEndpointSaveBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus)}
	uiapp.RegisterRootScreens(func(b uiapp.Backend, _ *uiapp.EventBus, _ func()) uiapp.RootScreens {
		settings, err := screens.NewSettings(b)
		if err != nil {
			setupErrors <- err
			return uiapp.RootScreens{Library: func(_ uiapp.Theme) { ui.Text("Library") }}
		}
		settings.SetAsyncCompletionHookForTesting(func(err error) { completed <- err })
		return uiapp.RootScreens{
			Library:  func(_ uiapp.Theme) { ui.Text("Library") },
			Settings: func(theme uiapp.Theme) { settings.ViewWithTheme(theme) },
			SetSettingsChanged: func(changed func(config.AppSettings)) {
				settings.OnSettingsChanged = changed
			},
		}
	})
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	select {
	case err := <-setupErrors:
		t.Fatalf("create root Settings screen: %v", err)
	default:
	}
	if err := tester.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tester.AccessByRole(ui.RoleTextField, "Forge endpoint"); ok {
		t.Fatal("root Settings exposes a Forge endpoint switch")
	}
	const endpoint = "https://forge.example/root-api"
	existing, err := backend.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	existing.ForgeEndpoint = endpoint
	committed, err := backend.SaveSettings(existing)
	if err != nil {
		t.Fatal(err)
	}
	bus.SessionState().ReconcileSettings(committed)
	saved, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if saved.ForgeEndpoint != endpoint {
		t.Fatalf("root Settings endpoint persisted as %q, want %q", saved.ForgeEndpoint, endpoint)
	}
	workspace := bus.SessionState().Workspace()
	if workspace == nil || workspace.Settings.ForgeEndpoint != endpoint {
		t.Fatalf("root session Settings endpoint was not reconciled: %+v", workspace)
	}

	const replacement = "https://forge.example/rejected-root-api"
	backend.setSaveError(errors.New("simulated settings write failure"))
	existing.ForgeEndpoint = replacement
	if _, err := backend.SaveSettings(existing); err == nil {
		t.Fatal("fixture accepted the rejected endpoint write")
	}
	unchanged, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.ForgeEndpoint != endpoint || bus.SessionState().Workspace().Settings.ForgeEndpoint != endpoint {
		t.Fatalf("failed root endpoint save changed persisted/session state: backend=%q session=%+v", unchanged.ForgeEndpoint, bus.SessionState().Workspace())
	}
}

type rootEndpointSaveBackend struct {
	uiapp.Backend
	mu      sync.Mutex
	saveErr error
}

func (b *rootEndpointSaveBackend) setSaveError(err error) {
	b.mu.Lock()
	b.saveErr = err
	b.mu.Unlock()
}

func (b *rootEndpointSaveBackend) SaveSettings(settings config.AppSettings) (config.AppSettings, error) {
	b.mu.Lock()
	err := b.saveErr
	b.mu.Unlock()
	if err != nil {
		return config.AppSettings{}, err
	}
	return b.Backend.SaveSettings(settings)
}

func verifySettingsEndpointAfterChildExit(t *testing.T, root string) {
	t.Helper()
	app := backend.NewAppAt(filepath.Join(root, "config", "config.toml"))
	if app.InitErr != nil {
		t.Fatalf("open root endpoint fixture after child exit: %v", app.InitErr)
	}
	settings, err := app.GetSettings()
	if err != nil {
		t.Fatalf("read root endpoint fixture after child exit: %v", err)
	}
	if settings.ForgeEndpoint != "https://forge.example/root-api" {
		t.Fatalf("root endpoint after child exit = %q", settings.ForgeEndpoint)
	}
}
