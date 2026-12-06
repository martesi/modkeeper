//go:build e2e && !server

package main

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type desktopPaletteFixtureEntry struct {
	Mode      os.FileMode
	Directory bool
	Contents  string
}

func snapshotDesktopPaletteSandbox(t *testing.T, root string) map[string]desktopPaletteFixtureEntry {
	t.Helper()
	entries := make(map[string]desktopPaletteFixtureEntry)
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("unexpected sandbox symlink %q", path)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		snapshot := desktopPaletteFixtureEntry{Mode: info.Mode().Perm(), Directory: entry.IsDir()}
		if !entry.IsDir() {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("sandbox entry %q is not a regular file: %s", path, info.Mode())
			}
			contents, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			snapshot.Contents = string(contents)
		}
		entries[relative] = snapshot
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot disposable sandbox tree %q: %v", root, err)
	}
	return entries
}

type desktopPaletteMutationObserver struct {
	uiapp.Backend
	mu    sync.Mutex
	calls []string
}

func (b *desktopPaletteMutationObserver) recordMutation(name string) {
	b.mu.Lock()
	b.calls = append(b.calls, name)
	b.mu.Unlock()
}

func (b *desktopPaletteMutationObserver) mutationSnapshot() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.calls...)
}

func (b *desktopPaletteMutationObserver) ForgeDownloadVersion(input models.ForgeDownloadVersionInput) (*models.OperationAccepted, error) {
	b.recordMutation("ForgeDownloadVersion")
	return b.Backend.ForgeDownloadVersion(input)
}

func (b *desktopPaletteMutationObserver) ForgeMatchInstalledMod(input models.ForgeMatchInstalledModInput) (*models.LibraryWorkspace, error) {
	b.recordMutation("ForgeMatchInstalledMod")
	return b.Backend.ForgeMatchInstalledMod(input)
}

func (b *desktopPaletteMutationObserver) CreateLibrary(input models.CreateLibraryInput) (*models.LibraryWorkspace, error) {
	b.recordMutation("CreateLibrary")
	return b.Backend.CreateLibrary(input)
}

func (b *desktopPaletteMutationObserver) ActivateLibrary(input models.ActivateLibraryInput) (*models.LibraryWorkspace, error) {
	b.recordMutation("ActivateLibrary")
	return b.Backend.ActivateLibrary(input)
}

func (b *desktopPaletteMutationObserver) RenameLibrary(input models.RenameLibraryInput) (*models.LibraryWorkspace, error) {
	b.recordMutation("RenameLibrary")
	return b.Backend.RenameLibrary(input)
}

func (b *desktopPaletteMutationObserver) DeleteLibrary(input models.DeleteLibraryInput) (*models.LibraryWorkspace, error) {
	b.recordMutation("DeleteLibrary")
	return b.Backend.DeleteLibrary(input)
}

func (b *desktopPaletteMutationObserver) BulkUpdateMods(input models.BulkUpdateModsInput) (*models.LibraryWorkspace, error) {
	b.recordMutation("BulkUpdateMods")
	return b.Backend.BulkUpdateMods(input)
}

func (b *desktopPaletteMutationObserver) SyncMods(input models.SyncModsInput) (*models.OperationAccepted, error) {
	b.recordMutation("SyncMods")
	return b.Backend.SyncMods(input)
}

func (b *desktopPaletteMutationObserver) SetDeploymentPolicy(input models.SetDeploymentPolicyInput) (*models.LibraryWorkspace, error) {
	b.recordMutation("SetDeploymentPolicy")
	return b.Backend.SetDeploymentPolicy(input)
}

func (b *desktopPaletteMutationObserver) InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	b.recordMutation("InstallModArchives")
	return b.Backend.InstallModArchives(input)
}

func (b *desktopPaletteMutationObserver) CancelTask(taskID, libraryID string) error {
	b.recordMutation("CancelTask")
	return b.Backend.CancelTask(taskID, libraryID)
}

func (b *desktopPaletteMutationObserver) RebuildLibraryCache(input models.RebuildLibraryCacheInput) (*models.OperationAccepted, error) {
	b.recordMutation("RebuildLibraryCache")
	return b.Backend.RebuildLibraryCache(input)
}

func (b *desktopPaletteMutationObserver) SaveSettings(settings config.AppSettings) (config.AppSettings, error) {
	b.recordMutation("SaveSettings")
	return b.Backend.SaveSettings(settings)
}

func desktopPaletteFilterJourneyChild(t *testing.T, root string) {
	t.Helper()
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
	fixture.InstallArchives(serverArchive, clientArchive)

	workspace = fixture.Workspace()
	mods := workspace.ModsByLibraryID[libraryID]
	serverMod, serverFound := desktopPaletteFindMod(mods, desktopPaletteServerMod)
	clientMod, clientFound := desktopPaletteFindMod(mods, desktopPaletteClientMod)
	if len(mods) != 2 || !serverFound || !clientFound || serverMod.ID == clientMod.ID ||
		serverMod.Type != models.ModTypeServer || clientMod.Type != models.ModTypeClient || !serverMod.IsEnabled || !clientMod.IsEnabled {
		t.Fatalf("real archive installs = %+v; want distinct enabled server A and client B", mods)
	}
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir,
		fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath,
	); err != nil {
		t.Fatalf("actual paths after real archive installation: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, fixture.Env.GameRoot)
	if _, err := fixture.App.BulkUpdateMods(models.BulkUpdateModsInput{LibraryID: libraryID, ModIDs: []string{clientMod.ID}, Action: models.BulkActionDisable}); err != nil {
		t.Fatalf("disable client B during fixture setup: %v", err)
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
	tester := ui.NewTester(RootView(observedBackend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	if libraryState == nil {
		t.Fatal("production desktop root did not expose its Library state to the test observer")
	}
	if err := tester.Click("List view"); err != nil {
		t.Fatalf("select production Library list view: %v; UI=%q", err, tester.Texts())
	}
	waitForDesktopPaletteRow(t, tester, serverMod.ID)
	waitForDesktopPaletteRow(t, tester, clientMod.ID)
	if err := validateLibrarySortRows(tester.AccessAll(), []librarySortExpectedRow{{ID: serverMod.ID, Name: desktopPaletteServerMod}, {ID: clientMod.ID, Name: desktopPaletteClientMod}}, ui.Rect{X: 0, Y: 0, W: 1200, H: 800}); err != nil {
		t.Fatalf("production Library must show both exact installed rows before filtering: %v; nodes=%+v", err, tester.AccessAll())
	}
	if err := tester.Click("Select " + desktopPaletteServerMod); err != nil {
		t.Fatalf("select server A before palette locate: %v; UI=%q", err, tester.Texts())
	}
	if !libraryState.Selection[serverMod.ID] {
		t.Fatal("selecting server A did not update Library selection")
	}
	selectDesktopPaletteLibraryFilter(t, tester, "Filter", "Enabled only")
	selectDesktopPaletteLibraryFilter(t, tester, "Mod type", "Server mods")
	if libraryState.Status != "enabled" || libraryState.Type != "server" {
		t.Fatalf("initial status/type filters = %q/%q; want enabled/server", libraryState.Status, libraryState.Type)
	}
	if err := validateLibrarySortRows(tester.AccessAll(), []librarySortExpectedRow{{ID: serverMod.ID, Name: desktopPaletteServerMod}}, ui.Rect{X: 0, Y: 0, W: 1200, H: 800}); err != nil {
		t.Fatalf("enabled/server filters must hide disabled client B and retain server A: %v; nodes=%+v", err, tester.AccessAll())
	}

	workspaceBeforeLocate := desktopPaletteWorkspaceSnapshot(fixture.Workspace())
	filesBeforeLocate := snapshotDesktopPaletteSandbox(t, root)
	if attempts := bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("task attempts before locate = %+v; want none", attempts)
	}
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type(desktopPaletteClientMod)
	if !tester.HasText("Locate") || !tester.HasText(desktopPaletteClientMod) {
		t.Fatalf("palette did not expose exact hidden client B: %q", tester.Texts())
	}
	tester.Key(0, ui.KeyEnter)
	waitForDesktopPaletteLocatedRow(t, tester, libraryState, clientMod.ID, desktopPaletteClientMod, desktopPaletteClientMod, "all", "all")
	if libraryState.Selection[serverMod.ID] != true {
		t.Fatal("first locate changed the existing server A selection")
	}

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

	fixture.App.Library.Wait()
	if attempts := bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("palette/filter-only journey admitted task attempts: %+v", attempts)
	}
	if calls := observedBackend.mutationSnapshot(); len(calls) != 0 {
		t.Fatalf("palette/filter-only journey called mutation endpoints: %v", calls)
	}
	workspaceAfterLocate := desktopPaletteWorkspaceSnapshot(fixture.Workspace())
	if !reflect.DeepEqual(workspaceBeforeLocate, workspaceAfterLocate) {
		t.Fatalf("real backend workspace changed after locate: before=%+v after=%+v", workspaceBeforeLocate, workspaceAfterLocate)
	}
	filesAfterLocate := snapshotDesktopPaletteSandbox(t, root)
	if !reflect.DeepEqual(filesBeforeLocate, filesAfterLocate) {
		t.Fatalf("sandbox files changed after locate: before paths=%v after paths=%v", desktopPaletteFixturePaths(filesBeforeLocate), desktopPaletteFixturePaths(filesAfterLocate))
	}
}

func desktopPaletteWorkspaceSnapshot(workspace *models.LibraryWorkspace) *models.LibraryWorkspace {
	if workspace == nil {
		return nil
	}
	snapshot := *workspace
	// Workspace() advances this read-observation counter on every capture.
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
			lastErr = validateLibrarySortRows(tester.AccessAll(), []librarySortExpectedRow{{ID: id, Name: name}}, ui.Rect{X: 0, Y: 0, W: 1200, H: 800})
			if lastErr == nil && tester.Focused("mod."+id) {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("palette locate did not expose/focus exact ID %q with filters %q/%q/%q: search=%q status=%q type=%q locate=%q rows=%v; last=%v; nodes=%+v", id, search, status, modType, state.Search, state.Status, state.Type, state.LocateModID, tester.Texts(), lastErr, tester.AccessAll())
}

func desktopPaletteFixturePaths(entries map[string]desktopPaletteFixtureEntry) []string {
	paths := make([]string, 0, len(entries))
	for path := range entries {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}
