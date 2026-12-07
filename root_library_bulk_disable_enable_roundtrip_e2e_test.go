//go:build e2e && !server

package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestHeadlessProductionDesktopLibraryBulkDisableThenEnable(t *testing.T) {
	scenario, ok := hiddenBulkScenarioForID(hiddenBulkScenarioRoundTripID)
	if !ok {
		t.Fatal("bulk disable/enable roundtrip scenario is not registered")
	}
	runHiddenBulkDisableScenario(t, scenario)
}

func hiddenBulkDisableEnableJourneyChild(t *testing.T, root, nonce string, scenario hiddenBulkDisableScenario) {
	t.Helper()
	desktopTaskStateDir = filepath.Join(root, "task-state")
	fixtureRoot := filepath.Join(root, "fixture")
	if err := preflightHiddenSelectionFixture(root, fixtureRoot); err != nil {
		t.Fatalf("fixture path/symlink preflight before writes: %v", err)
	}
	if err := requireHiddenSelectionPathWithin(root, desktopTaskStateDir); err != nil {
		t.Fatalf("task-state path containment: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(desktopTaskStateDir); err != nil {
		t.Fatalf("task-state path must be fresh: %v", err)
	}
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	configPath := filepath.Join(fixtureRoot, "config", "config.toml")
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"),
		filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"),
		filepath.Join(gameRoot, "BepInEx", "plugins"), libraryRoot, configPath,
	); err != nil {
		t.Fatalf("predicted game, library, install, recovery, and config paths: %v", err)
	}
	archivePaths := hiddenBulkArchivePaths(fixtureRoot, scenario)
	if err := validateHiddenSelectionPaths(fixtureRoot, archivePaths); err != nil {
		t.Fatalf("predicted archive paths: %v", err)
	}
	for label, path := range archivePaths {
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			t.Fatalf("%s must be absent before archive creation: %v", label, err)
		}
	}
	if err := validateHiddenBulkEnvironment(root); err != nil {
		t.Fatalf("isolated child environment setup contract before backend startup: %v", err)
	}
	fixture := testkit.NewEmptyFixtureAt(t, fixtureRoot)
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 || len(workspace.ModsByLibraryID) != 0 {
		t.Fatalf("fresh real-backend workspace = %+v; want no registered or active library", workspace)
	}
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir,
		fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath,
	); err != nil {
		t.Fatalf("actual backend/install paths after empty startup: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(libraryRoot); err != nil {
		t.Fatalf("library root must be fresh before creation: %v", err)
	}
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatalf("create child-owned active library: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 {
		t.Fatalf("workspace after library creation = %+v; want one active library", workspace)
	}
	libraryID := *workspace.ActiveLibraryID
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir,
		fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath,
	); err != nil {
		t.Fatalf("actual paths after library creation: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)

	archives := make([]string, 0, len(scenario.modNames()))
	for _, name := range scenario.modNames() {
		archives = append(archives, fixture.WriteArchive(name, "payload.txt"))
	}
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir,
		fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath,
	); err != nil {
		t.Fatalf("actual install and recovery paths immediately before archive installation: %v", err)
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, archivePaths); err != nil {
		t.Fatalf("archive paths immediately before installation: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)
	installCursor := fixture.Events.Cursor()
	if _, err := fixture.App.InstallModArchives(models.InstallModArchivesInput{
		TaskID: "bulk-disable-enable-install", LibraryID: libraryID, ArchivePaths: archives,
	}); err != nil {
		t.Fatalf("start real disposable archive installation: %v", err)
	}
	fixture.WaitForWorkspaceEventAfter(installCursor, models.WorkspaceEventModInstallCompleted, "bulk-disable-enable-install", libraryID)
	ids := assertBulkRoundTripInstalledMods(t, fixture.Workspace(), libraryID, scenario)
	assertBulkRoundTripPersistedManifest(t, fixtureRoot, libraryRoot, libraryID, scenario, ids, true)
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir,
		fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath,
	); err != nil {
		t.Fatalf("actual install and recovery paths after archive installation: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)

	bus := uiapp.NewEventBus()
	backend := &hiddenBulkBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus)}
	completions := make(chan error, 2)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithLibraryCompletionHook(b, eventBus, manage, func(state *screens.LibraryState) {
			state.SetAsyncCompletionHookForTesting(func(operation string, err error) {
				if operation != "bulk" {
					completions <- fmt.Errorf("unexpected Library async completion operation %q", operation)
					return
				}
				completions <- err
			})
		})
	})
	t.Cleanup(func() { uiapp.RegisterRootScreens(desktopRootScreens) })
	tester := ui.NewTester(RootView(backend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)

	if err := tester.Click("Select all visible"); err != nil {
		t.Fatalf("select all archive-installed mods in production Library: %v; UI=%q", err, tester.Texts())
	}
	assertHiddenBulkSelectionCheckboxes(t, tester, scenario, ids, [3]bool{true, true, true})
	assertHiddenBulkSelectAllState(t, tester, true, false)
	assertHiddenBulkActionsEnabled(t, tester, true)
	clickHiddenBulkRoundTripAction(t, tester, "Disable selected")
	awaitHiddenBulkRoundTripCompletion(t, completions, "disable")
	assertHiddenBulkRoundTripCalls(t, backend.callSnapshot(), libraryID, ids, scenario, []models.BulkAction{models.BulkActionDisable})
	assertHiddenBulkRootReconciliation(t, bus, libraryID, ids[scenario.alphaName], ids[scenario.betaName], ids[scenario.gammaName], [3]bool{false, false, false})
	assertBulkRoundTripWorkspace(t, "production root workspace after disable", bus.SessionState().Workspace(), libraryID, scenario, ids, false)
	assertBulkRoundTripWorkspace(t, "backend workspace after disable", fixture.Workspace(), libraryID, scenario, ids, false)
	assertBulkRoundTripPersistedManifest(t, fixtureRoot, libraryRoot, libraryID, scenario, ids, false)
	waitForHiddenBulkEnabledSwitches(t, tester, scenario, ids, false)
	assertHiddenBulkSelectionCheckboxes(t, tester, scenario, ids, [3]bool{true, true, true})

	clickHiddenBulkRoundTripAction(t, tester, "Enable selected")
	awaitHiddenBulkRoundTripCompletion(t, completions, "enable")
	assertHiddenBulkRoundTripCalls(t, backend.callSnapshot(), libraryID, ids, scenario, []models.BulkAction{models.BulkActionDisable, models.BulkActionEnable})
	assertHiddenBulkRootReconciliation(t, bus, libraryID, ids[scenario.alphaName], ids[scenario.betaName], ids[scenario.gammaName], [3]bool{true, true, true})
	assertBulkRoundTripWorkspace(t, "production root workspace after enable", bus.SessionState().Workspace(), libraryID, scenario, ids, true)
	assertBulkRoundTripWorkspace(t, "backend workspace after enable", fixture.Workspace(), libraryID, scenario, ids, true)
	assertBulkRoundTripPersistedManifest(t, fixtureRoot, libraryRoot, libraryID, scenario, ids, true)
	waitForHiddenBulkEnabledSwitches(t, tester, scenario, ids, true)
	assertHiddenBulkSelectionCheckboxes(t, tester, scenario, ids, [3]bool{true, true, true})
	if attempts := bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("bulk Library roundtrip unexpectedly admitted operation tasks: %+v", attempts)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)
	calls := backend.callSnapshot()
	result := hiddenBulkDisableResult{
		Version: hiddenBulkResultVersion, Nonce: nonce, Scenario: scenario.id,
		LibraryID: libraryID,
		AlphaName: scenario.alphaName, BetaName: scenario.betaName, GammaName: scenario.gammaName,
		AlphaModID: ids[scenario.alphaName], BetaModID: ids[scenario.betaName], GammaModID: ids[scenario.gammaName],
		AlphaInitiallyEnabled: true, BetaInitiallyEnabled: true, GammaInitiallyEnabled: true,
		AlphaEnabledAfterAction: true, BetaEnabledAfterAction: true, GammaEnabledAfterAction: true,
		EnabledAfterDisable:  []bool{false, false, false},
		BulkCallLibraryID:    calls[0].LibraryID,
		BulkCallLibraryIDs:   []string{calls[0].LibraryID, calls[1].LibraryID},
		BulkCallAction:       string(calls[0].Action),
		BulkCallModIDs:       append([]string(nil), calls[0].ModIDs...),
		BulkCallActions:      []string{string(calls[0].Action), string(calls[1].Action)},
		BulkCallModIDsByCall: [][]string{append([]string(nil), calls[0].ModIDs...), append([]string(nil), calls[1].ModIDs...)},
		BulkCallCount:        len(calls), TaskAttemptCount: 0,
	}
	if err := writeHiddenBulkDisableResult(root, result); err != nil {
		t.Fatalf("write fixed child result after roundtrip assertions: %v", err)
	}
}

func assertBulkRoundTripInstalledMods(t *testing.T, workspace *models.LibraryWorkspace, libraryID string, scenario hiddenBulkDisableScenario) map[string]string {
	t.Helper()
	if workspace == nil || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != libraryID || len(workspace.Libraries) != 1 {
		t.Fatalf("installed workspace active library=%v; want %q", workspace, libraryID)
	}
	mods := workspace.ModsByLibraryID[libraryID]
	if len(mods) != 3 {
		t.Fatalf("real archive install produced %d mods; want three: %+v", len(mods), mods)
	}
	ids := make(map[string]string, len(mods))
	seenIDs := make(map[string]bool, len(mods))
	for _, mod := range mods {
		if mod.LibraryID != libraryID || mod.ID == "" || !slices.Contains(scenario.modNames(), mod.Name) || ids[mod.Name] != "" || seenIDs[mod.ID] || !mod.IsEnabled {
			t.Fatalf("unexpected real archive-installed mod identity/state: %+v", mod)
		}
		ids[mod.Name] = mod.ID
		seenIDs[mod.ID] = true
	}
	for _, name := range scenario.modNames() {
		if ids[name] == "" {
			t.Fatalf("missing exact archive-installed mod %q: %+v", name, ids)
		}
	}
	return ids
}

func assertHiddenBulkRoundTripCalls(t *testing.T, calls []models.BulkUpdateModsInput, libraryID string, ids map[string]string, scenario hiddenBulkDisableScenario, actions []models.BulkAction) {
	t.Helper()
	if len(calls) != len(actions) {
		t.Fatalf("production DesktopBackend bulk calls=%+v; want %d calls", calls, len(actions))
	}
	wantIDs := []string{ids[scenario.alphaName], ids[scenario.betaName], ids[scenario.gammaName]}
	slices.Sort(wantIDs)
	for index, call := range calls {
		gotIDs := append([]string(nil), call.ModIDs...)
		slices.Sort(gotIDs)
		if call.LibraryID != libraryID || call.Action != actions[index] || !slices.Equal(gotIDs, wantIDs) {
			t.Fatalf("production DesktopBackend bulk call %d=%+v; want library %q, action %q, exact IDs %v", index, call, libraryID, actions[index], wantIDs)
		}
	}
}

func assertBulkRoundTripWorkspace(t *testing.T, label string, workspace *models.LibraryWorkspace, libraryID string, scenario hiddenBulkDisableScenario, ids map[string]string, enabled bool) {
	t.Helper()
	if workspace == nil || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != libraryID || len(workspace.Libraries) != 1 {
		t.Fatalf("%s active workspace=%+v; want exactly active library %q", label, workspace, libraryID)
	}
	mods := workspace.ModsByLibraryID[libraryID]
	if len(mods) != 3 {
		t.Fatalf("%s contains %d mods; want exact three: %+v", label, len(mods), mods)
	}
	seen := make(map[string]models.ModSummary, len(mods))
	for _, mod := range mods {
		if mod.ID == "" || seen[mod.ID].ID != "" {
			t.Fatalf("%s contains empty or duplicate mod ID: %+v", label, mod)
		}
		seen[mod.ID] = mod
	}
	for _, name := range scenario.modNames() {
		mod, found := seen[ids[name]]
		if !found || mod.LibraryID != libraryID || mod.Name != name || mod.IsEnabled != enabled {
			t.Fatalf("%s mod ID/name/enabled=%q/%q/%t; want exact %q/%q/%t; all=%+v", label, mod.ID, mod.Name, mod.IsEnabled, ids[name], name, enabled, seen)
		}
	}
}

func assertBulkRoundTripPersistedManifest(t *testing.T, fixtureRoot, libraryRoot, libraryID string, scenario hiddenBulkDisableScenario, ids map[string]string, enabled bool) {
	t.Helper()
	path := filepath.Join(libraryRoot, "manifest.toml")
	if err := validateHiddenSelectionPaths(fixtureRoot, map[string]string{"library manifest": path}); err != nil {
		t.Fatalf("persisted manifest path preflight: %v", err)
	}
	var manifest struct {
		ID   string                `toml:"id"`
		Mods map[string]models.Mod `toml:"mods"`
	}
	metadata, err := toml.DecodeFile(path, &manifest)
	if err != nil {
		t.Fatalf("read persisted manifest after enabled=%t: %v", enabled, err)
	}
	if manifest.ID != libraryID || len(manifest.Mods) != 3 {
		t.Fatalf("persisted manifest ID/mod count=%q/%d; want %q/exactly three", manifest.ID, len(manifest.Mods), libraryID)
	}
	for _, name := range scenario.modNames() {
		id := ids[name]
		mod, found := manifest.Mods[id]
		if !found || mod.ID != id || mod.Name != name || mod.Enabled != enabled || !metadata.IsDefined("mods", id, "isActive") {
			t.Fatalf("persisted mod for exact ID %q=%+v found=%t; want name %q enabled=%t and explicit isActive", id, mod, found, name, enabled)
		}
	}
}

func clickHiddenBulkRoundTripAction(t *testing.T, tester *ui.Tester, action string) {
	t.Helper()
	if err := tester.Click("Bulk actions"); err != nil {
		t.Fatalf("open production Library bulk actions: %v; UI=%q", err, tester.Texts())
	}
	button, err := uniqueSettingsInstallAccessNode(tester.AccessAll(), ui.RoleButton, action)
	if err != nil || button.Disabled || !settingsInstallAccessRectInside(button, button.Bounds, ui.Rect{W: 1200, H: 800}) {
		t.Fatalf("production bulk action %q is missing, disabled, clipped, or offscreen: node=%+v err=%v", action, button, err)
	}
	if err := tester.Click(action); err != nil {
		t.Fatalf("invoke production %q: %v; UI=%q", action, err, tester.Texts())
	}
	tester.Key(0, ui.KeyEscape)
}

func awaitHiddenBulkRoundTripCompletion(t *testing.T, completions <-chan error, action string) {
	t.Helper()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case err := <-completions:
		if err != nil {
			t.Fatalf("real Library bulk %s completion: %v", action, err)
		}
	case <-timer.C:
		t.Fatalf("timed out waiting for real Library bulk %s completion and root reconciliation", action)
	}
}

func waitForHiddenBulkEnabledSwitches(t *testing.T, tester *ui.Tester, scenario hiddenBulkDisableScenario, ids map[string]string, enabled bool) {
	t.Helper()
	viewport := ui.Rect{W: 1200, H: 800}
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		tester.Frame()
		nodes := tester.AccessAll()
		lastErr = nil
		for _, mod := range []struct{ id, name string }{
			{ids[scenario.alphaName], scenario.alphaName},
			{ids[scenario.betaName], scenario.betaName},
			{ids[scenario.gammaName], scenario.gammaName},
		} {
			lastErr = validateHiddenBulkEnabledSwitchAccess(nodes, mod.id, mod.name, enabled, viewport)
			if lastErr != nil {
				break
			}
		}
		if lastErr == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("enabled switches did not settle to %t for exact mod IDs: %v; UI=%q nodes=%+v", enabled, lastErr, tester.Texts(), tester.AccessAll())
}

func validateHiddenBulkCallSequence(result hiddenBulkDisableResult, scenario hiddenBulkDisableScenario) error {
	expectedActions := []models.BulkAction{models.BulkActionDisable}
	if scenario.roundTrip {
		expectedActions = append(expectedActions, models.BulkActionEnable)
		if !slices.Equal(result.EnabledAfterDisable, []bool{false, false, false}) {
			return fmt.Errorf("enabled state after disable=%v; want all three exact mods disabled", result.EnabledAfterDisable)
		}
	} else if len(result.EnabledAfterDisable) != 0 {
		return fmt.Errorf("single-disable scenario unexpectedly reported an intermediate roundtrip state: %v", result.EnabledAfterDisable)
	}
	if result.BulkCallCount != len(expectedActions) || result.TaskAttemptCount != 0 {
		return fmt.Errorf("child observed bulk calls=%d and task attempts=%d; want %d bulk calls and no task attempts", result.BulkCallCount, result.TaskAttemptCount, len(expectedActions))
	}
	if len(result.BulkCallActions) != len(expectedActions) || len(result.BulkCallModIDsByCall) != len(expectedActions) || len(result.BulkCallLibraryIDs) != len(expectedActions) {
		return fmt.Errorf("child bulk sequence actions/ID sets/library IDs=%d/%d/%d; want %d each", len(result.BulkCallActions), len(result.BulkCallModIDsByCall), len(result.BulkCallLibraryIDs), len(expectedActions))
	}
	if result.BulkCallLibraryID != result.LibraryID {
		return fmt.Errorf("child bulk call library ID=%q; want active library %q", result.BulkCallLibraryID, result.LibraryID)
	}
	modIDByName := map[string]string{
		scenario.alphaName: result.AlphaModID,
		scenario.betaName:  result.BetaModID,
		scenario.gammaName: result.GammaModID,
	}
	wantIDs := make([]string, 0, len(scenario.disabledNames))
	for _, name := range scenario.disabledNames {
		id := modIDByName[name]
		if id == "" {
			return fmt.Errorf("scenario bulk call references unknown or empty mod name %q", name)
		}
		wantIDs = append(wantIDs, id)
	}
	slices.Sort(wantIDs)
	for index, action := range expectedActions {
		if result.BulkCallLibraryIDs[index] != result.LibraryID {
			return fmt.Errorf("child bulk library ID for action %q=%q; want active library %q", action, result.BulkCallLibraryIDs[index], result.LibraryID)
		}
		if result.BulkCallActions[index] != string(action) {
			return fmt.Errorf("child bulk action %d=%q; want %q", index, result.BulkCallActions[index], action)
		}
		gotIDs := append([]string(nil), result.BulkCallModIDsByCall[index]...)
		slices.Sort(gotIDs)
		if !slices.Equal(gotIDs, wantIDs) {
			return fmt.Errorf("child bulk mod IDs for action %q=%v; want exact IDs %v", action, result.BulkCallModIDsByCall[index], wantIDs)
		}
	}
	firstCallIDs := append([]string(nil), result.BulkCallModIDs...)
	slices.Sort(firstCallIDs)
	if result.BulkCallAction != string(expectedActions[0]) || !slices.Equal(firstCallIDs, wantIDs) {
		return fmt.Errorf("child first bulk action/IDs=%q/%v; want %q/%v", result.BulkCallAction, result.BulkCallModIDs, expectedActions[0], wantIDs)
	}
	return nil
}

func TestHiddenBulkRoundTripCallSequenceRejectsInvalidEvidence(t *testing.T) {
	scenario, ok := hiddenBulkScenarioForID(hiddenBulkScenarioRoundTripID)
	if !ok {
		t.Fatal("bulk disable/enable roundtrip scenario is not registered")
	}
	base := hiddenBulkDisableResult{
		LibraryID: "library-id", AlphaModID: "alpha-id", BetaModID: "beta-id", GammaModID: "gamma-id",
		BulkCallLibraryID: "library-id", BulkCallLibraryIDs: []string{"library-id", "library-id"}, BulkCallAction: string(models.BulkActionDisable),
		BulkCallModIDs: []string{"alpha-id", "beta-id", "gamma-id"}, BulkCallCount: 2,
		BulkCallActions:      []string{string(models.BulkActionDisable), string(models.BulkActionEnable)},
		BulkCallModIDsByCall: [][]string{{"alpha-id", "beta-id", "gamma-id"}, {"alpha-id", "beta-id", "gamma-id"}},
		EnabledAfterDisable:  []bool{false, false, false},
	}
	if err := validateHiddenBulkCallSequence(base, scenario); err != nil {
		t.Fatalf("valid exact disable/enable evidence rejected: %v", err)
	}
	clone := func() hiddenBulkDisableResult {
		result := base
		result.BulkCallLibraryIDs = append([]string(nil), base.BulkCallLibraryIDs...)
		result.BulkCallActions = append([]string(nil), base.BulkCallActions...)
		result.BulkCallModIDs = append([]string(nil), base.BulkCallModIDs...)
		result.BulkCallModIDsByCall = make([][]string, len(base.BulkCallModIDsByCall))
		for index := range base.BulkCallModIDsByCall {
			result.BulkCallModIDsByCall[index] = append([]string(nil), base.BulkCallModIDsByCall[index]...)
		}
		result.EnabledAfterDisable = append([]bool(nil), base.EnabledAfterDisable...)
		return result
	}
	for _, tc := range []struct {
		name   string
		mutate func(*hiddenBulkDisableResult)
	}{
		{name: "wrong action order", mutate: func(result *hiddenBulkDisableResult) { result.BulkCallActions[1] = string(models.BulkActionDisable) }},
		{name: "enable forwards the wrong ID", mutate: func(result *hiddenBulkDisableResult) { result.BulkCallModIDsByCall[1][0] = "other-id" }},
		{name: "enable targets the wrong library", mutate: func(result *hiddenBulkDisableResult) { result.BulkCallLibraryIDs[1] = "other-library" }},
		{name: "disabled first-call summary disagrees", mutate: func(result *hiddenBulkDisableResult) { result.BulkCallAction = string(models.BulkActionEnable) }},
		{name: "intermediate state was not disabled", mutate: func(result *hiddenBulkDisableResult) { result.EnabledAfterDisable[0] = true }},
		{name: "missing second call", mutate: func(result *hiddenBulkDisableResult) { result.BulkCallCount = 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := clone()
			tc.mutate(&result)
			if err := validateHiddenBulkCallSequence(result, scenario); err == nil {
				t.Fatal("malformed bulk roundtrip evidence passed validation")
			}
		})
	}
}
