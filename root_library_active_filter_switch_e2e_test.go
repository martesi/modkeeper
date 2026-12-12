//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
	libraryActiveFilterRootEnv      = "MODKEEPER_E2E_LIBRARY_ACTIVE_FILTER_ROOT"
	libraryActiveFilterNonceEnv     = "MODKEEPER_E2E_LIBRARY_ACTIVE_FILTER_NONCE"
	libraryActiveFilterMarker       = ".library-active-filter-sandbox"
	libraryActiveFilterResultFile   = "library-active-filter-result.json"
	libraryActiveFilterResultSchema = 1
	libraryActiveFilterSentinel     = "parent-owned single-mod status-filter sentinel"
	libraryActiveFilterAlphaName    = "active-filter-toggle-orbit-alpha"
	libraryActiveFilterBetaName     = "active-filter-toggle-lunar-beta"
	libraryActiveFilterOperation    = "toggle"
)

func TestHeadlessProductionDesktopLibrarySingleToggleSurvivesActiveStatusFilters(t *testing.T) {
	root := os.Getenv(libraryActiveFilterRootEnv)
	if root == "" {
		// The private parent-owned tree has no concurrent untrusted writer during validation and use.
		root = newPrivateE2ERoot(t, "library-active-filter-toggle-")
		if err := preflightLibraryActiveFilterToggleParent(root); err != nil {
			t.Fatalf("private parent-owned fixture preflight before writes: %v", err)
		}
		nonceBytes := make([]byte, 16)
		if _, err := rand.Read(nonceBytes); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(nonceBytes)
		if err := writeLibraryActiveFilterPrivateFile(filepath.Join(root, libraryActiveFilterMarker), []byte(nonce)); err != nil {
			t.Fatalf("write parent nonce marker: %v", err)
		}
		sentinelPath := filepath.Join(root, "parent-sentinel.txt")
		if err := writeLibraryActiveFilterPrivateFile(sentinelPath, []byte(libraryActiveFilterSentinel+":"+nonce)); err != nil {
			t.Fatalf("write parent sentinel: %v", err)
		}
		defer assertLibraryActiveFilterSentinel(t, root, nonce)
		if err := createLibraryActiveFilterEnvironment(root); err != nil {
			t.Fatalf("create isolated child environment: %v", err)
		}
		runLibraryActiveFilterToggleChild(t, root, nonce)
		validateLibraryActiveFilterToggleArtifacts(t, root, nonce)
		return
	}

	nonce := os.Getenv(libraryActiveFilterNonceEnv)
	if err := validateLibraryActiveFilterToggleChildRoot(root, nonce); err != nil {
		t.Fatal(err)
	}
	libraryActiveFilterToggleJourneyChild(t, root, nonce)
}

func runLibraryActiveFilterToggleChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopLibrarySingleToggleSurvivesActiveStatusFilters$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key == libraryActiveFilterRootEnv || key == libraryActiveFilterNonceEnv || libraryActiveFilterIsolatedEnvKey(key) {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	for key, value := range libraryActiveFilterEnvironment(root) {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	cmd.Env = append(cmd.Env, libraryActiveFilterRootEnv+"="+root, libraryActiveFilterNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded active-filter toggle child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root single-toggle child failed: %v\n%s", err, output)
	}
}

func libraryActiveFilterIsolatedEnvKey(key string) bool {
	switch key {
	case "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "TMPDIR", "TMP", "TEMP":
		return true
	default:
		return false
	}
}

type libraryActiveFilterToggleBackend struct {
	uiapp.Backend
	mu    sync.Mutex
	calls []models.BulkUpdateModsInput
}

func (b *libraryActiveFilterToggleBackend) BulkUpdateMods(input models.BulkUpdateModsInput) (*models.LibraryWorkspace, error) {
	workspace, err := b.Backend.BulkUpdateMods(input)
	b.mu.Lock()
	input.ModIDs = append([]string(nil), input.ModIDs...)
	b.calls = append(b.calls, input)
	b.mu.Unlock()
	return workspace, err
}

func (b *libraryActiveFilterToggleBackend) callSnapshot() []models.BulkUpdateModsInput {
	b.mu.Lock()
	defer b.mu.Unlock()
	calls := append([]models.BulkUpdateModsInput(nil), b.calls...)
	for i := range calls {
		calls[i].ModIDs = append([]string(nil), calls[i].ModIDs...)
	}
	return calls
}

type libraryActiveFilterToggleCompletion struct {
	operation string
	err       error
}

func libraryActiveFilterToggleJourneyChild(t *testing.T, root, nonce string) {
	t.Helper()
	if err := validateLibraryActiveFilterToggleChildRoot(root, nonce); err != nil {
		t.Fatal(err)
	}
	fixtureRoot := filepath.Join(root, "fixture")
	if err := preflightLibraryActiveFilterFixture(root, fixtureRoot); err != nil {
		t.Fatalf("fixture and recovery path preflight before backend startup: %v", err)
	}
	taskStateRoot := filepath.Join(root, "task-state")
	if err := requireHiddenSelectionPathWithin(root, taskStateRoot); err != nil {
		t.Fatalf("task-state containment before setup: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(taskStateRoot); err != nil {
		t.Fatalf("task-state path must be fresh before root setup: %v", err)
	}
	previousTaskStateDir := desktopTaskStateDir
	desktopTaskStateDir = taskStateRoot
	t.Cleanup(func() { desktopTaskStateDir = previousTaskStateDir })

	fixture := testkit.NewEmptyFixtureAt(t, fixtureRoot)
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 || len(workspace.ModsByLibraryID) != 0 {
		t.Fatalf("fresh real backend workspace=%+v; want no active or registered library", workspace)
	}
	libraryRoot := filepath.Join(fixtureRoot, "library")
	if err := validateLibraryActiveFilterActualPaths(fixtureRoot, fixture, libraryRoot); err != nil {
		t.Fatalf("actual game/config/library/install/recovery paths after empty backend startup: %v", err)
	}
	if err := validateLibraryActiveFilterArchivePaths(fixtureRoot); err != nil {
		t.Fatalf("archive path preflight before library setup: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(libraryRoot); err != nil {
		t.Fatalf("actual library root must be fresh before creation: %v", err)
	}
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatalf("create real active Library: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 || len(workspace.ModsByLibraryID[*workspace.ActiveLibraryID]) != 0 {
		t.Fatalf("workspace after real library creation=%+v; want one empty active library", workspace)
	}
	libraryID := *workspace.ActiveLibraryID
	if !libraryActiveFilterSafeID(libraryID) {
		t.Fatalf("real library ID %q is not a safe path component", libraryID)
	}
	if err := validateLibraryActiveFilterActualPaths(fixtureRoot, fixture, libraryRoot); err != nil {
		t.Fatalf("actual paths after library creation: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)

	archivePaths := libraryActiveFilterArchivePaths(fixtureRoot)
	for label, path := range archivePaths {
		if err := requireHiddenSelectionPathWithin(fixtureRoot, path); err != nil {
			t.Fatalf("%s containment before archive creation: %v", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			t.Fatalf("%s must be absent before archive creation: %v", label, err)
		}
	}
	archives := []string{
		fixture.WriteArchive(libraryActiveFilterAlphaName, "payload.txt"),
		fixture.WriteArchive(libraryActiveFilterBetaName, "payload.txt"),
	}
	if err := validateLibraryActiveFilterArchivePaths(fixtureRoot); err != nil {
		t.Fatalf("archive paths after creation: %v", err)
	}
	if err := validateLibraryActiveFilterActualPaths(fixtureRoot, fixture, libraryRoot); err != nil {
		t.Fatalf("actual game/config/library/install/recovery paths immediately before archive install: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)
	fixture.InstallArchives(archives...)

	workspace = fixture.Workspace()
	alphaID, betaID := libraryActiveFilterInstalledIDs(t, workspace, libraryID)
	assertLibraryActiveFilterWorkspace(t, workspace, libraryID, alphaID, betaID, true, true)
	if err := validateLibraryActiveFilterActualPaths(fixtureRoot, fixture, libraryRoot, alphaID, betaID); err != nil {
		t.Fatalf("actual path preflight after installs: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)

	bus := uiapp.NewEventBus()
	backend := &libraryActiveFilterToggleBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus)}
	completions := make(chan libraryActiveFilterToggleCompletion, 1)
	var libraryState *screens.LibraryState
	uiapp.RegisterRootScreens(func(b uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithLibraryCompletionHook(b, eventBus, manage, func(state *screens.LibraryState) {
			libraryState = state
			state.SetAsyncCompletionHookForTesting(func(operation string, err error) {
				completions <- libraryActiveFilterToggleCompletion{operation: operation, err: err}
			})
		})
	})
	t.Cleanup(func() { uiapp.RegisterRootScreens(desktopRootScreens) })
	tester := ui.NewTester(RootView(backend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	if libraryState == nil {
		t.Fatal("production Library state was not observed")
	}
	clickLibraryActiveFilterControl(t, tester, ui.RoleButton, "List view")
	if libraryState.View != "list" {
		t.Fatalf("production Library view=%q; want list", libraryState.View)
	}
	assertLibraryActiveFilterSelectedView(t, tester, libraryState, "List view")
	selectLibraryActiveFilterStatus(t, tester, libraryState, "Enabled only", "enabled")
	waitForLibraryActiveFilterEvidence(t, tester,
		[]libraryActiveFilterExpectedMod{
			{id: alphaID, name: libraryActiveFilterAlphaName, enabled: true},
			{id: betaID, name: libraryActiveFilterBetaName, enabled: true},
		}, nil, false,
	)
	assertLibraryActiveFilterWorkspace(t, bus.SessionState().Workspace(), libraryID, alphaID, betaID, true, true)

	clickLibraryActiveFilterControl(t, tester, ui.RoleCheckBox, "Select "+libraryActiveFilterAlphaName)
	waitForLibraryActiveFilterEvidence(t, tester,
		[]libraryActiveFilterExpectedMod{
			{id: alphaID, name: libraryActiveFilterAlphaName, enabled: true, selected: true},
			{id: betaID, name: libraryActiveFilterBetaName, enabled: true},
		}, nil, false,
	)
	assertLibraryActiveFilterSelectedIDs(t, libraryState, alphaID)
	if calls := backend.callSnapshot(); len(calls) != 0 {
		t.Fatalf("selection-only interaction forwarded unexpected BulkUpdateMods calls: %+v", calls)
	}
	if attempts := bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("selection-only interaction admitted unexpected task attempts: %+v", attempts)
	}
	if err := validateLibraryActiveFilterActualPaths(fixtureRoot, fixture, libraryRoot, alphaID, betaID); err != nil {
		t.Fatalf("actual install and recovery path preflight immediately before the single-mod mutation: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)
	clickLibraryActiveFilterControl(t, tester, ui.RoleSwitch, "Enabled: "+libraryActiveFilterAlphaName)

	completion := awaitLibraryActiveFilterToggleCompletion(t, completions)
	if completion.operation != libraryActiveFilterOperation || completion.err != nil {
		t.Fatalf("real single-toggle completion operation/error=%q/%v; want %q/nil", completion.operation, completion.err, libraryActiveFilterOperation)
	}
	assertLibraryActiveFilterBulkCall(t, backend.callSnapshot(), libraryID, alphaID)
	assertLibraryActiveFilterWorkspace(t, bus.SessionState().Workspace(), libraryID, alphaID, betaID, false, true)
	assertLibraryActiveFilterWorkspace(t, fixture.Workspace(), libraryID, alphaID, betaID, false, true)
	waitForLibraryActiveFilterEvidence(t, tester,
		[]libraryActiveFilterExpectedMod{{id: betaID, name: libraryActiveFilterBetaName, enabled: true}},
		[]libraryActiveFilterExpectedMod{{id: alphaID, name: libraryActiveFilterAlphaName, enabled: false, selected: true}}, true,
	)
	assertLibraryActiveFilterSelectedIDs(t, libraryState, alphaID)

	selectLibraryActiveFilterStatus(t, tester, libraryState, "Disabled only", "disabled")
	waitForLibraryActiveFilterEvidence(t, tester,
		[]libraryActiveFilterExpectedMod{{id: alphaID, name: libraryActiveFilterAlphaName, enabled: false, selected: true}},
		[]libraryActiveFilterExpectedMod{{id: betaID, name: libraryActiveFilterBetaName, enabled: true}}, false,
	)
	selectLibraryActiveFilterStatus(t, tester, libraryState, "All statuses", "all")
	waitForLibraryActiveFilterEvidence(t, tester,
		[]libraryActiveFilterExpectedMod{
			{id: alphaID, name: libraryActiveFilterAlphaName, enabled: false, selected: true},
			{id: betaID, name: libraryActiveFilterBetaName, enabled: true},
		}, nil, false,
	)
	assertLibraryActiveFilterSelectedIDs(t, libraryState, alphaID)
	assertLibraryActiveFilterWorkspace(t, bus.SessionState().Workspace(), libraryID, alphaID, betaID, false, true)
	assertLibraryActiveFilterWorkspace(t, fixture.Workspace(), libraryID, alphaID, betaID, false, true)
	assertLibraryActiveFilterBulkCall(t, backend.callSnapshot(), libraryID, alphaID)
	if attempts := bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("single-mod toggle admitted unexpected task attempts: %+v", attempts)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)
	result := libraryActiveFilterToggleResult{
		Version: libraryActiveFilterResultSchema, Nonce: nonce, LibraryID: libraryID,
		AlphaName: libraryActiveFilterAlphaName, BetaName: libraryActiveFilterBetaName,
		AlphaModID: alphaID, BetaModID: betaID,
		AlphaInitiallyEnabled: true, BetaInitiallyEnabled: true,
		AlphaEnabledAfterAction: false, BetaEnabledAfterAction: true,
		BulkCallLibraryID: libraryID, BulkCallAction: string(models.BulkActionDisable),
		BulkCallModIDs: []string{alphaID}, BulkCallCount: 1, TaskAttemptCount: 0,
		SelectedModIDs: []string{alphaID},
	}
	if err := writeLibraryActiveFilterToggleResult(root, result); err != nil {
		t.Fatalf("write fixed nonce-bound result after journey assertions: %v", err)
	}
}

func libraryActiveFilterInstalledIDs(t *testing.T, workspace *models.LibraryWorkspace, libraryID string) (string, string) {
	t.Helper()
	if workspace == nil || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != libraryID {
		t.Fatalf("active workspace=%+v; want real library %q", workspace, libraryID)
	}
	mods := workspace.ModsByLibraryID[libraryID]
	if len(mods) != 2 {
		t.Fatalf("real archive install produced %d mods; want exactly Alpha and Beta: %+v", len(mods), mods)
	}
	ids := map[string]string{}
	for _, mod := range mods {
		if mod.LibraryID != libraryID || mod.ID == "" || !mod.IsEnabled || (mod.Name != libraryActiveFilterAlphaName && mod.Name != libraryActiveFilterBetaName) || ids[mod.Name] != "" {
			t.Fatalf("unexpected real archive-installed mod: %+v", mod)
		}
		ids[mod.Name] = mod.ID
	}
	alphaID, betaID := ids[libraryActiveFilterAlphaName], ids[libraryActiveFilterBetaName]
	if !libraryActiveFilterSafeID(alphaID) || !libraryActiveFilterSafeID(betaID) || alphaID == betaID {
		t.Fatalf("real archive-installed mod IDs are empty, unsafe, or overlapping: Alpha=%q Beta=%q", alphaID, betaID)
	}
	return alphaID, betaID
}

func assertLibraryActiveFilterWorkspace(t *testing.T, workspace *models.LibraryWorkspace, libraryID, alphaID, betaID string, alphaEnabled, betaEnabled bool) {
	t.Helper()
	if workspace == nil || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != libraryID || len(workspace.Libraries) != 1 || len(workspace.ModsByLibraryID[libraryID]) != 2 {
		t.Fatalf("workspace active library/mod count=%v/%d; want %q/two mods", libraryActiveFilterWorkspaceID(workspace), len(workspaceMods(workspace, libraryID)), libraryID)
	}
	seen := map[string]models.ModSummary{}
	for _, mod := range workspace.ModsByLibraryID[libraryID] {
		if mod.LibraryID != libraryID || mod.ID == "" || seen[mod.ID].ID != "" {
			t.Fatalf("workspace contains wrong-library, empty, or duplicate ID: %+v", mod)
		}
		seen[mod.ID] = mod
	}
	for _, expected := range []struct {
		id, name string
		enabled  bool
	}{{alphaID, libraryActiveFilterAlphaName, alphaEnabled}, {betaID, libraryActiveFilterBetaName, betaEnabled}} {
		mod, found := seen[expected.id]
		if !found || mod.Name != expected.name || mod.IsEnabled != expected.enabled {
			t.Fatalf("workspace mod ID/name/enabled=%q/%q/%t; want %q/%q/%t; all=%+v", mod.ID, mod.Name, mod.IsEnabled, expected.id, expected.name, expected.enabled, seen)
		}
	}
}

func libraryActiveFilterWorkspaceID(workspace *models.LibraryWorkspace) any {
	if workspace == nil {
		return nil
	}
	return workspace.ActiveLibraryID
}

func workspaceMods(workspace *models.LibraryWorkspace, libraryID string) []models.ModSummary {
	if workspace == nil {
		return nil
	}
	return workspace.ModsByLibraryID[libraryID]
}

func assertLibraryActiveFilterBulkCall(t *testing.T, calls []models.BulkUpdateModsInput, libraryID, alphaID string) {
	t.Helper()
	if len(calls) != 1 {
		t.Fatalf("forwarded real BulkUpdateMods calls=%+v; want exactly one", calls)
	}
	call := calls[0]
	if call.LibraryID != libraryID || call.Action != models.BulkActionDisable || !slices.Equal(call.ModIDs, []string{alphaID}) {
		t.Fatalf("forwarded real BulkUpdateMods input=%+v; want active library %q, disable, exact Alpha ID %q", call, libraryID, alphaID)
	}
}

func awaitLibraryActiveFilterToggleCompletion(t *testing.T, completions <-chan libraryActiveFilterToggleCompletion) libraryActiveFilterToggleCompletion {
	t.Helper()
	select {
	case completion := <-completions:
		return completion
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for real single-mod toggle completion after root invalidation")
		return libraryActiveFilterToggleCompletion{}
	}
}

func clickLibraryActiveFilterControl(t *testing.T, tester *ui.Tester, role ui.AccessRole, name string) {
	t.Helper()
	control, err := uniqueSettingsInstallAccessNode(tester.AccessAll(), role, name)
	if err != nil {
		t.Fatalf("production control %v %q: %v; UI=%q", role, name, err, tester.Texts())
	}
	if control.Disabled || control.Offscreen || !settingsInstallAccessRectInside(control, control.Bounds, ui.Rect{W: 1200, H: 800}) {
		t.Fatalf("production control %v %q is not enabled and visible: %+v", role, name, control)
	}
	if err := tester.Click(name); err != nil {
		t.Fatalf("click production control %v %q: %v; UI=%q", role, name, err, tester.Texts())
	}
}

func assertLibraryActiveFilterSelectedView(t *testing.T, tester *ui.Tester, state *screens.LibraryState, name string) {
	t.Helper()
	if state == nil {
		t.Fatal("production Library state is nil while validating selected view")
	}
	viewport := ui.Rect{W: 1200, H: 800}
	if err := validateLibraryActiveFilterViewSelection(tester.AccessAll(), name, state.View, viewport); err != nil {
		t.Fatalf("Library view control %q and actual state %q: %v; nodes=%+v", name, state.View, err, tester.AccessAll())
	}
}

func selectLibraryActiveFilterStatus(t *testing.T, tester *ui.Tester, state *screens.LibraryState, label, value string) {
	t.Helper()
	clickLibraryActiveFilterControl(t, tester, ui.RoleButton, "Filter")
	clickLibraryActiveFilterControl(t, tester, ui.RoleRadio, label)
	if state.Status != value {
		t.Fatalf("Library status filter=%q after selecting %q; want %q", state.Status, label, value)
	}
}

func waitForLibraryActiveFilterEvidence(t *testing.T, tester *ui.Tester, visible, hidden []libraryActiveFilterExpectedMod, warning bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	viewport := ui.Rect{W: 1200, H: 800}
	for time.Now().Before(deadline) {
		tester.Frame()
		lastErr = validateLibraryActiveFilterEvidence(tester.AccessAll(), visible, hidden, warning, viewport)
		if lastErr == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("Library active-filter evidence did not settle: %v; UI=%q nodes=%+v", lastErr, tester.Texts(), tester.AccessAll())
}

func assertLibraryActiveFilterSelectedIDs(t *testing.T, state *screens.LibraryState, expected ...string) {
	t.Helper()
	got := state.SelectedIDs()
	if !slices.Equal(got, expected) {
		t.Fatalf("exact selected Library IDs=%v; want %v", got, expected)
	}
}
