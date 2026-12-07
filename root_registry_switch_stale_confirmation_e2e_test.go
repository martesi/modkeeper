//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestHeadlessProductionDesktopRootRegistryConfirmStaleIncompatibleVersionAfterLibrarySwitch(t *testing.T) {
	root := os.Getenv(registrySwitchStaleRootEnv)
	if root == "" {
		root = newPrivateE2ERoot(t, "registry-switch-stale-confirmation-")
		if err := preflightRegistrySwitchStaleParent(root); err != nil {
			t.Fatalf("fresh private Registry-switch fixture preflight: %v", err)
		}
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := writeRegistrySwitchStalePrivateFile(filepath.Join(root, registrySwitchStaleMarker), []byte(nonce)); err != nil {
			t.Fatalf("write parent nonce marker: %v", err)
		}
		if err := writeRegistrySwitchStalePrivateFile(filepath.Join(root, "parent-sentinel.txt"), []byte(registrySwitchStaleSentinel)); err != nil {
			t.Fatalf("write parent sentinel: %v", err)
		}
		defer assertRegistrySwitchStaleSentinel(t, root)
		if err := createRegistrySwitchStaleEnvironment(root); err != nil {
			t.Fatalf("create isolated child environment: %v", err)
		}
		runRegistrySwitchStaleChild(t, root, nonce)
		verifyRegistrySwitchStaleArtifacts(t, root, nonce)
		return
	}
	nonce := os.Getenv(registrySwitchStaleNonceEnv)
	if err := validateRegistrySwitchStaleSandbox(root, nonce); err != nil {
		t.Fatal(err)
	}
	registrySwitchStaleJourneyChild(t, root, nonce)
}

func runRegistrySwitchStaleChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), registrySwitchStaleChildLimit)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopRootRegistryConfirmStaleIncompatibleVersionAfterLibrarySwitch$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, registrySwitchStaleEnvironmentTag) || registrySwitchStaleIsolatedEnvironmentKey(key) {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, registrySwitchStaleEnvironment(root)...)
	cmd.Env = append(cmd.Env, registrySwitchStaleRootEnv+"="+root, registrySwitchStaleNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Registry-switch stale-confirmation child exceeded %s: %v\n%s", registrySwitchStaleChildLimit, ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root Registry-switch stale-confirmation child failed: %v\n%s", err, output)
	}
}

func registrySwitchStaleJourneyChild(t *testing.T, root, nonce string) {
	t.Helper()
	fixtureRoot := filepath.Join(root, "fixture")
	alphaGameRoot := filepath.Join(fixtureRoot, "game")
	betaGameRoot := filepath.Join(fixtureRoot, "game-beta")
	alphaLibraryRoot := filepath.Join(fixtureRoot, "libraries", "alpha")
	betaLibraryRoot := filepath.Join(fixtureRoot, "libraries", "beta")
	configPath := filepath.Join(fixtureRoot, "config", "config.toml")
	predictedPaths := registrySwitchStaleFixturePaths(fixtureRoot, alphaGameRoot, betaGameRoot, configPath, alphaLibraryRoot, betaLibraryRoot)
	if err := validateHiddenSelectionPaths(root, predictedPaths); err != nil {
		t.Fatalf("predicted game, config, library, recovery, and archive paths before backend writes: %v", err)
	}
	for label, path := range predictedPaths {
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			t.Fatalf("predicted %s must be fresh before backend startup: %v", label, err)
		}
	}
	if err := requireFreshHiddenSelectionRoot(filepath.Join(root, "task-state")); err != nil {
		t.Fatalf("isolated task state must be fresh before root setup: %v", err)
	}
	if err := registrySwitchStaleAssertSentinel(root); err != nil {
		t.Fatalf("parent sentinel before backend setup: %v", err)
	}
	previousTaskStateDir := desktopTaskStateDir
	desktopTaskStateDir = filepath.Join(root, "task-state")
	t.Cleanup(func() { desktopTaskStateDir = previousTaskStateDir })

	fixture := testkit.NewEmptyFixtureAt(t, fixtureRoot)
	if fixture.Env.GameRoot != alphaGameRoot || fixture.ConfigPath != configPath {
		t.Fatalf("real backend fixture paths game/config=%q/%q; want private Alpha paths %q/%q", fixture.Env.GameRoot, fixture.ConfigPath, alphaGameRoot, configPath)
	}
	actualPaths := registrySwitchStaleFixturePaths(fixtureRoot, fixture.Env.GameRoot, betaGameRoot, fixture.ConfigPath, alphaLibraryRoot, betaLibraryRoot)
	if err := validateHiddenSelectionPaths(fixtureRoot, actualPaths); err != nil {
		t.Fatalf("actual Alpha startup and predicted Beta/library/recovery paths after empty backend startup: %v", err)
	}
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 || len(workspace.ModsByLibraryID) != 0 {
		t.Fatalf("empty real backend workspace=%+v; want no active or registered library", workspace)
	}
	createRegistrySwitchStaleBetaGame(t, fixtureRoot, betaGameRoot)
	if err := validateHiddenSelectionPaths(fixtureRoot, actualPaths); err != nil {
		t.Fatalf("both actual game roots and predicted library/recovery paths before library creation: %v", err)
	}
	for label, path := range map[string]string{"Alpha library": alphaLibraryRoot, "Beta library": betaLibraryRoot} {
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			t.Fatalf("%s root must be fresh before CreateLibrary: %v", label, err)
		}
	}
	if err := activationSelectionRecoveryClean(filepath.Join(alphaGameRoot, ".mod_keeper")); err != nil {
		t.Fatalf("Alpha game recovery paths before CreateLibrary: %v", err)
	}
	if err := activationSelectionRecoveryClean(filepath.Join(betaGameRoot, ".mod_keeper")); err != nil {
		t.Fatalf("Beta game recovery paths before CreateLibrary: %v", err)
	}

	alphaName, betaName := registrySwitchStaleAlphaName, registrySwitchStaleBetaName
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: alphaGameRoot, LibraryRoot: &alphaLibraryRoot, Name: &alphaName}); err != nil {
		t.Fatalf("create real empty Alpha library: %v", err)
	}
	workspace = fixture.Workspace()
	alphaID := registrySwitchStaleRequireLibrary(t, workspace, registrySwitchStaleAlphaName)
	if workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != alphaID || len(workspace.ModsByLibraryID[alphaID]) != 0 {
		t.Fatalf("fresh Alpha workspace after creation=%+v; want empty active Alpha", workspace)
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, actualPaths); err != nil {
		t.Fatalf("actual paths before Beta creation: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(betaLibraryRoot); err != nil {
		t.Fatalf("Beta library root must remain fresh before CreateLibrary: %v", err)
	}
	if err := activationSelectionRecoveryClean(alphaLibraryRoot); err != nil {
		t.Fatalf("Alpha library recovery paths before Beta creation: %v", err)
	}
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: betaGameRoot, LibraryRoot: &betaLibraryRoot, Name: &betaName}); err != nil {
		t.Fatalf("create real empty Beta library: %v", err)
	}
	workspace = fixture.Workspace()
	betaID := registrySwitchStaleRequireLibrary(t, workspace, registrySwitchStaleBetaName)
	registrySwitchStaleAssertWorkspace(t, workspace, betaID, alphaID, betaID, alphaGameRoot, betaGameRoot, alphaLibraryRoot, betaLibraryRoot)
	if alphaID == betaID {
		t.Fatalf("Alpha and Beta received the same library ID %q", alphaID)
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, actualPaths); err != nil {
		t.Fatalf("actual paths before setup activation/recovery: %v", err)
	}
	activationPaths := registrySwitchStaleActivationPaths(fixtureRoot, alphaGameRoot, betaGameRoot, configPath, alphaLibraryRoot, betaLibraryRoot, alphaID, betaID)
	if err := validateRegistrySwitchStaleActivationTarget(activationPaths, alphaID); err != nil {
		t.Fatalf("Alpha recovery preflight immediately before setup activation: %v", err)
	}
	if _, err := fixture.App.ActivateLibrary(models.ActivateLibraryInput{LibraryID: alphaID}); err != nil {
		t.Fatalf("activate Alpha through the real backend before the UI journey: %v", err)
	}
	workspace = fixture.Workspace()
	registrySwitchStaleAssertWorkspace(t, workspace, alphaID, alphaID, betaID, alphaGameRoot, betaGameRoot, alphaLibraryRoot, betaLibraryRoot)
	assertRegistrySwitchStaleRecoveryClean(t, activationPaths)

	forgeServer, forgeFixture := newRegistrySwitchStaleForgeServer()
	defer forgeServer.Close()
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = forgeServer.URL
	settings.WarnIncompatibleForgeInstall = true
	saved, err := fixture.App.SaveSettings(settings)
	if err != nil {
		t.Fatalf("configure local Forge fault fixture and warning preference: %v", err)
	}
	if saved.ForgeEndpoint != forgeServer.URL || !saved.WarnIncompatibleForgeInstall {
		t.Fatalf("saved Registry test settings endpoint/warning=%q/%t; want local Forge and warning enabled", saved.ForgeEndpoint, saved.WarnIncompatibleForgeInstall)
	}
	if err := fixture.App.Library.WaitForInitialLoad(); err != nil {
		t.Fatalf("wait for real backend initial load: %v", err)
	}

	bus := uiapp.NewEventBus()
	backend := &registrySwitchStaleBackend{
		Backend:      uiapp.NewDesktopBackend(fixture.App, bus),
		paths:        activationPaths,
		activationCh: make(chan registrySwitchStaleForwardedActivation, 2),
	}
	var registryState *screens.RegistryState
	completions := make(chan registrySwitchStaleManageCompletion, 2)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithHooks(b, eventBus, manage,
			func(state *screens.RegistryState) { registryState = state }, nil, nil,
			func(state *screens.ManageLibraryState) {
				state.SetAsyncCompletionHookForTesting(func(operation string, err error) {
					completions <- registrySwitchStaleManageCompletion{operation: operation, err: err}
				})
			},
		)
	})
	t.Cleanup(func() { uiapp.RegisterRootScreens(desktopRootScreens) })
	tester := ui.NewTester(RootView(backend, bus), 1200, 800)
	defer func() {
		if registryState != nil {
			if err := registrySwitchStaleDrainRegistry(registryState); err != nil {
				t.Errorf("Registry async work did not drain before the local Forge fixture closed: %v", err)
			}
		}
	}()
	waitForDesktopRootWorkspace(t, tester, bus)
	registrySwitchStaleAssertWorkspace(t, bus.SessionState().Workspace(), alphaID, alphaID, betaID, alphaGameRoot, betaGameRoot, alphaLibraryRoot, betaLibraryRoot)
	if err := tester.Click("Registry"); err != nil {
		t.Fatalf("open production Registry route: %v; UI=%q", err, tester.Texts())
	}
	if err := tester.Click("Search Forge"); err != nil {
		t.Fatalf("focus production Registry search: %v; UI=%q", err, tester.Texts())
	}
	tester.Type(registrySwitchStaleQuery)
	if !waitForDesktopRootText(t, tester, registrySwitchStaleAddonName) {
		t.Fatalf("local Forge add-on result did not appear: UI=%q requests=%+v", tester.Texts(), forgeFixture.snapshot())
	}
	if registryState == nil {
		t.Fatal("production Registry state was not observed")
	}
	if err := registrySwitchStaleDrainRegistry(registryState); err != nil {
		t.Fatalf("drain Registry search work: %v", err)
	}
	if err := registrySwitchStaleAssertAddonState(registryState, false); err != nil {
		t.Fatalf("exact local add-on search result: %v", err)
	}
	if err := tester.Click(registrySwitchStaleAddonName); err != nil {
		t.Fatalf("open exact local add-on inspector: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, registrySwitchStaleAddonDetail) || !waitForDesktopRootText(t, tester, "Install "+registrySwitchStaleVersion) {
		t.Fatalf("exact add-on inspector/version did not render: UI=%q requests=%+v", tester.Texts(), forgeFixture.snapshot())
	}
	if err := registrySwitchStaleDrainRegistry(registryState); err != nil {
		t.Fatalf("drain Registry detail/version requests: %v", err)
	}
	if err := registrySwitchStaleAssertAddonState(registryState, true); err != nil {
		t.Fatalf("exact loaded add-on and version identity: %v", err)
	}
	if err := registrySwitchStaleAssertAddonInspector(tester.AccessAll()); err != nil {
		t.Fatalf("exact add-on inspector is not visibly associated with the result: %v", err)
	}
	workspace = fixture.Workspace()
	registrySwitchStaleAssertWorkspace(t, workspace, alphaID, alphaID, betaID, alphaGameRoot, betaGameRoot, alphaLibraryRoot, betaLibraryRoot)
	if err := tester.Click("Install " + registrySwitchStaleVersion); err != nil {
		t.Fatalf("select injected incompatible add-on version: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, registrySwitchStaleWarning) {
		t.Fatalf("Alpha incompatible-version warning did not appear; confirm guard was not verified: UI=%q", tester.Texts())
	}
	if err := registrySwitchStaleAssertWarningState(registryState, alphaID); err != nil {
		t.Fatalf("Alpha warning does not retain the exact add-on/version action: %v", err)
	}
	if err := registrySwitchStaleAssertWarningAccess(tester.AccessAll()); err != nil {
		t.Fatalf("Alpha warning and its Install anyway control are not visibly associated: %v", err)
	}
	if err := validateRegistrySwitchStaleForgeRequests(forgeFixture.snapshot()); err != nil {
		t.Fatalf("local Forge did not prove the filtered real add-on flow: %v", err)
	}

	registrySwitchStaleCloseSearchPaletteIfOpen(t, tester)
	registrySwitchStaleClickAccess(t, tester, ui.RoleButton, "Library")
	if !waitForDesktopRootText(t, tester, "Manage Library") {
		t.Fatalf("production Library route did not expose Manage Library: UI=%q", tester.Texts())
	}
	if tester.HasText(registrySwitchStaleWarning) {
		t.Fatalf("Registry warning leaked onto the Library route: UI=%q", tester.Texts())
	}
	if err := registrySwitchStaleAssertWarningState(registryState, alphaID); err != nil {
		t.Fatalf("Alpha warning state changed while navigating to Library: %v", err)
	}
	registrySwitchStaleClickAccess(t, tester, ui.RoleButton, "Manage Library")
	registrySwitchStaleClickAccess(t, tester, ui.RoleTab, registrySwitchStaleBetaName)
	profile, err := registrySwitchStaleUniqueAccessNode(tester.AccessAll(), ui.RoleTab, registrySwitchStaleBetaName)
	if err != nil || !profile.Selected {
		t.Fatalf("Manage Beta profile=%+v err=%v; want selected tab", profile, err)
	}
	activate, err := registrySwitchStaleUniqueAccessNode(tester.AccessAll(), ui.RoleButton, "Activate "+registrySwitchStaleBetaName)
	if err != nil || activate.Disabled || activate.Offscreen {
		t.Fatalf("Manage Beta activation control=%+v err=%v; want enabled visible button", activate, err)
	}
	if err := validateRegistrySwitchStaleActivationTarget(activationPaths, betaID); err != nil {
		t.Fatalf("Beta recovery/path preflight immediately before real Manage activation: %v", err)
	}
	registrySwitchStaleClickAccess(t, tester, ui.RoleButton, "Activate "+registrySwitchStaleBetaName)
	forwarded := awaitRegistrySwitchStaleActivation(t, backend.activationCh, betaID)
	if forwarded.err != nil {
		t.Fatalf("real Beta activation failed after recovery preflight: %v", forwarded.err)
	}
	registrySwitchStaleAssertWorkspace(t, forwarded.workspace, betaID, alphaID, betaID, alphaGameRoot, betaGameRoot, alphaLibraryRoot, betaLibraryRoot)
	completion := awaitRegistrySwitchStaleManageCompletion(t, completions)
	if completion.err != nil {
		t.Fatalf("Manage Beta activation completion after invalidation: %v", completion.err)
	}
	if !waitForDesktopRootText(t, tester, "Activated") {
		t.Fatalf("Manage did not render Beta as activated after completion: UI=%q", tester.Texts())
	}
	activate, err = registrySwitchStaleUniqueAccessNode(tester.AccessAll(), ui.RoleButton, "Activate "+registrySwitchStaleBetaName)
	if err != nil || !activate.Disabled || activate.Offscreen {
		t.Fatalf("completed Manage Beta activation control=%+v err=%v; want disabled visible Activated action", activate, err)
	}
	registrySwitchStaleAssertWorkspace(t, bus.SessionState().Workspace(), betaID, alphaID, betaID, alphaGameRoot, betaGameRoot, alphaLibraryRoot, betaLibraryRoot)
	registrySwitchStaleClickAccess(t, tester, ui.RoleButton, "Close manage library")
	if _, dialogOpen := tester.AccessByRole(ui.RoleDialog, ""); dialogOpen {
		t.Fatalf("Manage dialog remained open after its explicit close action: UI=%q", tester.Texts())
	}
	if _, closeStillVisible := tester.AccessByRole(ui.RoleButton, "Close manage library"); closeStillVisible {
		t.Fatalf("Manage close control remained visible after closing the dialog: UI=%q", tester.Texts())
	}
	if _, err := registrySwitchStaleUniqueAccessNode(tester.AccessAll(), ui.RoleButton, "Manage Library"); err != nil {
		t.Fatalf("Manage did not return to the Library route after closing: %v; UI=%q", err, tester.Texts())
	}
	registrySwitchStaleClickAccess(t, tester, ui.RoleButton, "Registry")
	if !waitForDesktopRootText(t, tester, registrySwitchStaleAddonDetail) {
		t.Fatalf("return to Registry inspector after Beta activation: UI=%q", tester.Texts())
	}
	if !tester.HasText(registrySwitchStaleWarning) || !tester.HasText("Install anyway") {
		t.Fatalf("stale warning is absent after returning to Registry on Beta; confirm guard was not verified: UI=%q", tester.Texts())
	}
	if err := registrySwitchStaleAssertAddonState(registryState, true); err != nil {
		t.Fatalf("Beta Registry view no longer shows the exact fresh add-on/version inspector; confirm guard was not verified: %v", err)
	}
	if err := registrySwitchStaleAssertAddonInspector(tester.AccessAll()); err != nil {
		t.Fatalf("exact add-on inspector/version is not visibly retained on Beta; confirm guard was not verified: %v", err)
	}
	if err := registrySwitchStaleAssertWarningState(registryState, alphaID); err != nil {
		t.Fatalf("Beta Registry view no longer retains Alpha's exact warning action; confirm guard was not verified: %v", err)
	}
	if err := registrySwitchStaleAssertWarningAccess(tester.AccessAll()); err != nil {
		t.Fatalf("Beta warning and associated confirmation control are not visible: %v", err)
	}
	betaWorkspaceBeforeConfirm := fixture.Workspace()
	registrySwitchStaleAssertWorkspace(t, betaWorkspaceBeforeConfirm, betaID, alphaID, betaID, alphaGameRoot, betaGameRoot, alphaLibraryRoot, betaLibraryRoot)
	if !reflect.DeepEqual(registrySwitchStaleComparableWorkspace(bus.SessionState().Workspace()), registrySwitchStaleComparableWorkspace(betaWorkspaceBeforeConfirm)) {
		t.Fatalf("root session after returning to Registry differs from exact active Beta backend workspace: session=%+v backend=%+v", bus.SessionState().Workspace(), betaWorkspaceBeforeConfirm)
	}
	registrySwitchStaleClickAccess(t, tester, ui.RoleButton, "Install anyway")
	if !waitForRegistrySwitchStaleWarningDismissal(tester) {
		t.Fatalf("Beta confirmation click did not dismiss the stale warning: UI=%q", tester.Texts())
	}
	if registryState.ConfirmIncompatible || registryState.SelectedVersion != nil {
		t.Fatalf("stale warning state after confirmation: confirm=%t selected=%+v; want closed and cleared", registryState.ConfirmIncompatible, registryState.SelectedVersion)
	}
	if err := registrySwitchStaleDrainRegistry(registryState); err != nil {
		t.Fatalf("drain Registry async work after stale confirmation: %v", err)
	}
	fixture.App.Library.Wait()
	if err := registrySwitchStaleDrainRegistry(registryState); err != nil {
		t.Fatalf("drain Registry async work after backend tasks settle: %v", err)
	}
	if err := validateRegistrySwitchStaleForgeRequests(forgeFixture.snapshot()); err != nil {
		t.Fatalf("local Forge request ledger after confirmation: %v", err)
	}
	archiveRequests := registrySwitchStaleArchiveRequestCount(forgeFixture.snapshot())
	if archiveRequests != 0 {
		t.Fatalf("stale confirmation triggered %d local Forge archive requests", archiveRequests)
	}
	activationCount, forgeDownloads, archiveInstalls := backend.counts()
	if activationCount != 1 || forgeDownloads != 0 || archiveInstalls != 0 {
		t.Fatalf("forwarded backend submissions: ActivateLibrary=%d ForgeDownloadVersion=%d InstallModArchives=%d; want exactly one Beta activation and zero install submissions", activationCount, forgeDownloads, archiveInstalls)
	}
	if attempts := bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("stale confirmation admitted root task attempts after async work drained: %+v", attempts)
	}
	finalWorkspace := fixture.Workspace()
	registrySwitchStaleAssertWorkspace(t, finalWorkspace, betaID, alphaID, betaID, alphaGameRoot, betaGameRoot, alphaLibraryRoot, betaLibraryRoot)
	if !reflect.DeepEqual(registrySwitchStaleComparableWorkspace(finalWorkspace), registrySwitchStaleComparableWorkspace(betaWorkspaceBeforeConfirm)) ||
		!reflect.DeepEqual(registrySwitchStaleComparableWorkspace(bus.SessionState().Workspace()), registrySwitchStaleComparableWorkspace(betaWorkspaceBeforeConfirm)) {
		t.Fatalf("stale confirmation changed the exact Beta workspace: before=%+v backend=%+v session=%+v", betaWorkspaceBeforeConfirm, finalWorkspace, bus.SessionState().Workspace())
	}
	if err := assertRegistrySwitchStaleRecoveryCleanError(activationPaths); err != nil {
		t.Fatalf("recovery artifacts after the read-only confirmation: %v", err)
	}
	if err := validateRegistrySwitchStaleForgeRequests(forgeFixture.snapshot()); err != nil {
		t.Fatalf("final local Forge request proof: %v", err)
	}
	result := registrySwitchStaleChildResult{
		Version: registrySwitchStaleResultVersion, Nonce: nonce,
		AlphaLibraryID: alphaID, BetaLibraryID: betaID, FinalActiveLibraryID: betaID,
		AddonID: registrySwitchStaleAddonID, AddonGUID: registrySwitchStaleAddonGUID,
		VersionID: registrySwitchStaleVersionID, VersionName: registrySwitchStaleVersion,
		WarningVisibleOnAlpha: true, WarningRetainedOnBeta: true, ConfirmClickedOnBeta: true,
		WarningDismissed: true, RootSessionBetaAfterReturn: true, LocalForgeConfigured: true,
		SPTFilteredVersionObserved: true, ManageActivationCount: activationCount,
		ManageActivationLibraryID: betaID, ForgeDownloadSubmissions: forgeDownloads,
		InstallModArchivesSubmissions: archiveInstalls, ArchiveRequests: archiveRequests,
		TaskAttemptsAfterDrain: 0,
	}
	if err := writeRegistrySwitchStaleChildResult(root, result); err != nil {
		t.Fatalf("write fixed nonce-bound child result after all assertions: %v", err)
	}
}
