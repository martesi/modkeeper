//go:build e2e && !server

package main

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func desktopPaletteFilterJourneyChild(t *testing.T, root, nonce string, journey desktopPaletteFilterJourneyKind) {
	t.Helper()
	expectedOffscreenModCount := journey.expectedOffscreenModCount()
	offscreenNames := []string(nil)
	if expectedOffscreenModCount > 0 {
		offscreenNames = desktopPaletteOffscreenModNames()
	}
	// The parent-owned sandbox has no concurrent untrusted writer. Each predicted
	// write/recovery path is checked before backend startup and archive creation.
	desktopTaskStateDir = filepath.Join(root, "task-state")
	if err := preflightDesktopPaletteFilterFixture(root); err != nil {
		t.Fatalf("fixture path/symlink preflight before setup: %v", err)
	}
	fixtureRoot := filepath.Join(root, "fixture")
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"),
		filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"),
		filepath.Join(gameRoot, "BepInEx", "plugins"), libraryRoot,
		filepath.Join(fixtureRoot, "config", "config.toml"),
	); err != nil {
		t.Fatalf("predicted backend/install/recovery paths before writes: %v", err)
	}

	fixture := testkit.NewEmptyFixtureAt(t, fixtureRoot)
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 || len(workspace.ModsByLibraryID) != 0 {
		t.Fatalf("fresh backend workspace = %+v; want no registered or active library", workspace)
	}
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir,
		fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath,
	); err != nil {
		t.Fatalf("actual backend/install paths after empty startup: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(libraryRoot); err != nil {
		t.Fatalf("separate library root must be fresh before CreateLibrary: %v", err)
	}
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatalf("create disposable active library: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 {
		t.Fatalf("workspace after CreateLibrary = %+v; want one active library", workspace)
	}
	libraryID := *workspace.ActiveLibraryID
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir,
		fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath,
	); err != nil {
		t.Fatalf("actual install/recovery paths after CreateLibrary: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)

	archivePaths := map[string]string{
		"server archive": filepath.Join(fixtureRoot, desktopPaletteServerMod+".zip"),
		"client archive": filepath.Join(fixtureRoot, desktopPaletteClientMod+".zip"),
	}
	for _, name := range offscreenNames {
		archivePaths["offscreen archive "+name] = filepath.Join(fixtureRoot, name+".zip")
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, archivePaths); err != nil {
		t.Fatalf("archive paths must remain below the owned fixture root: %v", err)
	}
	for label, path := range archivePaths {
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			t.Fatalf("%s must be absent before archive creation: %v", label, err)
		}
	}
	serverArchive := fixture.WriteArchive(desktopPaletteServerMod, "payload.txt")
	clientArchive, err := writeDesktopPaletteClientArchive(fixtureRoot, desktopPaletteClientMod)
	if err != nil {
		t.Fatalf("write real client archive: %v", err)
	}
	offscreenArchives := make([]string, 0, expectedOffscreenModCount)
	for _, name := range offscreenNames {
		offscreenArchives = append(offscreenArchives, fixture.WriteArchive(name, "payload.txt"))
	}
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir,
		fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath,
	); err != nil {
		t.Fatalf("actual install/recovery paths immediately before archive installation: %v", err)
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, archivePaths); err != nil {
		t.Fatalf("archive paths immediately before installation: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)
	archives := append([]string{serverArchive, clientArchive}, offscreenArchives...)
	fixture.InstallArchives(archives...)

	workspace = fixture.Workspace()
	mods := workspace.ModsByLibraryID[libraryID]
	serverMod, serverFound := desktopPaletteFindMod(mods, desktopPaletteServerMod)
	clientMod, clientFound := desktopPaletteFindMod(mods, desktopPaletteClientMod)
	if len(mods) != 2+expectedOffscreenModCount || !serverFound || !clientFound || serverMod.ID == clientMod.ID ||
		serverMod.Type != models.ModTypeServer || clientMod.Type != models.ModTypeClient || !serverMod.IsEnabled || !clientMod.IsEnabled {
		t.Fatalf("real archive installs = %+v; want enabled server A, client B, and %d offscreen fixtures", mods, expectedOffscreenModCount)
	}
	offscreenMods := make([]desktopPaletteOffscreenMod, 0, expectedOffscreenModCount)
	for _, name := range offscreenNames {
		mod, found := desktopPaletteFindMod(mods, name)
		if !found || mod.ID == "" || mod.ID == serverMod.ID || mod.ID == clientMod.ID || mod.Type != models.ModTypeServer || !mod.IsEnabled {
			t.Fatalf("real offscreen archive install %q = %+v found=%t; want a unique enabled server mod", name, mod, found)
		}
		for _, prior := range offscreenMods {
			if prior.ID == mod.ID {
				t.Fatalf("real archive installs reused offscreen mod ID %q", mod.ID)
			}
		}
		offscreenMods = append(offscreenMods, desktopPaletteOffscreenMod{ID: mod.ID, Name: mod.Name, Enabled: mod.IsEnabled})
	}
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir,
		fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath,
	); err != nil {
		t.Fatalf("actual paths after real archive installation: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)
	disableIDs := []string{clientMod.ID}
	for _, mod := range offscreenMods {
		disableIDs = append(disableIDs, mod.ID)
	}
	if _, err := fixture.App.BulkUpdateMods(models.BulkUpdateModsInput{LibraryID: libraryID, ModIDs: disableIDs, Action: models.BulkActionDisable}); err != nil {
		t.Fatalf("disable client B and offscreen fixtures during setup: %v", err)
	}
	fixture.App.Library.Wait()
	workspace = fixture.Workspace()
	mods = workspace.ModsByLibraryID[libraryID]
	serverMod, serverFound = desktopPaletteFindMod(mods, desktopPaletteServerMod)
	clientMod, clientFound = desktopPaletteFindMod(mods, desktopPaletteClientMod)
	if !serverFound || !clientFound || !serverMod.IsEnabled || clientMod.IsEnabled ||
		serverMod.Type != models.ModTypeServer || clientMod.Type != models.ModTypeClient || serverMod.ID == clientMod.ID {
		t.Fatalf("fixture workspace after setup disable = %+v; want enabled server A and disabled client B", mods)
	}
	for i, name := range offscreenNames {
		mod, found := desktopPaletteFindMod(mods, name)
		if !found || mod.ID != offscreenMods[i].ID || mod.Type != models.ModTypeServer || mod.IsEnabled {
			t.Fatalf("fixture workspace offscreen mod %q = %+v found=%t; want same ID as install and disabled server type", name, mod, found)
		}
		offscreenMods[i].Enabled = mod.IsEnabled
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)
	assertDesktopPaletteInstalledPayload(t, libraryRoot, serverMod.ID, "SPT", "user", "mods", desktopPaletteServerMod, "payload.txt")
	assertDesktopPaletteInstalledPayload(t, libraryRoot, clientMod.ID, "BepInEx", "plugins", desktopPaletteClientMod, "entry.dll")

	bus := uiapp.NewEventBus()
	realBackend := uiapp.NewDesktopBackend(fixture.App, bus)
	observedBackend := &desktopPaletteMutationObserver{Backend: realBackend}
	var libraryState *screens.LibraryState
	uiapp.RegisterRootScreens(func(backend uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithLibraryCompletionHook(backend, eventBus, manage, func(state *screens.LibraryState) {
			libraryState = state
		})
	})
	tester := ui.NewTester(RootView(observedBackend, bus), desktopPaletteFilterTestWidth, desktopPaletteFilterTestHeight)
	waitForDesktopRootWorkspace(t, tester, bus)
	if libraryState == nil {
		t.Fatal("production desktop root did not expose its Library state to the test observer")
	}
	if err := tester.Click("List view"); err != nil {
		t.Fatalf("select production Library list view: %v; UI=%q", err, tester.Texts())
	}
	if journey == desktopPaletteFilterJourneyOffscreen {
		selectLibraryNaturalSort(t, tester, "Name (A–Z)")
	} else if libraryState.Sort != "name-asc" {
		t.Fatalf("selective journey default Library sort = %q; want name-asc", libraryState.Sort)
	}
	waitForDesktopPaletteRow(t, tester, serverMod.ID)
	waitForDesktopPaletteRow(t, tester, clientMod.ID)
	initialNodes := tester.AccessAll()
	if expectedOffscreenModCount > 0 {
		initialNodes = desktopPaletteWithoutOffscreenRows(initialNodes, offscreenMods)
	}
	if err := validateLibrarySortRows(initialNodes, []librarySortExpectedRow{{ID: clientMod.ID, Name: desktopPaletteClientMod}, {ID: serverMod.ID, Name: desktopPaletteServerMod}}, desktopPaletteFilterTestViewport()); err != nil {
		t.Fatalf("production Library must show both exact installed rows before filtering: %v; nodes=%+v", err, tester.AccessAll())
	}
	if err := tester.Click("Select " + desktopPaletteServerMod); err != nil {
		t.Fatalf("select server A before palette locate: %v; UI=%q", err, tester.Texts())
	}
	if !libraryState.Selection[serverMod.ID] {
		t.Fatal("selecting server A did not update Library selection")
	}
	selectedIDsBeforeLocate := libraryState.SelectedIDs()
	if len(selectedIDsBeforeLocate) != 1 || selectedIDsBeforeLocate[0] != serverMod.ID {
		t.Fatalf("selection before locate = %v; want exactly server A ID %q", selectedIDsBeforeLocate, serverMod.ID)
	}

	workspaceBeforeLocate := desktopPaletteWorkspaceSnapshot(fixture.Workspace())
	sessionWorkspaceBeforeLocate := desktopPaletteWorkspaceSnapshot(bus.SessionState().Workspace())
	if workspaceBeforeLocate == nil || sessionWorkspaceBeforeLocate == nil {
		t.Fatal("backend and root session must both have a workspace before locate")
	}
	if workspaceBeforeLocate.RegistryScopeToken != "" || sessionWorkspaceBeforeLocate.RegistryScopeToken == "" {
		t.Fatal("only the root session workspace should carry Registry admission metadata")
	}
	// Compare the same workspace content across layers. Keep both original
	// snapshots for exact within-layer checks after each locate.
	sessionContent := *sessionWorkspaceBeforeLocate
	sessionContent.RegistryScopeToken = ""
	assertDesktopPaletteWorkspaceSnapshotsEqual(t, "backend and root session before locate", workspaceBeforeLocate, &sessionContent)
	filesBeforeLocate, snapshotErr := snapshotDesktopPaletteSandbox(root)
	if snapshotErr != nil {
		t.Fatalf("snapshot disposable sandbox before locate: %v", snapshotErr)
	}
	if attempts := bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("task attempts before locate = %+v; want none", attempts)
	}
	if expectedOffscreenModCount > 0 {
		desktopPaletteOffscreenJourney(t, tester, libraryState, bus, offscreenMods, serverMod.ID)
		if !reflect.DeepEqual(libraryState.SelectedIDs(), selectedIDsBeforeLocate) {
			t.Fatalf("offscreen locate changed exact Library selection: before=%v after=%v", selectedIDsBeforeLocate, libraryState.SelectedIDs())
		}
		assertDesktopPaletteWorkspaceSnapshotsEqual(t, "backend after offscreen locate", workspaceBeforeLocate, desktopPaletteWorkspaceSnapshot(fixture.Workspace()))
		assertDesktopPaletteWorkspaceSnapshotsEqual(t, "root session after offscreen locate", sessionWorkspaceBeforeLocate, desktopPaletteWorkspaceSnapshot(bus.SessionState().Workspace()))
	}
	if journey == desktopPaletteFilterJourneySelective {
		selectDesktopPaletteLibraryFilter(t, tester, "Filter", "Enabled only")
		selectDesktopPaletteLibraryFilter(t, tester, "Mod type", "Server mods")
		if libraryState.Status != "enabled" || libraryState.Type != "server" {
			t.Fatalf("initial status/type filters = %q/%q; want enabled/server", libraryState.Status, libraryState.Type)
		}
		if err := validateLibrarySortRows(tester.AccessAll(), []librarySortExpectedRow{{ID: serverMod.ID, Name: desktopPaletteServerMod}}, desktopPaletteFilterTestViewport()); err != nil {
			t.Fatalf("enabled/server filters must hide disabled client B and retain server A: %v; nodes=%+v", err, tester.AccessAll())
		}
		tester.Key(ui.Cmd, ui.KeyK)
		tester.Type(desktopPaletteClientMod)
		if !tester.HasText("Locate") || !tester.HasText(desktopPaletteClientMod) {
			t.Fatalf("palette did not expose exact hidden client B: %q", tester.Texts())
		}
		hiddenResult, hiddenVisible := tester.AccessByRole(ui.RoleButton, desktopPaletteClientMod)
		if !hiddenVisible || hiddenResult.Bounds.W <= 0 || hiddenResult.Bounds.H <= 0 {
			t.Fatalf("exact B palette result has no visible accessible button: %+v", hiddenResult)
		}
		tester.ClickAt(hiddenResult.Bounds.X+hiddenResult.Bounds.W/2, hiddenResult.Bounds.Y+hiddenResult.Bounds.H/2)
		waitForDesktopPaletteLocatedRow(t, tester, libraryState, clientMod.ID, desktopPaletteClientMod, desktopPaletteClientMod, "all", "all")
		if libraryState.Selection[serverMod.ID] != true {
			t.Fatal("first locate changed the existing server A selection")
		}
		assertDesktopPaletteWorkspaceSnapshotsEqual(t, "backend after first locate", workspaceBeforeLocate, desktopPaletteWorkspaceSnapshot(fixture.Workspace()))
		assertDesktopPaletteWorkspaceSnapshotsEqual(t, "root session after first locate", sessionWorkspaceBeforeLocate, desktopPaletteWorkspaceSnapshot(bus.SessionState().Workspace()))

		selectDesktopPaletteLibraryFilter(t, tester, "Filter", "Enabled only")
		selectDesktopPaletteLibraryFilter(t, tester, "Mod type", "Client mods")
		if libraryState.Status != "enabled" || libraryState.Type != "client" {
			t.Fatalf("second starting status/type filters = %q/%q; want enabled/client", libraryState.Status, libraryState.Type)
		}
		tester.Key(ui.Cmd, ui.KeyK)
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type("palette-")
		if !tester.HasText(desktopPaletteServerMod) || !tester.HasText(desktopPaletteClientMod) {
			t.Fatalf("shared palette prefix should match both real mod names before selecting B: %q", tester.Texts())
		}
		result, visible := tester.AccessByRole(ui.RoleButton, desktopPaletteClientMod)
		if !visible || result.Bounds.W <= 0 || result.Bounds.H <= 0 {
			t.Fatalf("exact B palette result has no visible accessible button: %+v", result)
		}
		tester.ClickAt(result.Bounds.X+result.Bounds.W/2, result.Bounds.Y+result.Bounds.H/2)
		waitForDesktopPaletteLocatedRow(t, tester, libraryState, clientMod.ID, desktopPaletteClientMod, "palette-", "all", "client")
		if libraryState.Selection[serverMod.ID] != true {
			t.Fatal("second locate changed the existing server A selection")
		}
		assertDesktopPaletteWorkspaceSnapshotsEqual(t, "backend after second locate", workspaceBeforeLocate, desktopPaletteWorkspaceSnapshot(fixture.Workspace()))
		assertDesktopPaletteWorkspaceSnapshotsEqual(t, "root session after second locate", sessionWorkspaceBeforeLocate, desktopPaletteWorkspaceSnapshot(bus.SessionState().Workspace()))

		// The Locate affordance must not produce a result. Enter in the
		// empty state must leave the palette open and the target untouched.
		tester.Key(ui.Cmd, ui.KeyK)
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type("Locate")
		if _, found := tester.AccessByRole(ui.RoleButton, desktopPaletteClientMod); found || !tester.HasText("No matching mods") {
			t.Fatalf("hint-only query must not expose client B: %q", tester.Texts())
		}
		tester.Key(0, ui.KeyEnter)
		if !tester.Focused("Library mods") || !tester.HasText("No matching mods") || libraryState.LocateModID != "" {
			t.Fatalf("Enter on empty results closed the palette or requested a locate: %q, target=%q", tester.Texts(), libraryState.LocateModID)
		}
		assertDesktopPaletteWorkspaceSnapshotsEqual(t, "backend after empty palette Enter", workspaceBeforeLocate, desktopPaletteWorkspaceSnapshot(fixture.Workspace()))
		assertDesktopPaletteWorkspaceSnapshotsEqual(t, "root session after empty palette Enter", sessionWorkspaceBeforeLocate, desktopPaletteWorkspaceSnapshot(bus.SessionState().Workspace()))

		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type(desktopPaletteClientMod)
		matchingResult, matchingVisible := tester.AccessByRole(ui.RoleButton, desktopPaletteClientMod)
		if !matchingVisible || matchingResult.Bounds.W <= 0 || matchingResult.Bounds.H <= 0 || !tester.HasText("Locate") {
			t.Fatalf("mod-name query must expose the exact client B Locate action: %q; result=%+v", tester.Texts(), matchingResult)
		}
		tester.Key(0, ui.KeyEnter)
		waitForDesktopPaletteLocatedRow(t, tester, libraryState, clientMod.ID, desktopPaletteClientMod, desktopPaletteClientMod, "all", "client")
		if libraryState.Selection[serverMod.ID] != true {
			t.Fatal("name-only locate changed the existing server A selection")
		}
		assertDesktopPaletteWorkspaceSnapshotsEqual(t, "backend after name-only locate", workspaceBeforeLocate, desktopPaletteWorkspaceSnapshot(fixture.Workspace()))
		assertDesktopPaletteWorkspaceSnapshotsEqual(t, "root session after name-only locate", sessionWorkspaceBeforeLocate, desktopPaletteWorkspaceSnapshot(bus.SessionState().Workspace()))

		tester.Key(ui.Cmd, ui.KeyK)
		input, inputFound := tester.AccessByRole(ui.RoleTextField, "Library mods")
		reopenedResult, reopenedVisible := tester.AccessByRole(ui.RoleButton, desktopPaletteClientMod)
		if !inputFound || !input.Focused || input.Value != desktopPaletteClientMod || !reopenedVisible || reopenedResult.Bounds.W <= 0 || reopenedResult.Bounds.H <= 0 {
			t.Fatalf("palette reopen must use the reconciled mod name, not the previous hint-only query: input=%+v result=%+v", input, reopenedResult)
		}
		tester.Key(0, ui.KeyEscape)
	}

	fixture.App.Library.Wait()
	if attempts := bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("palette locate journey admitted task attempts: %+v", attempts)
	}
	if calls := observedBackend.mutationSnapshot(); len(calls) != 0 {
		t.Fatalf("palette locate journey called mutation endpoints: %v", calls)
	}
	if !reflect.DeepEqual(libraryState.SelectedIDs(), selectedIDsBeforeLocate) {
		t.Fatalf("palette locate journey changed exact Library selection: before=%v after=%v", selectedIDsBeforeLocate, libraryState.SelectedIDs())
	}
	assertDesktopPaletteWorkspaceSnapshotsEqual(t, "backend after all locates", workspaceBeforeLocate, desktopPaletteWorkspaceSnapshot(fixture.Workspace()))
	assertDesktopPaletteWorkspaceSnapshotsEqual(t, "root session after all locates", sessionWorkspaceBeforeLocate, desktopPaletteWorkspaceSnapshot(bus.SessionState().Workspace()))
	filesAfterLocate, snapshotErr := snapshotDesktopPaletteSandbox(root)
	if snapshotErr != nil {
		t.Fatalf("snapshot disposable sandbox after locate: %v", snapshotErr)
	}
	if !reflect.DeepEqual(filesBeforeLocate, filesAfterLocate) {
		t.Fatalf("sandbox files changed after locate: before paths=%v after paths=%v", desktopPaletteFixturePaths(filesBeforeLocate), desktopPaletteFixturePaths(filesAfterLocate))
	}
	if err := writeDesktopPaletteFilterChildResult(root, desktopPaletteFilterChildResult{
		Version: desktopPaletteFilterResultVersion, Nonce: nonce, LibraryID: libraryID,
		ServerModID: serverMod.ID, ClientModID: clientMod.ID,
		ServerActive: serverMod.IsEnabled, ClientActive: clientMod.IsEnabled,
		OffscreenMods: offscreenMods,
	}, expectedOffscreenModCount); err != nil {
		t.Fatalf("write nonce-bound palette-filter child result: %v", err)
	}
}

func desktopPaletteWorkspaceSnapshot(workspace *models.LibraryWorkspace) *models.LibraryWorkspace {
	if workspace == nil {
		return nil
	}
	snapshot := *workspace
	// Backend workspace reads advance this observation counter. Ignore only
	// WorkspaceRevision; all other fields remain part of the equality check.
	snapshot.WorkspaceRevision = 0
	return &snapshot
}

func desktopPaletteFindMod(mods []models.ModSummary, name string) (models.ModSummary, bool) {
	for _, mod := range mods {
		if mod.Name == name {
			return mod, true
		}
	}
	return models.ModSummary{}, false
}

func writeDesktopPaletteClientArchive(root, name string) (string, error) {
	path := filepath.Join(root, name+".zip")
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		return "", err
	}
	if err := requireFreshHiddenSelectionRoot(path); err != nil {
		return "", err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	archive := zip.NewWriter(file)
	entry, writeErr := archive.Create("BepInEx/plugins/" + name + "/entry.dll")
	if writeErr == nil {
		_, writeErr = io.WriteString(entry, "test archive")
	}
	archiveErr := archive.Close()
	fileErr := file.Close()
	if writeErr != nil {
		return "", writeErr
	}
	if archiveErr != nil {
		return "", archiveErr
	}
	if fileErr != nil {
		return "", fileErr
	}
	return path, nil
}

func assertDesktopPaletteInstalledPayload(t *testing.T, libraryRoot, modID string, components ...string) {
	t.Helper()
	path := filepath.Join(append([]string{libraryRoot, "mods", modID}, components...)...)
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != "test archive" {
		t.Fatalf("installed payload %q = %q err=%v; want real archive bytes", path, contents, err)
	}
}

func selectDesktopPaletteLibraryFilter(t *testing.T, tester *ui.Tester, control, option string) {
	t.Helper()
	if err := tester.Click(control); err != nil {
		t.Fatalf("open Library %s filter: %v; UI=%q", control, err, tester.Texts())
	}
	if _, visible := tester.AccessByRole(ui.RoleRadio, option); !visible {
		t.Fatalf("Library %s option %q is not accessible: %q; nodes=%+v", control, option, tester.Texts(), tester.AccessAll())
	}
	if err := tester.Click(option); err != nil {
		t.Fatalf("select Library %s option %q: %v; UI=%q", control, option, err, tester.Texts())
	}
}

func waitForDesktopPaletteLocatedRow(t *testing.T, tester *ui.Tester, state *screens.LibraryState, id, name, search, status, modType string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		tester.Frame()
		if state.Search == search && state.Status == status && state.Type == modType && state.LocateModID == "" && !tester.HasText("Library mods") {
			nodes := tester.AccessAll()
			lastErr = validateLibrarySortRows(nodes, []librarySortExpectedRow{{ID: id, Name: name}}, desktopPaletteFilterTestViewport())
			if lastErr == nil {
				if _, dialogOpen := tester.AccessByRole(ui.RoleDialog, ""); dialogOpen {
					lastErr = errors.New("palette dialog remains open after locate")
				} else if !desktopPaletteExactFocus(nodes, "mod."+id) {
					lastErr = errors.New("exact ID-labelled Library row does not own keyboard focus")
				} else {
					return
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("palette locate did not expose/focus exact ID %q with filters %q/%q/%q: search=%q status=%q type=%q locate=%q rows=%v; last=%v; nodes=%+v", id, search, status, modType, state.Search, state.Status, state.Type, state.LocateModID, tester.Texts(), lastErr, tester.AccessAll())
}

func desktopPaletteExactFocus(nodes []ui.AccessInfo, name string) bool {
	matches := 0
	focused := false
	for _, node := range nodes {
		if node.Name != name {
			continue
		}
		matches++
		focused = node.Focused
	}
	return matches == 1 && focused
}
