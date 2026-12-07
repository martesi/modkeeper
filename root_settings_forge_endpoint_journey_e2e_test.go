//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const forgeEndpointHandoffFailureModeEnv = "MODKEEPER_E2E_FORGE_ENDPOINT_FAILURE_MODE"

const (
	forgeEndpointFailureTestError = "error-before-readiness"
	forgeEndpointFailureTestFatal = "fatal-before-readiness"
	forgeEndpointFailurePanic     = "panic-before-readiness"
)

func TestHeadlessProductionDesktopSettingsForgeEndpointChangesNextRegistrySearch(t *testing.T) {
	root := os.Getenv(forgeEndpointHandoffRootEnv)
	if root == "" {
		root = newPrivateE2ERoot(t, "modkeeper-forge-endpoint-handoff-")
		if err := preflightForgeEndpointHandoffRoot(root); err != nil {
			t.Fatalf("preflight parent-owned Forge endpoint sandbox before writing: %v", err)
		}
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, forgeEndpointHandoffMarker), []byte(nonce), 0600); err != nil {
			t.Fatalf("write parent-owned Forge endpoint sandbox marker: %v", err)
		}
		if err := createForgeEndpointHandoffEnvironment(root); err != nil {
			t.Fatalf("create isolated Forge endpoint child environment: %v", err)
		}
		serverA := newLocalForgeFixture(t, "Forge A", 36101, 36102)
		serverB := newLocalForgeFixture(t, "Forge B", 37101, 37102)
		runForgeEndpointHandoffChild(t, root, nonce,
			forgeEndpointAEnv+"="+serverA.endpoint(), forgeEndpointBEnv+"="+serverB.endpoint())
		if err := validateForgeEndpointHandoffMarker(root, nonce); err != nil {
			t.Fatalf("parent-owned Forge endpoint marker after child exit: %v", err)
		}
		verifyForgeEndpointHandoffSettingsAfterChildExit(t, root, serverB.endpoint())
		assertRecordedForgeSearch(t, "Forge A", serverA.requestsForQuery(endpointHandoffQuery), true)
		assertRecordedForgeSearch(t, "Forge B", serverB.requestsForQuery(endpointHandoffQuery), false)
		return
	}
	if err := validateForgeEndpointHandoffSandbox(root, os.Getenv(forgeEndpointHandoffNonceEnv)); err != nil {
		t.Fatalf("validate isolated Forge endpoint child sandbox before fixture writes: %v", err)
	}
	failureMode := os.Getenv(forgeEndpointHandoffFailureModeEnv)
	if failureMode != "" && failureMode != forgeEndpointFailureTestError &&
		failureMode != forgeEndpointFailureTestFatal && failureMode != forgeEndpointFailurePanic {
		t.Fatalf("unknown Forge endpoint child failure mode %q", failureMode)
	}
	endpointA, endpointB := os.Getenv(forgeEndpointAEnv), os.Getenv(forgeEndpointBEnv)
	if endpointA == "" || endpointB == "" || endpointA == endpointB {
		t.Fatalf("settings child needs distinct parent-owned Forge fixture endpoints: A=%q B=%q", endpointA, endpointB)
	}
	forgeEndpointHandoffJourneyChild(t, root, endpointA, endpointB, failureMode)
}

func runForgeEndpointHandoffChild(t *testing.T, root, nonce string, endpointOverrides ...string) {
	t.Helper()
	output, err, timedOut := runForgeEndpointHandoffChildProcess(
		t, root, nonce, 90*time.Second, "", endpointOverrides...,
	)
	if timedOut {
		t.Fatalf("bounded Forge endpoint child exceeded 90 seconds\n%s", output)
	}
	if err != nil {
		t.Fatalf("production desktop-root Forge endpoint child failed: %v\n%s", err, output)
	}
}

func runForgeEndpointHandoffChildProcess(
	t *testing.T, root, nonce string, timeout time.Duration, failureMode string, endpointOverrides ...string,
) ([]byte, error, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		return nil, err, false
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopSettingsForgeEndpointChangesNextRegistrySearch$", "-test.count=1")
	cmd.Dir = root
	isolated := map[string]bool{
		forgeEndpointHandoffRootEnv: true, forgeEndpointHandoffNonceEnv: true,
		forgeEndpointAEnv: true, forgeEndpointBEnv: true,
		forgeEndpointHandoffFailureModeEnv: true,
		"HOME":                             true, "USERPROFILE": true, "XDG_CONFIG_HOME": true, "XDG_DATA_HOME": true,
		"XDG_CACHE_HOME": true, "XDG_STATE_HOME": true, "XDG_RUNTIME_DIR": true,
		"TMPDIR": true, "TMP": true, "TEMP": true,
	}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !isolated[key] {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, forgeEndpointHandoffRootEnv+"="+root, forgeEndpointHandoffNonceEnv+"="+nonce)
	cmd.Env = append(cmd.Env, endpointOverrides...)
	if failureMode != "" {
		cmd.Env = append(cmd.Env, forgeEndpointHandoffFailureModeEnv+"="+failureMode)
	}
	for key, value := range forgeEndpointHandoffEnvironment(root) {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	// CombinedOutput waits for the child, including after CommandContext kills it.
	// Parent-owned Forge servers and the sandbox are cleaned only after that wait.
	output, err := cmd.CombinedOutput()
	return output, err, ctx.Err() != nil
}

func forgeEndpointHandoffJourneyChild(t *testing.T, root, endpointA, endpointB, failureMode string) {
	t.Helper()
	fixtureRoot := filepath.Join(root, "fixture")
	previousTaskStateDir := desktopTaskStateDir
	desktopTaskStateDir = filepath.Join(root, "task-state")
	t.Cleanup(func() { desktopTaskStateDir = previousTaskStateDir })
	if failureMode != "" {
		// Registered before NewFixtureAt so this marker runs only after the real
		// fixture cleanup would have completed.
		t.Cleanup(func() {
			if err := os.WriteFile(filepath.Join(root, forgeEndpointHandoffCleanupMarker), []byte(failureMode), 0600); err != nil {
				t.Errorf("record fixture cleanup after controlled child failure: %v", err)
			}
		})
	}
	fixture := testkit.NewFixtureAt(t, fixtureRoot)
	var screensMu sync.Mutex
	var registry *screens.RegistryState
	var settingsScreen *screens.Settings
	settingsCompleted := make(chan error, 1)
	rootFactoryEntered := make(chan struct{})
	rootFactoryRelease := make(chan struct{})
	settingsSaveStarted, settingsSaveCompleted := false, false
	rootInitializationStarted := false
	rootInitializationComplete := false
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = endpointA
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatalf("set fixture Forge endpoint A: %v", err)
	}

	bus := uiapp.NewEventBus()
	backend := &recordingForgeBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus)}
	uiapp.RegisterRootScreens(func(b uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		rootScreens := desktopRootScreensWithHooks(b, eventBus, manage,
			func(state *screens.RegistryState) {
				screensMu.Lock()
				registry = state
				screensMu.Unlock()
			},
			func(state *screens.Settings) {
				state.SetAsyncCompletionHookForTesting(func(err error) { settingsCompleted <- err })
				screensMu.Lock()
				settingsScreen = state
				screensMu.Unlock()
			}, nil, nil,
		)
		if failureMode != "" {
			// Hold the real root initializer after it publishes Registry state but
			// before the factory returns and root initialization can complete.
			close(rootFactoryEntered)
			<-rootFactoryRelease
		}
		return rootScreens
	})
	t.Cleanup(func() { uiapp.RegisterRootScreens(desktopRootScreens) })
	t.Cleanup(func() {
		phase := "root-initialization"
		defer func() {
			if recovered := recover(); recovered != nil {
				exitForgeEndpointChildBeforeFixtureCleanup(phase, fmt.Errorf("panic while draining child work: %v", recovered))
			}
		}()
		if rootInitializationStarted && !rootInitializationComplete {
			exitForgeEndpointChildBeforeFixtureCleanup(phase, fmt.Errorf("production root readiness was not established"))
		}
		phase = "settings"
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		if _, err := fmt.Fprintln(os.Stderr, "forge-endpoint cleanup phase=waiting-for-settings"); err != nil {
			exitForgeEndpointChildBeforeFixtureCleanup(phase, err)
		}
		if settingsSaveStarted && !settingsSaveCompleted {
			select {
			case err := <-settingsCompleted:
				settingsSaveCompleted = true
				if err != nil {
					t.Errorf("production Settings save failed before fixture shutdown: %v", err)
				}
			case <-ctx.Done():
				exitForgeEndpointChildBeforeFixtureCleanup(phase, ctx.Err())
			}
		}

		screensMu.Lock()
		registryState := registry
		screensMu.Unlock()
		if registryState == nil {
			if rootInitializationStarted {
				phase = "registry-state"
				exitForgeEndpointChildBeforeFixtureCleanup(phase, fmt.Errorf("root initialization started but Registry state is unavailable"))
			}
		} else {
			phase = "registry"
			if _, err := fmt.Fprintln(os.Stderr, "forge-endpoint cleanup phase=waiting-for-registry"); err != nil {
				exitForgeEndpointChildBeforeFixtureCleanup(phase, err)
			}
			if err := registryState.WaitForAsyncWorkForTesting(ctx); err != nil {
				exitForgeEndpointChildBeforeFixtureCleanup(phase, err)
			}
		}

		phase = "backend"
		if _, err := fmt.Fprintln(os.Stderr, "forge-endpoint cleanup phase=waiting-for-backend"); err != nil {
			exitForgeEndpointChildBeforeFixtureCleanup(phase, err)
		}
		backendDrained := make(chan struct{})
		go func() {
			fixture.App.Library.Wait()
			close(backendDrained)
		}()
		select {
		case <-backendDrained:
		case <-ctx.Done():
			exitForgeEndpointChildBeforeFixtureCleanup(phase, ctx.Err())
		}
	})

	rootInitializationStarted = true
	tester := ui.NewTester(RootView(backend, bus), 1200, 800)
	if _, err := fmt.Fprintln(os.Stderr, "forge-endpoint phase=root-initialization-started"); err != nil {
		t.Fatal(err)
	}
	if failureMode != "" {
		select {
		case <-rootFactoryEntered:
		case <-time.After(5 * time.Second):
			t.Fatal("controlled root initializer did not publish its Registry screen hook")
		}
		screensMu.Lock()
		registryPublished := registry != nil
		screensMu.Unlock()
		if !registryPublished {
			t.Fatal("controlled root initializer returned without publishing Registry state")
		}
		if _, err := fmt.Fprintln(os.Stderr, "forge-endpoint phase=registry-hook-published-root-initialization-incomplete"); err != nil {
			t.Fatal(err)
		}
	}
	switch failureMode {
	case forgeEndpointFailureTestError:
		t.Error("controlled failure before observing production root readiness")
		return
	case forgeEndpointFailureTestFatal:
		t.Fatal("controlled fatal before observing production root readiness")
	case forgeEndpointFailurePanic:
		panic("controlled panic before observing production root readiness")
	}
	// The production root shows its ready Library view only after
	// rootModel.finishInitialization and a nonnil session workspace. A screen
	// hook alone is earlier and cannot authorize fixture cleanup.
	waitForDesktopRootWorkspace(t, tester, bus)
	rootInitializationComplete = true
	screensMu.Lock()
	registryState, settingsState := registry, settingsScreen
	screensMu.Unlock()
	if registryState == nil || settingsState == nil {
		t.Fatal("production desktop root screens did not create Registry and Settings")
	}

	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	waitForForgeEndpointInitialRegistrySearch(t, tester, registryState, backend)
	initialCalls := backend.searchCalls()
	if len(initialCalls) == 0 {
		t.Fatalf("initial Registry search call = %+v", initialCalls)
	}
	initialCall := initialCalls[len(initialCalls)-1]
	if initialCall.query != "" || initialCall.modPage != 1 || initialCall.addonPage != 1 || initialCall.size != 20 {
		t.Fatalf("initial Registry search request = %+v; want empty query, category pages 1, size 20", initialCall)
	}
	if initialCall.err != nil || initialCall.response == nil {
		t.Fatalf("initial Registry search did not succeed: response=%+v error=%v", initialCall.response, initialCall.err)
	}
	if len(initialCall.response.Mods.Items) != 0 || len(initialCall.response.Addons.Items) != 0 {
		t.Fatalf("initial empty-query Registry result = %+v; want empty mod and add-on categories", initialCall.response)
	}

	searchCallsBeforeA := len(initialCalls)
	typeForgeEndpointRegistryQuery(t, tester, endpointHandoffQuery, false)
	waitForForgeEndpointText(t, tester, "Forge A Mod")
	waitForRegistryWork(t, registryState)
	callsAfterA := backend.searchCalls()
	assertNewForgeSearchCall(t, searchCallsBeforeA, callsAfterA, endpointHandoffQuery, true)
	assertRootRegistrySearchResults(t, callsAfterA, searchCallsBeforeA, endpointHandoffQuery, "Forge A", 36101, 36102)
	if !tester.HasText("Forge A Add-on") {
		t.Fatalf("Registry did not render Forge A add-on: %q", tester.Texts())
	}

	if err := tester.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	waitForForgeEndpointText(t, tester, "Find and configure settings instantly.")
	field, ok := tester.AccessByRole(ui.RoleTextField, "Forge endpoint")
	if !ok {
		t.Fatal("production Settings route did not expose the Forge endpoint field")
	}
	tester.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type(endpointB)
	settingsSaveStarted = true
	if err := tester.Click("Save"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-settingsCompleted:
		settingsSaveCompleted = true
		if err != nil {
			t.Fatalf("save Forge endpoint B through production Settings: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("production Settings endpoint save did not complete")
	}
	waitForSettingsEndpointValue(t, tester, endpointB)
	saved, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	session := bus.SessionState()
	if session == nil {
		t.Fatal("production root did not retain session state after saving Forge endpoint B")
	}
	workspace := session.Workspace()
	if saved.ForgeEndpoint != endpointB || workspace == nil || workspace.Settings.ForgeEndpoint != endpointB {
		t.Fatalf("saved Forge endpoint did not reconcile: backend=%q session=%+v", saved.ForgeEndpoint, workspace)
	}

	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	waitForForgeEndpointRegistrySearchField(t, tester)
	waitForRegistryWork(t, registryState)
	searchCallsBeforeB := len(backend.searchCalls())
	typeForgeEndpointRegistryQuery(t, tester, endpointHandoffQuery, true)
	waitForForgeEndpointText(t, tester, "Forge B Mod")
	waitForRegistryWork(t, registryState)
	callsAfterB := backend.searchCalls()
	assertNewForgeSearchCall(t, searchCallsBeforeB, callsAfterB, endpointHandoffQuery, false)
	assertRootRegistrySearchResults(t, callsAfterB, searchCallsBeforeB, endpointHandoffQuery, "Forge B", 37101, 37102)
	if !tester.HasText("Forge B Add-on") || tester.HasText("Forge A Mod") || tester.HasText("Forge A Add-on") {
		t.Fatalf("Registry retained Forge A results after the explicit B-endpoint search: %q", tester.Texts())
	}
	if attempts := session.TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("read-only Forge endpoint journey unexpectedly admitted backend tasks: %+v", attempts)
	}
	// The headless Tester has no background driver. No more input or frames are
	// sent after this point; the registered cleanup now drains its async work.
}

func exitForgeEndpointChildBeforeFixtureCleanup(phase string, err error) {
	_, _ = fmt.Fprintf(os.Stderr, "forge-endpoint cleanup phase=%s failed; exiting before fixture cleanup: %v\n", phase, err)
	os.Exit(1)
}

func verifyForgeEndpointHandoffSettingsAfterChildExit(t *testing.T, root, want string) {
	t.Helper()
	app := backend.NewAppAt(filepath.Join(root, "fixture", "config", "config.toml"))
	if app.InitErr != nil {
		t.Fatalf("open Forge endpoint fixture after child exit: %v", app.InitErr)
	}
	settings, err := app.GetSettings()
	if err != nil {
		t.Fatalf("read Forge endpoint fixture after child exit: %v", err)
	}
	if settings.ForgeEndpoint != want {
		t.Fatalf("persisted Forge endpoint after child exit = %q, want %q", settings.ForgeEndpoint, want)
	}
}

func typeForgeEndpointRegistryQuery(t *testing.T, tester *ui.Tester, query string, clearFirst bool) {
	t.Helper()
	field, ok := tester.AccessByRole(ui.RoleTextField, "Search Forge")
	if !ok {
		t.Fatal("production Registry route did not expose its search field")
	}
	tester.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	if clearFirst {
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Key(0, ui.KeyBackspace)
		tester.Frame()
	}
	tester.Type(query)
}

func waitForForgeEndpointInitialRegistrySearch(t *testing.T, tester *ui.Tester, registry *screens.RegistryState, backend *recordingForgeBackend) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		tester.Frame()
		calls := backend.searchCalls()
		if len(calls) > 0 && calls[len(calls)-1].query == "" {
			waitForRegistryWork(t, registry)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("initial production Registry search did not settle: calls=%+v", calls)
		}
		runtime.Gosched()
	}
}

func waitForForgeEndpointRegistrySearchField(t *testing.T, tester *ui.Tester) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		tester.Frame()
		if _, ok := tester.AccessByRole(ui.RoleTextField, "Search Forge"); ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("Registry search field did not appear: %q", tester.Texts())
		}
		runtime.Gosched()
	}
}

func waitForSettingsEndpointValue(t *testing.T, tester *ui.Tester, endpoint string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		tester.Frame()
		field, ok := tester.AccessByRole(ui.RoleTextField, "Forge endpoint")
		if ok && field.Value == endpoint {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("Settings Forge endpoint field did not settle at %q: %+v found=%t", endpoint, field, ok)
		}
		runtime.Gosched()
	}
}

func waitForRegistryWork(t *testing.T, registry *screens.RegistryState) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := registry.WaitForAsyncWorkForTesting(ctx); err != nil {
		t.Fatalf("wait for production Registry work: %v", err)
	}
}

func waitForForgeEndpointText(t *testing.T, tester *ui.Tester, text string) {
	t.Helper()
	if !waitForDesktopRootText(t, tester, text) {
		t.Fatalf("production desktop root did not render %q: %q", text, tester.Texts())
	}
}

func assertNewForgeSearchCall(t *testing.T, before int, calls []forgeSearchCall, query string, exact bool) {
	t.Helper()
	if before > len(calls) {
		t.Fatalf("Forge search call count shrank from %d to %d", before, len(calls))
	}
	matches := 0
	for _, call := range calls[before:] {
		if call.query != query {
			continue
		}
		matches++
		if call.modPage != 1 || call.addonPage != 1 || call.size != 20 {
			t.Errorf("Registry search request = %+v, want query %q with category page 1 and size 20", call, query)
		}
		if call.err != nil || call.response == nil {
			t.Errorf("Registry search for %q did not succeed: response=%+v error=%v", query, call.response, call.err)
		}
	}
	if matches == 0 || (exact && matches != 1) {
		t.Fatalf("new Registry calls for query %q = %d; calls before=%+v all=%+v", query, matches, calls[:before], calls)
	}
}
