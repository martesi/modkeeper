//go:build e2e && !server

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	registryWarningPreferenceRootEnv  = "MODKEEPER_E2E_REGISTRY_WARNING_PREFERENCE_ROOT"
	registryWarningPreferenceNonceEnv = "MODKEEPER_E2E_REGISTRY_WARNING_PREFERENCE_NONCE"
	registryWarningPreferenceQuery    = "registry warning preference local fixture 942"
	registryWarningPreferenceTaskID   = "registry-942-94201"
	registryWarningPreferenceVersion  = "9.1.0"
)

func TestHeadlessProductionDesktopRootRegistrySettingsWarningPreferenceInstallsLocalArchive(t *testing.T) {
	root := os.Getenv(registryWarningPreferenceRootEnv)
	failureMode := os.Getenv(registryWarningPreferenceFailureModeEnv)
	if failureMode != "" && failureMode != registryWarningPreferenceFailSecondRoot {
		t.Fatalf("unknown Registry warning-preference failure mode %q", failureMode)
	}
	if root == "" {
		root, nonce := newRegistryWarningPreferenceParentSandbox(t)
		defer func() {
			if err := verifyRegistryWarningPreferenceSentinel(root); err != nil {
				t.Errorf("parent sentinel after bounded child exit: %v", err)
			}
		}()
		runRegistryWarningPreferenceChild(t, root, nonce)
		return
	}
	if err := validateRegistryWarningPreferenceChild(root, os.Getenv(registryWarningPreferenceNonceEnv)); err != nil {
		t.Fatal(err)
	}
	registryWarningPreferenceJourneyChild(t, root, failureMode)
}

func registryWarningPreferenceJourneyChild(t *testing.T, root, failureMode string) {
	t.Helper()
	if err := validateRegistryWarningPreferenceIsolationEnvironment(root); err != nil {
		t.Fatalf("Registry preference environment isolation: %v", err)
	}
	fixtureRoot := filepath.Join(root, "fixture")
	if err := preflightHiddenSelectionFixture(root, fixtureRoot); err != nil {
		t.Fatalf("fixture path/symlink preflight before backend setup: %v", err)
	}
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	configPath := filepath.Join(fixtureRoot, "config", "config.toml")
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"), filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"), filepath.Join(gameRoot, "BepInEx", "plugins"), libraryRoot, configPath); err != nil {
		t.Fatalf("predicted app/library install and recovery paths before backend writes: %v", err)
	}
	if err := preflightRegistryWarningPreferenceIsolation(root); err != nil {
		t.Fatalf("Registry preference isolation preflight: %v", err)
	}
	if err := os.Mkdir(filepath.Join(root, "tmp"), 0700); err != nil {
		t.Fatalf("create child-owned temporary directory: %v", err)
	}
	desktopTaskStateDir = filepath.Join(root, "task-state")
	bus := uiapp.NewEventBus()
	var appBackend uiapp.Backend
	var forgeServer *httptest.Server
	rootLifecycle := newRegistryWarningPreferenceRootLifecycle(failureMode)
	if failureMode != "" {
		t.Cleanup(func() {
			if err := os.WriteFile(filepath.Join(root, registryWarningPreferenceCleanupMarker), []byte("fixture cleanup completed"), 0600); err != nil {
				t.Errorf("record fixture cleanup after controlled second-root failure: %v", err)
			}
		})
	}
	fixture := testkit.NewEmptyFixtureAtWithAppSetup(t, fixtureRoot, func(fixture *testkit.Fixture) func() {
		appBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return bus.Observe(func(event uiapp.Event) {
			testkit.RecordBusEvent(fixture.Events, event.Kind, event.Sequence, event.Data, func(err error) {
				t.Errorf("record production Registry install event: %v", err)
			})
		})
	})
	// The parent bounds this child process to 90 seconds. Keep cleanup ordered
	// inside that bound: both roots and Settings saves, backend startup, Registry
	// submissions, admitted library tasks, then the Forge listener. A missing
	// readiness/completion proof exits before fixture cleanup; the parent reaps
	// the bounded child.
	// Register after fixture construction so this cleanup runs before the
	// fixture's own app-task cleanup (testing.T runs cleanups in reverse order).
	rootLifecycle.RegisterRootScreens()
	t.Cleanup(func() { uiapp.RegisterRootScreens(desktopRootScreens) })
	t.Cleanup(func() {
		phase := "root-readiness"
		defer func() {
			if recovered := recover(); recovered != nil {
				exitRegistryWarningPreferenceChildBeforeFixtureCleanup(phase, fmt.Errorf("panic while draining child work: %v", recovered))
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := drainRegistryWarningPreferenceLifecycle(
			func() error {
				if err := rootLifecycle.WaitForRootReadiness(); err != nil {
					return err
				}
				phase = "settings"
				if err := rootLifecycle.WaitForSettingsSaves(ctx); err != nil {
					return err
				}
				phase = "backend-startup"
				if err := waitForRegistryWarningPreferenceBackendStartup(ctx, fixture.App); err != nil {
					return err
				}
				phase = "registry"
				return rootLifecycle.WaitForRegistryWork(ctx)
			},
			func() {
				phase = "backend-tasks"
				if err := waitForRegistryWarningPreferenceBackendTasks(ctx, fixture.App); err != nil {
					exitRegistryWarningPreferenceChildBeforeFixtureCleanup(phase, err)
				}
			},
			func() {
				phase = "forge-fixture"
				if forgeServer != nil {
					forgeServer.Close()
				}
			},
		)
		if err != nil {
			exitRegistryWarningPreferenceChildBeforeFixtureCleanup(phase, err)
		}
	})
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 || len(workspace.ModsByLibraryID) != 0 {
		t.Fatalf("fresh child backend workspace = %+v; want no registered or active library", workspace)
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual app/library install and recovery paths after empty backend startup: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(libraryRoot); err != nil {
		t.Fatalf("actual library root must remain fresh before CreateLibrary: %v", err)
	}
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatalf("create disposable child-owned library: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 || len(workspace.ModsByLibraryID[*workspace.ActiveLibraryID]) != 0 {
		t.Fatalf("fresh fixture workspace after library creation = %+v; want one empty active library", workspace)
	}
	const fixtureSPTVersion = "4.0.11"
	actualSPTVersion := ""
	for _, library := range workspace.Libraries {
		if library.Summary != nil && library.Summary.ID == *workspace.ActiveLibraryID && library.Summary.SPTVersion != nil {
			actualSPTVersion = *library.Summary.SPTVersion
		}
	}
	if actualSPTVersion != fixtureSPTVersion {
		t.Fatalf("fixture active SPT version = %q, want %q", actualSPTVersion, fixtureSPTVersion)
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual app/library install and recovery paths after CreateLibrary: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)

	archivePath := filepath.Join(fixtureRoot, "registry-warning-preference.zip")
	if err := requireHiddenSelectionPathWithin(root, archivePath); err != nil {
		t.Fatalf("disposable archive path isolation: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(archivePath); err != nil {
		t.Fatalf("disposable archive path must be fresh: %v", err)
	}
	archivePath = fixture.WriteArchive("registry-warning-preference", "payload.txt")
	archive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("read valid disposable Forge archive %q: %v", archivePath, err)
	}

	var requestMu sync.Mutex
	var requests []registryWarningPreferenceRequest
	archiveRequested := make(chan struct{}, 1)
	archiveRequests := 0
	forgeServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestMu.Lock()
		requests = append(requests, registryWarningPreferenceRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery})
		if r.URL.Path == "/archive.zip" {
			archiveRequests++
		}
		requestMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mods":
			if r.URL.Query().Get("filter[spt_version]") != fixtureSPTVersion {
				http.Error(w, "fixture requires production SPT filter", http.StatusBadRequest)
				return
			}
			if r.URL.Query().Get("query") != registryWarningPreferenceQuery {
				_, _ = fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"data":[{"id":942,"guid":"warning-preference-guid","name":"Warning Preference Fixture","slug":"warning-preference-fixture"}],"meta":{"current_page":1,"last_page":1}}`)
		case "/addons":
			_, _ = fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/mod/942":
			_, _ = fmt.Fprint(w, `{"data":{"id":942,"guid":"warning-preference-guid","name":"Warning Preference Fixture","slug":"warning-preference-fixture","description":"Local Forge warning-preference install journey"}}`)
		case "/mod/942/versions":
			if r.URL.Query().Get("filter[spt_version]") != fixtureSPTVersion {
				http.Error(w, "fixture requires production SPT version filter", http.StatusBadRequest)
				return
			}
			// This local adversarial response violates the requested SPT filter.
			_, _ = fmt.Fprintf(w, `{"data":[{"id":94201,"version":%q,"link":%q,"content_length":%d,"spt_version_constraint":">=9.0.0"}],"meta":{"current_page":1,"last_page":1}}`, registryWarningPreferenceVersion, "http://"+r.Host+"/archive.zip", len(archive))
		case "/archive.zip":
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="registry-warning-preference.zip"`)
			select {
			case archiveRequested <- struct{}{}:
			default:
			}
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))

	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = forgeServer.URL
	settings.WarnIncompatibleForgeInstall = true
	initialSettings, err := fixture.App.SaveSettings(settings)
	if err != nil {
		t.Fatalf("configure local Forge endpoint and enabled warning preference: %v", err)
	}
	if !initialSettings.WarnIncompatibleForgeInstall {
		t.Fatal("fixture did not start with incompatible-version warnings enabled")
	}
	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 10*time.Second)
	if err := waitForRegistryWarningPreferenceBackendStartup(startupCtx, fixture.App); err != nil {
		cancelStartup()
		t.Fatalf("wait for real backend startup: %v", err)
	}
	cancelStartup()

	firstRoot := rootLifecycle.BeginRoot()
	tester := ui.NewTester(RootView(appBackend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	rootLifecycle.MarkRootReady(firstRoot)
	if err := tester.Click("Settings"); err != nil {
		t.Fatalf("open production Settings route: %v; UI=%q", err, tester.Texts())
	}
	warningSwitch, ok := tester.AccessByRole(ui.RoleSwitch, "Warn before installing incompatible Forge versions")
	if !ok || !warningSwitch.Checked {
		t.Fatalf("Settings route warning preference = %+v, found=%t; want enabled", warningSwitch, ok)
	}
	rootLifecycle.MarkSettingsSaveStarted(firstRoot)
	tester.ClickAt(ui.Point{X: warningSwitch.Bounds.X + warningSwitch.Bounds.W/2, Y: warningSwitch.Bounds.Y + warningSwitch.Bounds.H/2})
	saveCtx, cancelSave := context.WithTimeout(context.Background(), 10*time.Second)
	if err := rootLifecycle.WaitForSettingsSaves(saveCtx); err != nil {
		cancelSave()
		t.Fatalf("save warning preference through production Settings route: %v", err)
	}
	cancelSave()
	savedSettings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if savedSettings.WarnIncompatibleForgeInstall {
		t.Fatal("production Settings route persisted the incompatible Forge warning as enabled")
	}
	if sessionWorkspace := bus.SessionState().Workspace(); sessionWorkspace == nil || sessionWorkspace.Settings.WarnIncompatibleForgeInstall {
		t.Fatalf("root session did not reconcile the disabled warning preference: %+v", sessionWorkspace)
	}
	if !waitForDesktopRootSwitch(t, tester, "Warn before installing incompatible Forge versions", false) {
		t.Fatal("production Settings did not render the saved warning preference as disabled")
	}
	firstRegistryState := rootLifecycle.RegistryState(firstRoot)
	if firstRegistryState == nil {
		t.Fatal("first production desktop root did not expose its Registry state")
	}
	firstRegistryCtx, cancelFirstRegistry := context.WithTimeout(context.Background(), 10*time.Second)
	if err := firstRegistryState.WaitForAsyncWorkForTesting(firstRegistryCtx); err != nil {
		cancelFirstRegistry()
		t.Fatalf("drain first production Registry root before reopening the backend: %v", err)
	}
	cancelFirstRegistry()
	backendCtx, cancelBackend := context.WithTimeout(context.Background(), 10*time.Second)
	if err := waitForRegistryWarningPreferenceBackendTasks(backendCtx, fixture.App); err != nil {
		cancelBackend()
		t.Fatalf("drain first real backend before reopening the persisted config: %v", err)
	}
	cancelBackend()

	// Drain the first real backend app, then open a second desktop root with a
	// fresh event bus over the same persisted config while the local Forge
	// fixture remains available.
	bus = uiapp.NewEventBus()
	fixture.Reload()
	if fixture.ConfigPath != configPath || fixture.App.ConfigPath != configPath {
		t.Fatalf("reopened backend config path = %q (fixture path %q), want original disposable config %q", fixture.App.ConfigPath, fixture.ConfigPath, configPath)
	}
	startupCtx, cancelStartup = context.WithTimeout(context.Background(), 10*time.Second)
	if err := waitForRegistryWarningPreferenceBackendStartup(startupCtx, fixture.App); err != nil {
		cancelStartup()
		t.Fatalf("wait for reloaded real backend startup: %v", err)
	}
	cancelStartup()
	secondRoot := rootLifecycle.BeginRoot()
	tester = ui.NewTester(RootView(appBackend, bus), 1200, 800)
	if failureMode == registryWarningPreferenceFailSecondRoot {
		factoryCtx, cancelFactory := context.WithTimeout(context.Background(), 5*time.Second)
		if err := rootLifecycle.WaitForSecondRootFactory(factoryCtx); err != nil {
			cancelFactory()
			t.Fatalf("controlled second root factory did not publish Registry state: %v", err)
		}
		cancelFactory()
		if rootLifecycle.RegistryState(secondRoot) == nil {
			t.Fatal("controlled second root factory returned before publishing Registry state")
		}
		if _, err := fmt.Fprintln(os.Stderr, "registry-warning-preference phase=first-root-real-save-completed-second-root-initialization-pending"); err != nil {
			t.Fatal(err)
		}
		t.Fatal("controlled failure before observing the second production root readiness")
	}
	waitForDesktopRootWorkspace(t, tester, bus)
	rootLifecycle.MarkRootReady(secondRoot)
	if err := tester.Click("Settings"); err != nil {
		t.Fatalf("open Settings in fresh production desktop root: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootSwitch(t, tester, "Warn before installing incompatible Forge versions", false) {
		t.Fatalf("fresh production Settings did not reopen with the warning preference disabled: UI=%q", tester.Texts())
	}
	reopenedWarningSwitch, ok := tester.AccessByRole(ui.RoleSwitch, "Warn before installing incompatible Forge versions")
	if !ok || reopenedWarningSwitch.Checked {
		t.Fatalf("reopened production Settings warning preference = %+v, found=%t; want disabled", reopenedWarningSwitch, ok)
	}
	if sessionWorkspace := bus.SessionState().Workspace(); sessionWorkspace == nil || sessionWorkspace.Settings.WarnIncompatibleForgeInstall {
		t.Fatalf("fresh desktop root session did not load the persisted disabled warning preference: %+v", sessionWorkspace)
	}

	if err := tester.Click("Registry"); err != nil {
		t.Fatalf("open production Registry route: %v; UI=%q", err, tester.Texts())
	}
	if err := tester.Click("Search Forge"); err != nil {
		t.Fatalf("focus Registry search: %v; UI=%q", err, tester.Texts())
	}
	tester.Type(registryWarningPreferenceQuery)
	if !waitForDesktopRootText(t, tester, "Warning Preference Fixture") {
		t.Fatalf("local Forge search result did not appear: UI=%q requests=%+v", tester.Texts(), registryWarningPreferenceRequests(&requestMu, &requests))
	}
	if err := tester.Click("Warning Preference Fixture"); err != nil {
		t.Fatalf("open local Forge result: %v; UI=%q", err, tester.Texts())
	}
	chooseRegistryVersion(t, tester)
	if !waitForDesktopRootText(t, tester, "Local Forge warning-preference install journey") || !waitForDesktopRootText(t, tester, "Install "+registryWarningPreferenceVersion) {
		t.Fatalf("real Registry details and incompatible version did not load: UI=%q requests=%+v", tester.Texts(), registryWarningPreferenceRequests(&requestMu, &requests))
	}
	if !tester.HasText("SPT >=9.0.0") {
		t.Fatalf("local Forge fixture did not expose its intentionally incompatible constraint: UI=%q", tester.Texts())
	}
	secondRegistryState := rootLifecycle.RegistryState(secondRoot)
	if secondRegistryState == nil {
		t.Fatal("production Registry state was not observed")
	}
	if err := secondRegistryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
		t.Fatalf("drain Registry work before install: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.ModsByLibraryID[*workspace.ActiveLibraryID]) != 0 {
		t.Fatalf("workspace immediately before install is not the expected empty active library: %+v", workspace)
	}
	libraryID := *workspace.ActiveLibraryID
	eventCursor := fixture.Events.Cursor()
	if err := tester.Click("Install " + registryWarningPreferenceVersion); err != nil {
		t.Fatalf("select incompatible version after disabling warning in Settings: %v; UI=%q", err, tester.Texts())
	}
	if tester.HasText("This version may not support your SPT version. Install anyway?") || tester.HasText("Install anyway") {
		t.Fatalf("Registry ignored the disabled Settings preference and showed confirmation: UI=%q", tester.Texts())
	}
	if err := secondRegistryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
		t.Fatalf("drain Registry install submission: %v", err)
	}
	select {
	case <-archiveRequested:
	case <-time.After(10 * time.Second):
		t.Fatalf("real Registry install did not reach the local archive: requests=%+v UI=%q events=%+v", registryWarningPreferenceRequests(&requestMu, &requests), tester.Texts(), fixture.Events.Events()[eventCursor:])
	}
	workspaceEvent := waitForRegistryInstallCompletion(t, tester, fixture, eventCursor, registryWarningPreferenceTaskID, libraryID)
	backendCtx, cancelBackend = context.WithTimeout(context.Background(), 10*time.Second)
	if err := waitForRegistryWarningPreferenceBackendTasks(backendCtx, fixture.App); err != nil {
		cancelBackend()
		t.Fatalf("wait for real Forge install backend work: %v", err)
	}
	cancelBackend()
	if workspaceEvent.Type != models.WorkspaceEventModInstallCompleted {
		t.Fatalf("incompatible Forge install workspace event type = %q, want completion", workspaceEvent.Type)
	}
	failures, ok := workspaceEvent.Failures.([]any)
	if !ok || failures == nil || len(failures) != 0 {
		t.Fatalf("real Forge install failures = %#v; want a present empty array", workspaceEvent.Failures)
	}
	mods := workspaceEvent.Workspace.ModsByLibraryID[libraryID]
	var installed *models.ModSummary
	matchCount := 0
	for i := range mods {
		mod := &mods[i]
		if mod.ForgeID != nil && *mod.ForgeID == 942 && mod.ForgeVersionID != nil && *mod.ForgeVersionID == 94201 {
			matchCount++
			installed = mod
		}
	}
	if matchCount != 1 || installed == nil || installed.InstalledPath == nil || installed.LibraryID != libraryID {
		t.Fatalf("local Forge item/version 942/94201 matched %d installed mods in library %q: %+v", matchCount, libraryID, mods)
	}
	if err := requireHiddenSelectionPathWithin(libraryRoot, *installed.InstalledPath); err != nil {
		t.Fatalf("installed Forge path escaped the disposable library: %v", err)
	}
	payloadPath := filepath.Join(*installed.InstalledPath, "SPT", "user", "mods", "registry-warning-preference", "payload.txt")
	if err := requireHiddenSelectionPathWithin(libraryRoot, payloadPath); err != nil {
		t.Fatalf("installed Forge payload escaped the disposable library: %v", err)
	}
	contents, err := os.ReadFile(payloadPath)
	if err != nil || string(contents) != "test archive" {
		t.Fatalf("installed Forge payload %q = %q, %v", payloadPath, contents, err)
	}
	if installed.ForgeID == nil || *installed.ForgeID != 942 || installed.ForgeVersionID == nil || *installed.ForgeVersionID != 94201 || installed.Version == nil || *installed.Version != registryWarningPreferenceVersion {
		t.Fatalf("installed Forge metadata = %+v; want item 942, version 94201 / %s", installed, registryWarningPreferenceVersion)
	}
	assertRegistryInstallProgress(t, fixture.Events.Events()[eventCursor:], registryWarningPreferenceTaskID, libraryID)
	requestSnapshot := registryWarningPreferenceRequests(&requestMu, &requests)
	requestMu.Lock()
	archiveRequestCount := archiveRequests
	requestMu.Unlock()
	if archiveRequestCount != 1 {
		t.Fatalf("local adversarial Forge fixture received %d archive requests, want exactly one: %+v", archiveRequestCount, requestSnapshot)
	}
	for _, want := range []string{"GET /mods", "GET /addons", "GET /mod/942", "GET /mod/942/versions", "GET /archive.zip"} {
		if !containsString(registryWarningPreferenceRequestPaths(requestSnapshot), want) {
			t.Errorf("local Forge service did not receive %q: %+v", want, requestSnapshot)
		}
	}
}
