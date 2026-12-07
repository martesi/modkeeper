//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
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
	if root == "" {
		root = t.TempDir()
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		markerPath := filepath.Join(root, registryWarningPreferenceMarker)
		if err := os.WriteFile(markerPath, []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(markerPath, 0600); err != nil {
			t.Fatal(err)
		}
		sentinelPath := filepath.Join(root, registryWarningPreferenceSentinelFile)
		if err := os.WriteFile(sentinelPath, []byte(registryWarningPreferenceSentinelContents), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(sentinelPath, 0600); err != nil {
			t.Fatal(err)
		}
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
	registryWarningPreferenceJourneyChild(t, root)
}

func runRegistryWarningPreferenceChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopRootRegistrySettingsWarningPreferenceInstallsLocalArchive$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case registryWarningPreferenceRootEnv, registryWarningPreferenceNonceEnv, "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMPDIR", "TMP", "TEMP":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	for key, value := range registryWarningPreferenceIsolationEnvironment(root) {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	cmd.Env = append(cmd.Env, registryWarningPreferenceRootEnv+"="+root, registryWarningPreferenceNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Registry preference child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root Registry preference child failed: %v\n%s", err, output)
	}
}

type registryWarningPreferenceRequest struct {
	Method string
	Path   string
	Query  string
}

func registryWarningPreferenceJourneyChild(t *testing.T, root string) {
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
	var registryState *screens.RegistryState
	var forgeServer *httptest.Server
	fixture := testkit.NewEmptyFixtureAtWithAppSetup(t, fixtureRoot, func(fixture *testkit.Fixture) func() {
		appBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return bus.Observe(func(event uiapp.Event) {
			testkit.RecordBusEvent(fixture.Events, event.Kind, event.Sequence, event.Data, func(err error) {
				t.Errorf("record production Registry install event: %v", err)
			})
		})
	})
	// The parent bounds this child process to 90 seconds. Keep cleanup ordered
	// inside that bound: Registry submissions first, admitted library tasks
	// second, and the Forge listener last. If either drain blocks, the parent
	// timeout ends the child before the listener is closed under active work.
	// Register after fixture construction so this cleanup runs before the
	// fixture's own app-task cleanup (testing.T runs cleanups in reverse order).
	t.Cleanup(func() {
		err := drainRegistryWarningPreferenceLifecycle(
			func() error {
				if registryState == nil {
					return nil
				}
				return registryState.WaitForAsyncWorkForTesting(context.Background())
			},
			func() {
				if fixture.App != nil && fixture.App.Library != nil {
					fixture.App.Library.Wait()
				}
			},
			func() {
				if forgeServer != nil {
					forgeServer.Close()
				}
			},
		)
		if err != nil {
			t.Errorf("drain Registry submissions before Forge server shutdown: %v", err)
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
	if err := fixture.App.Library.WaitForInitialLoad(); err != nil {
		t.Fatalf("wait for real backend startup: %v", err)
	}

	settingsSaveCompleted := make(chan error, 1)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithHooks(b, eventBus, manage,
			func(state *screens.RegistryState) { registryState = state },
			func(state *screens.Settings) {
				state.SetAsyncCompletionHookForTesting(func(err error) { settingsSaveCompleted <- err })
			}, nil, nil)
	})
	tester := ui.NewTester(RootView(appBackend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	if err := tester.Click("Settings"); err != nil {
		t.Fatalf("open production Settings route: %v; UI=%q", err, tester.Texts())
	}
	warningSwitch, ok := tester.AccessByRole(ui.RoleSwitch, "Warn before installing incompatible Forge versions")
	if !ok {
		t.Fatal("Settings route did not expose the incompatible Forge warning preference")
	}
	tester.ClickAt(warningSwitch.Bounds.X+warningSwitch.Bounds.W/2, warningSwitch.Bounds.Y+warningSwitch.Bounds.H/2)
	select {
	case err := <-settingsSaveCompleted:
		if err != nil {
			t.Fatalf("save warning preference through production Settings route: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("production Settings route did not complete the warning preference save")
	}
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
	if !waitForDesktopRootText(t, tester, "Local Forge warning-preference install journey") || !waitForDesktopRootText(t, tester, "Install "+registryWarningPreferenceVersion) {
		t.Fatalf("real Registry details and incompatible version did not load: UI=%q requests=%+v", tester.Texts(), registryWarningPreferenceRequests(&requestMu, &requests))
	}
	if !tester.HasText("SPT >=9.0.0") {
		t.Fatalf("local Forge fixture did not expose its intentionally incompatible constraint: UI=%q", tester.Texts())
	}
	if registryState == nil {
		t.Fatal("production Registry state was not observed")
	}
	if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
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
	if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
		t.Fatalf("drain Registry install submission: %v", err)
	}
	select {
	case <-archiveRequested:
	case <-time.After(10 * time.Second):
		t.Fatalf("real Registry install did not reach the local archive: requests=%+v UI=%q events=%+v", registryWarningPreferenceRequests(&requestMu, &requests), tester.Texts(), fixture.Events.Events()[eventCursor:])
	}
	workspaceEvent := waitForRegistryInstallCompletion(t, tester, fixture, eventCursor, registryWarningPreferenceTaskID, libraryID)
	fixture.App.Library.Wait()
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
	requestMu.Lock()
	archiveRequestCount := archiveRequests
	requestSnapshot := append([]registryWarningPreferenceRequest(nil), requests...)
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

func drainRegistryWarningPreferenceLifecycle(
	waitRegistrySubmissions func() error,
	waitBackendTasks func(),
	closeForgeServer func(),
) error {
	if waitRegistrySubmissions != nil {
		if err := waitRegistrySubmissions(); err != nil {
			return fmt.Errorf("wait for Registry submissions: %w", err)
		}
	}
	if waitBackendTasks != nil {
		waitBackendTasks()
	}
	if closeForgeServer != nil {
		closeForgeServer()
	}
	return nil
}

func TestRegistryWarningPreferenceCleanupWaitsForBackendTasksBeforeClosingForgeServer(t *testing.T) {
	requestStarted := make(chan struct{})
	releaseResponse := make(chan struct{})
	var releaseOnce sync.Once
	releaseTask := func() { releaseOnce.Do(func() { close(releaseResponse) }) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-task":
			close(requestStarted)
			select {
			case <-releaseResponse:
			case <-r.Context().Done():
				return
			}
			_, _ = fmt.Fprint(w, "finished")
		case "/probe":
			_, _ = fmt.Fprint(w, "still-serving")
		default:
			http.NotFound(w, r)
		}
	}))
	serverClosed := make(chan struct{})
	var closeOnce sync.Once
	closeForgeServer := func() {
		closeOnce.Do(func() {
			server.Close()
			close(serverClosed)
		})
	}
	taskDone := make(chan struct{})
	taskErr := make(chan error, 1)
	taskCtx, taskCancel := context.WithTimeout(context.Background(), 10*time.Second)
	taskRequest, err := http.NewRequestWithContext(taskCtx, http.MethodGet, server.URL+"/backend-task", nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(taskDone)
		response, err := http.DefaultClient.Do(taskRequest)
		if err == nil {
			_, err = io.Copy(io.Discard, response.Body)
			if closeErr := response.Body.Close(); err == nil {
				err = closeErr
			}
		}
		taskErr <- err
	}()
	defer func() {
		releaseTask()
		taskCancel()
		select {
		case <-taskDone:
			closeForgeServer()
		case <-time.After(5 * time.Second):
			t.Error("simulated backend task did not stop within the bounded lifecycle-test cleanup")
		}
	}()
	select {
	case <-requestStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("simulated backend task did not reach the local Forge server")
	}

	registryDrained := false
	taskJoinStarted := make(chan struct{})
	lifecycleDone := make(chan error, 1)
	go func() {
		lifecycleDone <- drainRegistryWarningPreferenceLifecycle(
			func() error {
				registryDrained = true
				return nil
			},
			func() {
				if !registryDrained {
					t.Error("backend task join started before Registry submissions drained")
				}
				close(taskJoinStarted)
				<-taskDone
			},
			closeForgeServer,
		)
	}()
	select {
	case <-taskJoinStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("cleanup did not begin joining the admitted backend task")
	}
	select {
	case <-serverClosed:
		t.Fatal("Forge server closed before the admitted backend task completed")
	default:
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/probe", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("Forge server stopped serving while backend task was draining: %v", err)
	}
	body, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil || closeErr != nil || response.StatusCode != http.StatusOK || string(body) != "still-serving" {
		t.Fatalf("Forge probe while backend task drains = status %d, body %q, read %v, close %v", response.StatusCode, body, readErr, closeErr)
	}

	releaseTask()
	select {
	case err := <-lifecycleDone:
		if err != nil {
			t.Fatalf("ordered Registry/backend/Forge cleanup: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ordered cleanup did not complete after the backend task joined")
	}
	if err := <-taskErr; err != nil {
		t.Fatalf("simulated backend request failed: %v", err)
	}
	select {
	case <-serverClosed:
	default:
		t.Fatal("Forge server remained open after backend task cleanup completed")
	}
}

func TestRegistryWarningPreferenceCleanupLeavesForgeOpenWhenRegistryDrainFails(t *testing.T) {
	backendWaited := false
	serverClosed := false
	err := drainRegistryWarningPreferenceLifecycle(
		func() error { return errors.New("Registry submission did not drain") },
		func() { backendWaited = true },
		func() { serverClosed = true },
	)
	if err == nil || backendWaited || serverClosed {
		t.Fatalf("failed Registry drain cleanup = err %v, backendWaited %v, serverClosed %v; want stop before backend join and server close", err, backendWaited, serverClosed)
	}
}

func registryWarningPreferenceRequests(mu *sync.Mutex, requests *[]registryWarningPreferenceRequest) []registryWarningPreferenceRequest {
	mu.Lock()
	defer mu.Unlock()
	return append([]registryWarningPreferenceRequest(nil), (*requests)...)
}

func registryWarningPreferenceRequestPaths(requests []registryWarningPreferenceRequest) []string {
	paths := make([]string, 0, len(requests))
	for _, request := range requests {
		paths = append(paths, request.Method+" "+request.Path)
	}
	return paths
}
