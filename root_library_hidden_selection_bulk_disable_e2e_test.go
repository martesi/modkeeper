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
	root := os.Getenv(hiddenBulkRootEnv)
	if root == "" {
		root = newPrivateE2ERoot(t, "library-hidden-bulk-")
		if err := preflightHiddenBulkParent(root); err != nil {
			t.Fatalf("parent-owned private fixture preflight before writes: %v", err)
		}
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".library-hidden-bulk-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		sentinelPath := filepath.Join(root, "parent-sentinel.txt")
		if err := os.WriteFile(sentinelPath, []byte(hiddenBulkSentinel), 0600); err != nil {
			t.Fatal(err)
		}
		if err := createHiddenBulkEnvironment(root); err != nil {
			t.Fatalf("create isolated child environment: %v", err)
		}
		defer func() {
			info, statErr := os.Lstat(sentinelPath)
			contents, readErr := os.ReadFile(sentinelPath)
			if statErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || readErr != nil || string(contents) != hiddenBulkSentinel {
				t.Errorf("parent sentinel after bounded hidden bulk child = mode %v bytes %q stat %v read %v; want unchanged regular-file bytes", info, contents, statErr, readErr)
			}
		}()
		runHiddenBulkDisableChild(t, root, nonce)
		validateHiddenBulkDisableArtifacts(t, root, nonce)
		return
	}
	nonce := os.Getenv(hiddenBulkNonceEnv)
	validateHiddenBulkDisableChild(t, root, nonce)
	hiddenBulkDisableJourneyChild(t, root, nonce)
}

func runHiddenBulkDisableChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopLibraryDisablesHiddenSelectedMods$", "-test.count=1")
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
		t.Fatalf("bounded hidden bulk-disable child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root hidden bulk-disable child failed: %v\n%s", err, output)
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
	if err != nil || string(sentinel) != hiddenBulkSentinel {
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
	for label, path := range hiddenBulkEnvironmentPaths(root) {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
			t.Fatalf("hidden bulk child %s must be a private real directory at %q: info=%v err=%v", label, path, info, err)
		}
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

func hiddenBulkDisableJourneyChild(t *testing.T, root, nonce string) {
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
	archivePaths := hiddenBulkArchivePaths(fixtureRoot)
	if err := validateHiddenSelectionPaths(fixtureRoot, archivePaths); err != nil {
		t.Fatalf("predicted archive paths before writes: %v", err)
	}
	for label, path := range hiddenBulkEnvironmentPaths(root) {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			t.Fatalf("%s environment path preflight: %v", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			t.Fatalf("%s environment path must be fresh: %v", label, err)
		}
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

	archiveNames := []string{hiddenBulkAlpha, hiddenBulkBeta, hiddenBulkGamma}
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
	if ids[hiddenBulkAlpha] == ids[hiddenBulkBeta] || ids[hiddenBulkAlpha] == ids[hiddenBulkGamma] || ids[hiddenBulkBeta] == ids[hiddenBulkGamma] {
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
	assertHiddenBulkSelectionCheckboxes(t, tester, ids[hiddenBulkAlpha], ids[hiddenBulkBeta], ids[hiddenBulkGamma], false, false, false)
	if err := tester.Click("Select " + hiddenBulkAlpha); err != nil {
		t.Fatalf("select alpha: %v; UI=%q", err, tester.Texts())
	}
	if err := tester.Click("Select " + hiddenBulkBeta); err != nil {
		t.Fatalf("select beta: %v; UI=%q", err, tester.Texts())
	}
	assertHiddenBulkSelectionCheckboxes(t, tester, ids[hiddenBulkAlpha], ids[hiddenBulkBeta], ids[hiddenBulkGamma], true, true, false)
	assertHiddenBulkSelectAllState(t, tester, false, true)
	assertHiddenBulkActionsEnabled(t, tester, true)
	assertHiddenSelectionWarning(t, tester, false)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type(hiddenBulkQuery)
	tester.Key(0, ui.KeyEscape)
	waitForHiddenBulkFilteredSelection(t, tester, ids[hiddenBulkAlpha], ids[hiddenBulkBeta], ids[hiddenBulkGamma], true, false)
	assertHiddenSelectionWarning(t, tester, true)
	assertHiddenBulkSelectAllState(t, tester, false, true)
	assertHiddenBulkActionsEnabled(t, tester, true)
	if !tester.HasText(hiddenBulkAlpha) || !tester.HasText(hiddenBulkGamma) || tester.HasText(hiddenBulkBeta) {
		t.Fatalf("palette filter should show visible A/C and hide B: %q", tester.Texts())
	}
	if err := tester.Click("Select all visible"); err != nil {
		t.Fatalf("select all filtered A/C: %v; UI=%q", err, tester.Texts())
	}
	waitForHiddenBulkFilteredSelection(t, tester, ids[hiddenBulkAlpha], ids[hiddenBulkBeta], ids[hiddenBulkGamma], true, true)
	assertHiddenBulkSelectAllState(t, tester, true, false)
	assertHiddenSelectionWarning(t, tester, true)
	assertHiddenBulkActionsEnabled(t, tester, true)
	if err := tester.Click("Select all visible"); err != nil {
		t.Fatalf("clear all filtered A/C selections: %v; UI=%q", err, tester.Texts())
	}
	waitForHiddenBulkFilteredSelection(t, tester, ids[hiddenBulkAlpha], ids[hiddenBulkBeta], ids[hiddenBulkGamma], false, false)
	assertHiddenBulkSelectAllState(t, tester, false, false)
	assertHiddenSelectionWarning(t, tester, true)
	assertHiddenBulkActionsEnabled(t, tester, true)
	if err := tester.Click("Bulk actions"); err != nil {
		t.Fatalf("open production Library bulk actions with only hidden B selected: %v; UI=%q", err, tester.Texts())
	}
	assertHiddenBulkDisableActionVisible(t, tester)
	if err := tester.Click("Disable selected"); err != nil {
		t.Fatalf("invoke production Disable selected with only hidden B selected: %v; UI=%q", err, tester.Texts())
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
	wantIDs := []string{ids[hiddenBulkBeta]}
	slices.Sort(wantIDs)
	gotIDs := append([]string(nil), call.ModIDs...)
	slices.Sort(gotIDs)
	if call.LibraryID != libraryID || call.Action != models.BulkActionDisable || !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("actual forwarded bulk-disable call = %+v, want active library %q, disable, only hidden B ID %v", call, libraryID, wantIDs)
	}
	finalStates := assertHiddenBulkRootReconciliation(t, bus, libraryID, ids[hiddenBulkAlpha], ids[hiddenBulkBeta], ids[hiddenBulkGamma])
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)
	clearDesktopPaletteLibrarySearch(t, tester)
	waitForHiddenBulkAllVisibleSelection(t, tester, ids[hiddenBulkAlpha], ids[hiddenBulkBeta], ids[hiddenBulkGamma], false, true, false)
	assertHiddenSelectionWarning(t, tester, false)
	assertHiddenBulkSelectionCheckboxes(t, tester, ids[hiddenBulkAlpha], ids[hiddenBulkBeta], ids[hiddenBulkGamma], false, true, false)
	assertHiddenBulkActionsEnabled(t, tester, true)
	assertHiddenBulkEnabledSwitches(t, tester,
		ids[hiddenBulkAlpha], hiddenBulkAlpha, true,
		ids[hiddenBulkBeta], hiddenBulkBeta, false,
		ids[hiddenBulkGamma], hiddenBulkGamma, true,
	)
	if got := tester.Texts(); !slices.Contains(got, hiddenBulkAlpha) || !slices.Contains(got, hiddenBulkBeta) || !slices.Contains(got, hiddenBulkGamma) {
		t.Fatalf("cleared palette does not show all exact archive-installed names: %q", got)
	}
	attempts := bus.SessionState().TaskAttempts()
	if len(attempts) != 0 {
		t.Fatalf("read-only bulk Library journey unexpectedly admitted operation tasks: %+v", attempts)
	}
	result := hiddenBulkDisableResult{
		Version: hiddenBulkResultVersion, Nonce: nonce, LibraryID: libraryID,
		AlphaModID: ids[hiddenBulkAlpha], BetaModID: ids[hiddenBulkBeta], GammaModID: ids[hiddenBulkGamma],
		AlphaInitiallyEnabled:   initialEnabled[ids[hiddenBulkAlpha]],
		BetaInitiallyEnabled:    initialEnabled[ids[hiddenBulkBeta]],
		GammaInitiallyEnabled:   initialEnabled[ids[hiddenBulkGamma]],
		AlphaEnabledAfterAction: finalStates[ids[hiddenBulkAlpha]],
		BetaEnabledAfterAction:  finalStates[ids[hiddenBulkBeta]],
		GammaEnabledAfterAction: finalStates[ids[hiddenBulkGamma]],
		BulkCallLibraryID:       call.LibraryID,
		BulkCallAction:          string(call.Action),
		BulkCallModIDs:          append([]string(nil), call.ModIDs...),
		BulkCallCount:           len(calls), TaskAttemptCount: len(attempts),
	}
	if err := writeHiddenBulkDisableResult(root, result); err != nil {
		t.Fatalf("write fixed child result after journey assertions: %v", err)
	}
}
