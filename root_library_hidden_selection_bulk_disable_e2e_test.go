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
	"slices"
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
	hiddenBulkRootEnv  = "MODKEEPER_E2E_LIBRARY_HIDDEN_BULK_ROOT"
	hiddenBulkNonceEnv = "MODKEEPER_E2E_LIBRARY_HIDDEN_BULK_NONCE"
	hiddenBulkSentinel = "parent-owned hidden bulk-disable sentinel"
	hiddenBulkAlpha    = "select-visible-alpha"
	hiddenBulkBeta     = "hidden-only-beta"
	hiddenBulkGamma    = "select-visible-gamma"
	hiddenBulkQuery    = "select-visible"
)

func TestHeadlessProductionDesktopLibraryDisablesHiddenSelectedMods(t *testing.T) {
	scenario, ok := hiddenBulkScenarioForID(hiddenBulkScenarioLegacyID)
	if !ok {
		t.Fatal("legacy hidden-selection scenario is not registered")
	}
	runHiddenBulkDisableScenario(t, scenario)
}

func TestHeadlessProductionDesktopLibrarySelectAllVisiblePreservesHiddenSelection(t *testing.T) {
	scenario, ok := hiddenBulkScenarioForID(hiddenBulkScenarioSelectAllID)
	if !ok {
		t.Fatal("select-all-visible scenario is not registered")
	}
	runHiddenBulkDisableScenario(t, scenario)
}

func runHiddenBulkDisableScenario(t *testing.T, scenario hiddenBulkDisableScenario) {
	t.Helper()
	root := os.Getenv(hiddenBulkRootEnv)
	if root == "" {
		root = newPrivateE2ERoot(t, "library-hidden-bulk-")
		if err := preflightHiddenBulkParent(root, scenario); err != nil {
			t.Fatalf("parent-owned private fixture preflight before writes: %v", err)
		}
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		sentinel := hiddenBulkSentinelForNonce(nonce)
		if err := os.WriteFile(filepath.Join(root, ".library-hidden-bulk-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		sentinelPath := filepath.Join(root, "parent-sentinel.txt")
		if err := os.WriteFile(sentinelPath, []byte(sentinel), 0600); err != nil {
			t.Fatal(err)
		}
		if err := createHiddenBulkEnvironment(root); err != nil {
			t.Fatalf("create isolated child environment: %v", err)
		}
		defer func() {
			info, statErr := os.Lstat(sentinelPath)
			contents, readErr := os.ReadFile(sentinelPath)
			if statErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || readErr != nil || string(contents) != sentinel {
				t.Errorf("parent sentinel after bounded %s child = mode %v bytes %q stat %v read %v; want unchanged regular-file bytes", scenario.id, info, contents, statErr, readErr)
			}
		}()
		runHiddenBulkDisableChild(t, root, nonce, t.Name())
		validateHiddenBulkDisableArtifacts(t, root, nonce, scenario)
		return
	}
	nonce := os.Getenv(hiddenBulkNonceEnv)
	validateHiddenBulkDisableChild(t, root, nonce)
	if scenario.roundTrip {
		hiddenBulkDisableEnableJourneyChild(t, root, nonce, scenario)
		return
	}
	hiddenBulkDisableJourneyChild(t, root, nonce, scenario)
}

func runHiddenBulkDisableChild(t *testing.T, root, nonce, testName string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^"+testName+"$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case hiddenBulkRootEnv, hiddenBulkNonceEnv, "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "TMPDIR", "TMP", "TEMP":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env,
		"HOME="+filepath.Join(root, "home"), "USERPROFILE="+filepath.Join(root, "home"),
		"XDG_CONFIG_HOME="+filepath.Join(root, "config"), "XDG_DATA_HOME="+filepath.Join(root, "data"),
		"XDG_CACHE_HOME="+filepath.Join(root, "cache"), "XDG_STATE_HOME="+filepath.Join(root, "state"),
		"XDG_RUNTIME_DIR="+filepath.Join(root, "runtime"), "TMPDIR="+filepath.Join(root, "tmp"),
		"TMP="+filepath.Join(root, "tmp"), "TEMP="+filepath.Join(root, "tmp"),
		hiddenBulkRootEnv+"="+root, hiddenBulkNonceEnv+"="+nonce,
	)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded hidden bulk child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root hidden bulk child failed: %v\n%s", err, output)
	}
}

func validateHiddenBulkDisableChild(t *testing.T, root, nonce string) {
	t.Helper()
	if err := validateRegistryMissingParentRoot(root); err != nil {
		t.Fatalf("hidden bulk child root must be a canonical private directory: %v", err)
	}
	workingDirectory, err := os.Getwd()
	if err != nil || workingDirectory != root {
		t.Fatalf("hidden bulk child working directory=%q, want %q: %v", workingDirectory, root, err)
	}
	markerPath := filepath.Join(root, ".library-hidden-bulk-sandbox")
	markerInfo, err := os.Lstat(markerPath)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 || markerInfo.Mode().Perm() != 0600 {
		t.Fatalf("hidden bulk nonce marker must be a regular file at %q: %v", markerPath, err)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("hidden bulk child has no matching parent-owned nonce at %q: %v", root, err)
	}
	for label, path := range map[string]string{
		"parent sentinel": filepath.Join(root, "parent-sentinel.txt"),
		"child result":    filepath.Join(root, hiddenBulkResultFile),
	} {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			t.Fatalf("hidden bulk child %s path containment: %v", label, err)
		}
		if label == "child result" {
			if err := requireFreshHiddenSelectionRoot(path); err != nil {
				t.Fatalf("hidden bulk child result must be fresh before the journey: %v", err)
			}
		}
	}
	sentinelPath := filepath.Join(root, "parent-sentinel.txt")
	sentinelInfo, err := os.Lstat(sentinelPath)
	if err != nil || !sentinelInfo.Mode().IsRegular() || sentinelInfo.Mode()&os.ModeSymlink != 0 || sentinelInfo.Mode().Perm() != 0600 {
		t.Fatalf("hidden bulk parent sentinel must remain a regular mode-0600 file: info=%v err=%v", sentinelInfo, err)
	}
	sentinel, err := os.ReadFile(sentinelPath)
	wantSentinel := hiddenBulkSentinelForNonce(nonce)
	if err != nil || string(sentinel) != wantSentinel {
		t.Fatalf("hidden bulk parent sentinel bytes=%q err=%v; want unchanged", sentinel, err)
	}
	for key, want := range map[string]string{
		"HOME": filepath.Join(root, "home"), "USERPROFILE": filepath.Join(root, "home"),
		"XDG_CONFIG_HOME": filepath.Join(root, "config"), "XDG_DATA_HOME": filepath.Join(root, "data"),
		"XDG_CACHE_HOME": filepath.Join(root, "cache"), "XDG_STATE_HOME": filepath.Join(root, "state"),
		"XDG_RUNTIME_DIR": filepath.Join(root, "runtime"), "TMPDIR": filepath.Join(root, "tmp"),
		"TMP": filepath.Join(root, "tmp"), "TEMP": filepath.Join(root, "tmp"),
	} {
		if got := os.Getenv(key); got != want {
			t.Fatalf("hidden bulk child %s=%q; want isolated path %q", key, got, want)
		}
	}
	if err := validateHiddenBulkEnvironment(root); err != nil {
		t.Fatalf("parent-created isolated child directories must remain private, real, and empty: %v", err)
	}
}

type hiddenBulkBackend struct {
	uiapp.Backend
	mu    sync.Mutex
	calls []models.BulkUpdateModsInput
}

func (b *hiddenBulkBackend) BulkUpdateMods(input models.BulkUpdateModsInput) (*models.LibraryWorkspace, error) {
	workspace, err := b.Backend.BulkUpdateMods(input)
	b.mu.Lock()
	input.ModIDs = append([]string(nil), input.ModIDs...)
	b.calls = append(b.calls, input)
	b.mu.Unlock()
	return workspace, err
}

func (b *hiddenBulkBackend) callSnapshot() []models.BulkUpdateModsInput {
	b.mu.Lock()
	defer b.mu.Unlock()
	calls := append([]models.BulkUpdateModsInput(nil), b.calls...)
	for i := range calls {
		calls[i].ModIDs = append([]string(nil), calls[i].ModIDs...)
	}
	return calls
}

func hiddenBulkDisableJourneyChild(t *testing.T, root, nonce string, scenario hiddenBulkDisableScenario) {
	t.Helper()
	// This private, parent-created tree has no concurrent untrusted writer.
	// Check every predicted write/recovery path before backend startup or archive creation.
	desktopTaskStateDir = filepath.Join(root, "task-state")
	fixtureRoot := filepath.Join(root, "fixture")
	if err := preflightHiddenSelectionFixture(root, fixtureRoot); err != nil {
		t.Fatalf("fresh fixture path/symlink preflight before setup: %v", err)
	}
	if err := requireHiddenSelectionPathWithin(root, desktopTaskStateDir); err != nil {
		t.Fatalf("task state path containment before setup: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(desktopTaskStateDir); err != nil {
		t.Fatalf("task state path must be fresh before setup: %v", err)
	}
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"), filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"), filepath.Join(gameRoot, "BepInEx", "plugins"), libraryRoot, filepath.Join(fixtureRoot, "config", "config.toml")); err != nil {
		t.Fatalf("predicted backend/install/recovery paths before writes: %v", err)
	}
	archivePaths := hiddenBulkArchivePaths(fixtureRoot, scenario)
	if err := validateHiddenSelectionPaths(fixtureRoot, archivePaths); err != nil {
		t.Fatalf("predicted archive paths before writes: %v", err)
	}
	if err := validateHiddenBulkEnvironment(root); err != nil {
		t.Fatalf("parent-created environment setup contract before backend startup: %v", err)
	}

	fixture := testkit.NewEmptyFixtureAt(t, fixtureRoot)
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 || len(workspace.ModsByLibraryID) != 0 {
		t.Fatalf("fresh backend workspace = %+v; want no registered or active library", workspace)
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual backend/install paths after empty startup: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(libraryRoot); err != nil {
		t.Fatalf("actual library root must be fresh before CreateLibrary: %v", err)
	}
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatalf("create child-owned active library: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 {
		t.Fatalf("created workspace = %+v; want one active library", workspace)
	}
	libraryID := *workspace.ActiveLibraryID
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual paths after library creation: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)

	archiveNames := scenario.modNames()
	archives := make([]string, 0, len(archiveNames))
	for label, path := range archivePaths {
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			t.Fatalf("%s must be absent before archive creation: %v", label, err)
		}
	}
	for _, name := range archiveNames {
		archives = append(archives, fixture.WriteArchive(name, "payload.txt"))
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual install and recovery paths immediately before archive installation: %v", err)
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, archivePaths); err != nil {
		t.Fatalf("archive paths immediately before installation: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)
	fixture.InstallArchives(archives...)
	workspace = fixture.Workspace()
	mods := workspace.ModsByLibraryID[libraryID]
	if len(mods) != 3 {
		t.Fatalf("fixture installed %d mods, want three: %+v", len(mods), mods)
	}
	ids := make(map[string]string, len(mods))
	for _, mod := range mods {
		if mod.ID == "" || !slices.Contains(archiveNames, mod.Name) || ids[mod.Name] != "" {
			t.Fatalf("unexpected fixture mod identity: %+v", mod)
		}
		ids[mod.Name] = mod.ID
	}
	for _, name := range archiveNames {
		if ids[name] == "" {
			t.Fatalf("missing installed mod %q: %+v", name, ids)
		}
	}
	if ids[scenario.alphaName] == ids[scenario.betaName] || ids[scenario.alphaName] == ids[scenario.gammaName] || ids[scenario.betaName] == ids[scenario.gammaName] {
		t.Fatalf("fixture mod IDs are not unique: %+v", ids)
	}
	initialEnabled := make(map[string]bool, len(mods))
	for _, mod := range mods {
		initialEnabled[mod.ID] = mod.IsEnabled
		if !mod.IsEnabled {
			t.Fatalf("archive-installed mod %q (ID %s) starts disabled; want all three enabled: %+v", mod.Name, mod.ID, mod)
		}
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual paths after archive installation: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)

	bus := uiapp.NewEventBus()
	backend := &hiddenBulkBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus)}
	completion := make(chan error, 1)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithLibraryCompletionHook(b, eventBus, manage, func(state *screens.LibraryState) {
			state.SetAsyncCompletionHookForTesting(func(operation string, err error) {
				if operation != "bulk" {
					completion <- fmt.Errorf("unexpected Library async completion operation %q", operation)
					return
				}
				completion <- err
			})
		})
	})
	tester := ui.NewTester(RootView(backend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	assertHiddenBulkSelectionCheckboxes(t, tester, scenario, ids, [3]bool{})
	if err := tester.Click("Select " + scenario.alphaName); err != nil {
		t.Fatalf("select alpha: %v; UI=%q", err, tester.Texts())
	}
	if err := tester.Click("Select " + scenario.betaName); err != nil {
		t.Fatalf("select beta: %v; UI=%q", err, tester.Texts())
	}
	assertHiddenBulkSelectionCheckboxes(t, tester, scenario, ids, [3]bool{true, true, false})
	assertHiddenBulkSelectAllState(t, tester, false, true)
	assertHiddenBulkActionsEnabled(t, tester, true)
	assertHiddenSelectionWarning(t, tester, false)
	if err := tester.Click("Search mods"); err != nil {
		t.Fatal(err)
	}
	tester.Type(scenario.filter)
	if scenario.selectAllVisible {
		waitForHiddenBulkFilteredSelection(t, tester, scenario, ids, true, false)
		assertHiddenSelectionWarning(t, tester, true)
		assertHiddenBulkSelectAllState(t, tester, false, true)
		assertHiddenBulkActionsEnabled(t, tester, true)
		if !tester.HasText(scenario.alphaName) || !tester.HasText(scenario.gammaName) || tester.HasText(scenario.betaName) {
			t.Fatalf("Library search should show visible A/C and hide B: %q", tester.Texts())
		}
		if err := tester.Click("Select all visible"); err != nil {
			t.Fatalf("select all filtered A/C: %v; UI=%q", err, tester.Texts())
		}
		waitForHiddenBulkFilteredSelection(t, tester, scenario, ids, true, true)
		assertHiddenBulkSelectAllState(t, tester, true, false)
		assertHiddenSelectionWarning(t, tester, true)
		assertHiddenBulkActionsEnabled(t, tester, true)
		if err := tester.Click("Select all visible"); err != nil {
			t.Fatalf("clear all filtered A/C selections: %v; UI=%q", err, tester.Texts())
		}
		waitForHiddenBulkFilteredSelection(t, tester, scenario, ids, false, false)
		assertHiddenBulkSelectAllState(t, tester, false, false)
	} else {
		waitForHiddenSelectionFilter(t, tester, ids[scenario.alphaName], scenario.alphaName, ids[scenario.betaName], scenario.betaName)
		if !tester.HasText(scenario.alphaName) || tester.HasText(scenario.betaName) || tester.HasText(scenario.gammaName) {
			t.Fatalf("legacy Library search should show only visible A and hide B/C: %q", tester.Texts())
		}
		assertHiddenBulkSelectAllState(t, tester, true, false)
	}
	assertHiddenSelectionWarning(t, tester, true)
	assertHiddenBulkActionsEnabled(t, tester, true)
	if err := tester.Click("Bulk actions"); err != nil {
		t.Fatalf("open production Library bulk actions with hidden selections: %v; UI=%q", err, tester.Texts())
	}
	assertHiddenBulkDisableActionVisible(t, tester)
	if err := tester.Click("Disable selected"); err != nil {
		t.Fatalf("invoke production Disable selected: %v; UI=%q", err, tester.Texts())
	}

	select {
	case err := <-completion:
		if err != nil {
			t.Fatalf("real Library bulk mutation completion hook: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for real Library bulk async completion and root reconciliation")
	}
	calls := backend.callSnapshot()
	if len(calls) != 1 {
		t.Fatalf("real DesktopBackend BulkUpdateMods calls = %+v, want exactly one", calls)
	}
	call := calls[0]
	wantIDs := make([]string, 0, len(scenario.disabledNames))
	for _, name := range scenario.disabledNames {
		wantIDs = append(wantIDs, ids[name])
	}
	slices.Sort(wantIDs)
	gotIDs := append([]string(nil), call.ModIDs...)
	slices.Sort(gotIDs)
	if call.LibraryID != libraryID || call.Action != models.BulkActionDisable || !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("actual forwarded bulk-disable call = %+v, want active library %q, disable, exact scenario IDs %v", call, libraryID, wantIDs)
	}
	finalStates := assertHiddenBulkRootReconciliation(t, bus, libraryID, ids[scenario.alphaName], ids[scenario.betaName], ids[scenario.gammaName], scenario.enabledAfterAction)
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)
	clearDesktopLibrarySearch(t, tester)
	waitForHiddenBulkAllVisibleSelection(t, tester, scenario, ids, scenario.selectedAfterAction)
	assertHiddenSelectionWarning(t, tester, false)
	assertHiddenBulkSelectionCheckboxes(t, tester, scenario, ids, scenario.selectedAfterAction)
	assertHiddenBulkActionsEnabled(t, tester, true)
	assertHiddenBulkEnabledSwitches(t, tester,
		ids[scenario.alphaName], scenario.alphaName, scenario.enabledAfterAction[0],
		ids[scenario.betaName], scenario.betaName, scenario.enabledAfterAction[1],
		ids[scenario.gammaName], scenario.gammaName, scenario.enabledAfterAction[2],
	)
	if got := tester.Texts(); !slices.Contains(got, scenario.alphaName) || !slices.Contains(got, scenario.betaName) || !slices.Contains(got, scenario.gammaName) {
		t.Fatalf("cleared palette does not show all exact archive-installed names: %q", got)
	}
	attempts := bus.SessionState().TaskAttempts()
	if len(attempts) != 0 {
		t.Fatalf("read-only bulk Library journey unexpectedly admitted operation tasks: %+v", attempts)
	}
	result := hiddenBulkDisableResult{
		Version: hiddenBulkResultVersion, Nonce: nonce, Scenario: scenario.id,
		LibraryID: libraryID,
		AlphaName: scenario.alphaName, BetaName: scenario.betaName, GammaName: scenario.gammaName,
		AlphaModID: ids[scenario.alphaName], BetaModID: ids[scenario.betaName], GammaModID: ids[scenario.gammaName],
		AlphaInitiallyEnabled:   initialEnabled[ids[scenario.alphaName]],
		BetaInitiallyEnabled:    initialEnabled[ids[scenario.betaName]],
		GammaInitiallyEnabled:   initialEnabled[ids[scenario.gammaName]],
		AlphaEnabledAfterAction: finalStates[ids[scenario.alphaName]],
		BetaEnabledAfterAction:  finalStates[ids[scenario.betaName]],
		GammaEnabledAfterAction: finalStates[ids[scenario.gammaName]],
		BulkCallLibraryID:       call.LibraryID,
		BulkCallLibraryIDs:      []string{call.LibraryID},
		BulkCallAction:          string(call.Action),
		BulkCallModIDs:          append([]string(nil), call.ModIDs...),
		BulkCallActions:         []string{string(call.Action)},
		BulkCallModIDsByCall:    [][]string{append([]string(nil), call.ModIDs...)},
		BulkCallCount:           len(calls), TaskAttemptCount: len(attempts),
	}
	if err := writeHiddenBulkDisableResult(root, result); err != nil {
		t.Fatalf("write fixed child result after journey assertions: %v", err)
	}
}
