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
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	activationSelectionRootEnv     = "MODKEEPER_E2E_LIBRARY_ACTIVATION_SELECTION_ROOT"
	activationSelectionNonceEnv    = "MODKEEPER_E2E_LIBRARY_ACTIVATION_SELECTION_NONCE"
	activationSelectionResultFile  = "library-activation-selection-result.json"
	activationSelectionSentinel    = "parent-owned library activation selection sentinel"
	activationSelectionAlphaName   = "activation-selection-alpha-mod"
	activationSelectionBetaName    = "activation-selection-beta-mod"
	activationSelectionOperation   = "activate"
	activationSelectionChildLimit  = 90 * time.Second
	activationSelectionManageLimit = 10 * time.Second
)

func TestHeadlessProductionDesktopLibrarySelectionClearsOnActivation(t *testing.T) {
	root := os.Getenv(activationSelectionRootEnv)
	if root == "" {
		root = newPrivateE2ERoot(t, "library-activation-selection-")
		if err := preflightActivationSelectionParent(root); err != nil {
			t.Fatalf("fresh private activation fixture preflight: %v", err)
		}
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".library-activation-selection-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "parent-sentinel.txt"), []byte(activationSelectionSentinel), 0600); err != nil {
			t.Fatal(err)
		}
		defer assertActivationSelectionSentinel(t, root)
		if err := createActivationSelectionEnvironment(root); err != nil {
			t.Fatalf("create isolated child environment: %v", err)
		}
		runActivationSelectionChild(t, root, nonce)
		verifyActivationSelectionArtifacts(t, root, nonce)
		return
	}
	if err := validateActivationSelectionSandbox(root, os.Getenv(activationSelectionNonceEnv)); err != nil {
		t.Fatal(err)
	}
	activationSelectionJourneyChild(t, root, os.Getenv(activationSelectionNonceEnv))
}

func runActivationSelectionChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), activationSelectionChildLimit)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopLibrarySelectionClearsOnActivation$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "MODKEEPER_E2E_") || activationSelectionIsolatedEnv(key) {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, activationSelectionEnvironment(root)...)
	cmd.Env = append(cmd.Env, activationSelectionRootEnv+"="+root, activationSelectionNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded production-root activation-selection child exceeded %s: %v\n%s", activationSelectionChildLimit, ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root activation-selection child failed: %v\n%s", err, output)
	}
}

func activationSelectionIsolatedEnv(key string) bool {
	switch key {
	case "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "TMPDIR", "TMP", "TEMP":
		return true
	default:
		return false
	}
}

func activationSelectionEnvironment(root string) []string {
	return []string{
		"HOME=" + filepath.Join(root, "home"), "USERPROFILE=" + filepath.Join(root, "home"),
		"XDG_CONFIG_HOME=" + filepath.Join(root, "config-home"), "XDG_DATA_HOME=" + filepath.Join(root, "data"),
		"XDG_CACHE_HOME=" + filepath.Join(root, "cache"), "XDG_STATE_HOME=" + filepath.Join(root, "state"),
		"XDG_RUNTIME_DIR=" + filepath.Join(root, "runtime"), "TMPDIR=" + filepath.Join(root, "tmp"),
		"TMP=" + filepath.Join(root, "tmp"), "TEMP=" + filepath.Join(root, "tmp"),
	}
}

func activationSelectionJourneyChild(t *testing.T, root, nonce string) {
	t.Helper()
	fixtureRoot := filepath.Join(root, "fixture")
	betaGameRoot := filepath.Join(fixtureRoot, "game-beta")
	if err := preflightActivationSelectionFixture(root, fixtureRoot); err != nil {
		t.Fatalf("fixture roots and symlink ancestors before setup: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(filepath.Join(root, "task-state")); err != nil {
		t.Fatalf("desktop task state must be fresh before root setup: %v", err)
	}
	assertActivationSelectionSentinel(t, root)
	previousTaskStateDir := desktopTaskStateDir
	desktopTaskStateDir = filepath.Join(root, "task-state")
	t.Cleanup(func() { desktopTaskStateDir = previousTaskStateDir })

	bus := uiapp.NewEventBus()
	var desktopBackend uiapp.Backend
	fixture := testkit.NewEmptyFixtureAtWithAppSetup(t, fixtureRoot, func(fixture *testkit.Fixture) func() {
		// App.Start captures this bus in the service's progress and workspace
		// senders. Constructing the desktop adapter after Start would only update
		// App.Sink and leave the already-started service on the fixture recorder.
		desktopBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return bus.Observe(func(event uiapp.Event) {
			testkit.RecordBusEvent(fixture.Events, event.Kind, event.Sequence, event.Data, func(err error) {
				t.Errorf("record activation fixture bus event: %v", err)
			})
		})
	})
	paths := activationSelectionActualPaths(fixtureRoot, fixture, betaGameRoot)
	if err := validateHiddenSelectionPaths(fixtureRoot, paths); err != nil {
		t.Fatalf("actual game, config, install, and recovery paths after empty startup: %v", err)
	}
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 || len(workspace.ModsByLibraryID) != 0 {
		t.Fatalf("empty backend workspace = %+v; want no active or registered library", workspace)
	}
	alphaRoot := filepath.Join(fixtureRoot, "libraries", "alpha")
	betaRoot := filepath.Join(fixtureRoot, "libraries", "beta")
	if err := validateHiddenSelectionPaths(fixtureRoot, activationSelectionLibraryPaths(alphaRoot, betaRoot)); err != nil {
		t.Fatalf("both actual library roots before creation: %v", err)
	}
	for _, libraryRoot := range []string{alphaRoot, betaRoot} {
		if err := requireFreshHiddenSelectionRoot(libraryRoot); err != nil {
			t.Fatalf("library root %q must be fresh before setup: %v", libraryRoot, err)
		}
	}

	alphaName := "Alpha"
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &alphaRoot, Name: &alphaName}); err != nil {
		t.Fatalf("create real Alpha library: %v", err)
	}
	workspace = fixture.Workspace()
	alphaID := requireActivationSelectionLibrary(t, workspace, "Alpha")
	alphaInstallTaskID := activationSelectionInstallArchive(t, fixture, fixtureRoot, betaGameRoot, alphaRoot, activationSelectionAlphaName)
	if err := createActivationSelectionBetaGame(t, fixtureRoot, betaGameRoot); err != nil {
		t.Fatalf("create confined Beta game fixture: %v", err)
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, activationSelectionFixturePaths(fixtureRoot)); err != nil {
		t.Fatalf("both game, library, install, and recovery roots before Beta registration: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(betaRoot); err != nil {
		t.Fatalf("Beta library root must still be fresh before registration: %v", err)
	}

	betaName := "Beta"
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: betaGameRoot, LibraryRoot: &betaRoot, Name: &betaName}); err != nil {
		t.Fatalf("create real Beta library: %v", err)
	}
	workspace = fixture.Workspace()
	betaID := requireActivationSelectionLibrary(t, workspace, "Beta")
	if alphaID == betaID || len(workspace.Libraries) != 2 {
		t.Fatalf("registered library IDs/count are invalid: Alpha=%q Beta=%q libraries=%+v", alphaID, betaID, workspace.Libraries)
	}
	assertActivationSelectionLibraryLocations(t, workspace, alphaID, betaID, fixture.Env.GameRoot, betaGameRoot, alphaRoot, betaRoot)
	betaInstallTaskID := activationSelectionInstallArchive(t, fixture, fixtureRoot, betaGameRoot, betaRoot, activationSelectionBetaName)
	workspace = fixture.Workspace()
	alphaModID := requireActivationSelectionInstalledMod(t, workspace, alphaID, activationSelectionAlphaName)
	betaModID := requireActivationSelectionInstalledMod(t, workspace, betaID, activationSelectionBetaName)
	if alphaModID == betaModID {
		t.Fatalf("real archive installs have overlapping mod IDs %q; want disjoint IDs", alphaModID)
	}
	baseline := activationSelectionModSnapshot(workspace, alphaID, betaID)
	// InstallArchives joins each backend task, which publishes terminal progress
	// before its workspace completion event. EventBus applies that progress to
	// SessionState synchronously, so these completed setup attempts are stable.
	setupAttempts := bus.SessionState().TaskAttempts()
	assertActivationSelectionSetupAttempts(t, setupAttempts, map[string]string{
		alphaInstallTaskID: alphaID,
		betaInstallTaskID:  betaID,
	})

	activationPaths := activationSelectionActivationPaths(fixtureRoot, fixture, betaGameRoot, alphaRoot, betaRoot, alphaID, betaID)
	if err := validateActivationSelectionActivationTarget(activationPaths, alphaID); err != nil {
		t.Fatalf("Alpha recovery preflight before initial real activation: %v", err)
	}
	if _, err := fixture.App.ActivateLibrary(models.ActivateLibraryInput{LibraryID: alphaID}); err != nil {
		t.Fatalf("activate Alpha through real backend before root journey: %v", err)
	}
	workspace = fixture.Workspace()
	assertActivationSelectionWorkspace(t, workspace, alphaID, alphaID, betaID, baseline)
	assertActivationSelectionTaskAttemptsUnchanged(t, bus.SessionState(), setupAttempts, "initial Alpha activation")

	backend := &activationSelectionBackend{
		Backend: desktopBackend,
		paths:   activationPaths,
		results: make(chan activationSelectionForwarded, 2),
	}
	rootBackend := &activationSelectionBusyBackend{activationSelectionBackend: backend}
	completions := make(chan activationSelectionCompletion, 2)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithManageCompletionHook(b, eventBus, manage, func(operation string, err error) {
			completions <- activationSelectionCompletion{operation: operation, err: err}
		})
	})
	t.Cleanup(func() { uiapp.RegisterRootScreens(desktopRootScreens) })
	tester := ui.NewTester(RootView(rootBackend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	assertActivationSelectionSession(t, bus, alphaID, alphaID, betaID, baseline)
	if err := tester.Click("Select " + activationSelectionAlphaName); err != nil {
		t.Fatalf("select exact Alpha mod checkbox: %v; UI=%q", err, tester.Texts())
	}
	assertActivationSelectionModCard(t, tester, alphaModID, activationSelectionAlphaName, true)
	assertActivationSelectionBulkAction(t, tester, true)
	if tester.HasText(activationSelectionBetaName) {
		t.Fatalf("inactive Beta mod is visible before activation: %q", tester.Texts())
	}

	activateLibraryFromManage(t, tester, "Beta", betaID, backend, completions, bus, alphaID, betaID, baseline)
	assertActivationSelectionTaskAttemptsUnchanged(t, bus.SessionState(), setupAttempts, "Manage activation of Beta")
	assertActivationSelectionModCard(t, tester, betaModID, activationSelectionBetaName, false)
	assertActivationSelectionBulkAction(t, tester, false)
	if tester.HasText(activationSelectionAlphaName) {
		t.Fatalf("Alpha mod remains visible after activating Beta: %q", tester.Texts())
	}

	activateLibraryFromManage(t, tester, "Alpha", alphaID, backend, completions, bus, alphaID, betaID, baseline)
	assertActivationSelectionTaskAttemptsUnchanged(t, bus.SessionState(), setupAttempts, "Manage activation of Alpha")
	assertActivationSelectionModCard(t, tester, alphaModID, activationSelectionAlphaName, false)
	assertActivationSelectionBulkAction(t, tester, false)
	if tester.HasText(activationSelectionBetaName) {
		t.Fatalf("Beta mod remains visible after switching back to Alpha: %q", tester.Texts())
	}
	if calls := backend.bulkCallCount(); calls != 0 {
		t.Fatalf("read-only activation journey attempted %d bulk mutations", calls)
	}
	assertActivationSelectionBusyManageActivation(t, root, nonce, fixture, tester, backend, rootBackend, completions, bus, alphaID, alphaID, betaID, baseline)
	result := activationSelectionChildResult{
		Version: activationSelectionResultVersion, Nonce: nonce,
		AlphaLibraryID: alphaID, BetaLibraryID: betaID,
		AlphaModID: alphaModID, BetaModID: betaModID,
		AlphaModEnabled: baseline[alphaModID].IsEnabled, BetaModEnabled: baseline[betaModID].IsEnabled,
	}
	if err := writeActivationSelectionChildResult(root, result); err != nil {
		t.Fatalf("write fixed child result after activation assertions: %v", err)
	}
}

func assertActivationSelectionSetupAttempts(t *testing.T, attempts []uiapp.TaskAttempt, installs map[string]string) {
	t.Helper()
	if len(attempts) != len(installs) {
		t.Fatalf("setup task attempts = %+v; want exactly %d completed archive installs", attempts, len(installs))
	}
	seen := make(map[string]bool, len(attempts))
	for _, attempt := range attempts {
		libraryID, expected := installs[attempt.TaskID]
		if !expected || seen[attempt.TaskID] {
			t.Fatalf("unexpected or duplicate setup task attempt: %+v", attempt)
		}
		if attempt.LibraryID != libraryID || attempt.Operation != models.TaskOperationInstall || !attempt.Completed || attempt.Unknown || attempt.ExecutionID == "" {
			t.Fatalf("setup archive-install attempt = %+v; want completed install for library %q", attempt, libraryID)
		}
		seen[attempt.TaskID] = true
	}
}

func assertActivationSelectionTaskAttemptsUnchanged(t *testing.T, state *uiapp.SessionState, baseline []uiapp.TaskAttempt, action string) {
	t.Helper()
	if current := state.TaskAttempts(); !reflect.DeepEqual(current, baseline) {
		t.Fatalf("%s changed task attempts; before=%+v after=%+v", action, baseline, current)
	}
}

func activateLibraryFromManage(t *testing.T, tester *ui.Tester, name, libraryID string, backend *activationSelectionBackend, completions <-chan activationSelectionCompletion, bus *uiapp.EventBus, alphaID, betaID string, baseline map[string]models.ModSummary) {
	t.Helper()
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatalf("open Manage for %s activation: %v; UI=%q", name, err, tester.Texts())
	}
	if err := tester.Click(name); err != nil {
		t.Fatalf("select %s in Manage: %v; UI=%q", name, err, tester.Texts())
	}
	profile, profileFound := tester.AccessByRole(ui.RoleTab, name)
	if !profileFound || !profile.Selected {
		t.Fatalf("Manage profile selection for %s = %+v found=%t; want selected tab", name, profile, profileFound)
	}
	button, found := tester.AccessByRole(ui.RoleButton, "Activate "+name)
	if !found || button.Disabled {
		t.Fatalf("Manage activation control for %s = %+v found=%t; want enabled", name, button, found)
	}
	if err := tester.Click("Activate " + name); err != nil {
		t.Fatalf("activate %s from Manage: %v; UI=%q", name, err, tester.Texts())
	}

	forwarded := awaitActivationSelectionForward(t, backend.results, libraryID)
	if forwarded.err != nil {
		t.Fatalf("real backend activation of %s failed after recovery preflight: %v", name, forwarded.err)
	}
	if forwarded.workspace == nil || forwarded.workspace.ActiveLibraryID == nil || *forwarded.workspace.ActiveLibraryID != libraryID {
		t.Fatalf("forwarded real activation workspace = %+v; want active library %q", forwarded.workspace, libraryID)
	}
	if err := awaitActivationSelectionCompletion(t, completions); err != nil {
		t.Fatalf("Manage activation wrapper for %s: %v", name, err)
	}
	activeWorkspace := bus.SessionState().Workspace()
	assertActivationSelectionWorkspace(t, activeWorkspace, libraryID, alphaID, betaID, baseline)
	waitForActivationSelectionManageState(t, tester, name)
	if err := tester.Click("Close manage library"); err != nil {
		t.Fatalf("close Manage after %s activation: %v; UI=%q", name, err, tester.Texts())
	}
	waitForActivationSelectionVisibleLibrary(t, tester, name)
}

func awaitActivationSelectionForward(t *testing.T, results <-chan activationSelectionForwarded, wantID string) activationSelectionForwarded {
	t.Helper()
	timer := time.NewTimer(activationSelectionManageLimit)
	defer timer.Stop()
	select {
	case result := <-results:
		if result.input.LibraryID != wantID {
			t.Fatalf("forwarded activation ID = %q, want %q", result.input.LibraryID, wantID)
		}
		return result
	case <-timer.C:
		t.Fatalf("timed out waiting for forwarded real ActivateLibrary(%q)", wantID)
		return activationSelectionForwarded{}
	}
}

func awaitActivationSelectionCompletion(t *testing.T, completions <-chan activationSelectionCompletion) error {
	t.Helper()
	timer := time.NewTimer(activationSelectionManageLimit)
	defer timer.Stop()
	select {
	case completion := <-completions:
		if completion.operation != activationSelectionOperation {
			return fmt.Errorf("operation=%q, want %q", completion.operation, activationSelectionOperation)
		}
		return completion.err
	case <-timer.C:
		return fmt.Errorf("timed out waiting for post-invalidation Manage completion")
	}
}

func waitForActivationSelectionManageState(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	deadline := time.Now().Add(activationSelectionManageLimit)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText("Activated") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("Manage did not render %s as activated after completion: %q", name, tester.Texts())
}

func waitForActivationSelectionVisibleLibrary(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	modName := activationSelectionAlphaName
	otherMod := activationSelectionBetaName
	if name == "Beta" {
		modName, otherMod = activationSelectionBetaName, activationSelectionAlphaName
	}
	deadline := time.Now().Add(activationSelectionManageLimit)
	for time.Now().Before(deadline) {
		tester.Frame()
		if tester.HasText(modName) && !tester.HasText(otherMod) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("Library did not render only %s after Manage closed: %q", name, tester.Texts())
}

func assertActivationSelectionModCard(t *testing.T, tester *ui.Tester, id, name string, checked bool) {
	t.Helper()
	if err := validateHiddenSelectionCardAccess(tester.AccessAll(), id, name, checked, ui.Rect{X: 0, Y: 0, W: 1200, H: 800}); err != nil {
		t.Fatalf("exact %s mod ID %q checkbox state=%t is not visible and associated: %v; UI=%q", name, id, checked, err, tester.Texts())
	}
}

func assertActivationSelectionBulkAction(t *testing.T, tester *ui.Tester, enabled bool) {
	t.Helper()
	node, err := uniqueSettingsInstallAccessNode(tester.AccessAll(), ui.RoleButton, "Bulk actions")
	if err != nil || node.Disabled == enabled || node.Offscreen || !settingsInstallAccessRectInside(node, node.Bounds, ui.Rect{X: 0, Y: 0, W: 1200, H: 800}) {
		t.Fatalf("Bulk actions evidence=%+v err=%v; want unique visible enabled=%t; UI=%q", node, err, enabled, tester.Texts())
	}
}

func assertActivationSelectionSentinel(t *testing.T, root string) {
	t.Helper()
	path := filepath.Join(root, "parent-sentinel.txt")
	info, statErr := os.Lstat(path)
	contents, readErr := os.ReadFile(path)
	if statErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || readErr != nil || string(contents) != activationSelectionSentinel {
		t.Errorf("parent sentinel after bounded activation journey = mode %v bytes %q stat %v read %v; want unchanged regular file", info, contents, statErr, readErr)
	}
}
