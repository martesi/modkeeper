//go:build e2e && !server

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/testenv"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type activationSelectionCompletion struct {
	operation string
	err       error
}

type activationSelectionForwarded struct {
	input     models.ActivateLibraryInput
	workspace *models.LibraryWorkspace
	err       error
}

type activationSelectionPathSet struct {
	fixtureRoot  string
	paths        map[string]string
	libraryRoots map[string]string
	gameRoots    map[string]string
	recovery     []string
}

type activationSelectionBackend struct {
	uiapp.Backend
	paths   activationSelectionPathSet
	results chan activationSelectionForwarded
	mu      sync.Mutex
	bulk    int
}

func (b *activationSelectionBackend) ActivateLibrary(input models.ActivateLibraryInput) (*models.LibraryWorkspace, error) {
	err := validateActivationSelectionActivationTarget(b.paths, input.LibraryID)
	var workspace *models.LibraryWorkspace
	if err == nil {
		workspace, err = b.Backend.ActivateLibrary(input)
	}
	b.results <- activationSelectionForwarded{input: input, workspace: workspace, err: err}
	return workspace, err
}

func (b *activationSelectionBackend) BulkUpdateMods(models.BulkUpdateModsInput) (*models.LibraryWorkspace, error) {
	b.mu.Lock()
	b.bulk++
	b.mu.Unlock()
	return nil, fmt.Errorf("bulk mutation is blocked in the read-only activation journey")
}

func (b *activationSelectionBackend) bulkCallCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.bulk
}

func preflightActivationSelectionParent(root string) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("activation sandbox root validation: %w", err)
	}
	paths := make(map[string]string, len(activationSelectionFixturePaths(filepath.Join(root, "fixture")))+12)
	for label, path := range activationSelectionFixturePaths(filepath.Join(root, "fixture")) {
		paths[label] = path
	}
	paths["task state"] = filepath.Join(root, "task-state")
	paths["nonce marker"] = filepath.Join(root, ".library-activation-selection-sandbox")
	paths["parent sentinel"] = filepath.Join(root, "parent-sentinel.txt")
	paths["child result"] = filepath.Join(root, activationSelectionResultFile)
	for label, path := range activationSelectionEnvironmentPaths(root) {
		paths[label] = path
	}
	for label, path := range paths {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s must be fresh: %w", label, err)
		}
	}
	return nil
}

func activationSelectionEnvironmentPaths(root string) map[string]string {
	return map[string]string{
		"home": filepath.Join(root, "home"), "config home": filepath.Join(root, "config-home"),
		"data home": filepath.Join(root, "data"), "cache home": filepath.Join(root, "cache"),
		"state home": filepath.Join(root, "state"), "runtime directory": filepath.Join(root, "runtime"),
		"temporary directory": filepath.Join(root, "tmp"),
	}
}

func createActivationSelectionEnvironment(root string) error {
	for _, path := range activationSelectionEnvironmentPaths(root) {
		if err := os.Mkdir(path, 0700); err != nil {
			return err
		}
	}
	return nil
}

func validateActivationSelectionSandbox(root, nonce string) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("activation child sandbox root validation: %w", err)
	}
	workingDirectory, err := os.Getwd()
	if err != nil || workingDirectory != root {
		return fmt.Errorf("child working directory=%q, want sandbox %q: %v", workingDirectory, root, err)
	}
	markerPath := filepath.Join(root, ".library-activation-selection-sandbox")
	markerInfo, err := os.Lstat(markerPath)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("parent nonce marker is not a regular file at %q: %v", markerPath, err)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || nonce == "" || string(marker) != nonce {
		return fmt.Errorf("child nonce does not match parent marker at %q: %v", markerPath, err)
	}
	for key, expected := range map[string]string{
		"HOME": filepath.Join(root, "home"), "USERPROFILE": filepath.Join(root, "home"),
		"XDG_CONFIG_HOME": filepath.Join(root, "config-home"), "XDG_DATA_HOME": filepath.Join(root, "data"),
		"XDG_CACHE_HOME": filepath.Join(root, "cache"), "XDG_STATE_HOME": filepath.Join(root, "state"),
		"XDG_RUNTIME_DIR": filepath.Join(root, "runtime"), "TMPDIR": filepath.Join(root, "tmp"),
		"TMP": filepath.Join(root, "tmp"), "TEMP": filepath.Join(root, "tmp"),
	} {
		if got := os.Getenv(key); got != expected {
			return fmt.Errorf("child %s=%q, want isolated path %q", key, got, expected)
		}
	}
	for label, path := range activationSelectionEnvironmentPaths(root) {
		pathInfo, statErr := os.Lstat(path)
		if statErr != nil || !pathInfo.IsDir() || pathInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s must be an isolated real directory at %q: %v", label, path, statErr)
		}
	}
	taskStatePath := filepath.Join(root, "task-state")
	if err := requireHiddenSelectionPathWithin(root, taskStatePath); err != nil {
		return fmt.Errorf("task state path containment: %w", err)
	}
	if err := requireFreshHiddenSelectionRoot(taskStatePath); err != nil {
		return fmt.Errorf("task state path must be fresh before the journey: %w", err)
	}
	resultPath := filepath.Join(root, activationSelectionResultFile)
	if err := requireHiddenSelectionPathWithin(root, resultPath); err != nil {
		return fmt.Errorf("child result path containment: %w", err)
	}
	if err := requireFreshHiddenSelectionRoot(resultPath); err != nil {
		return fmt.Errorf("child result path must remain fresh before the journey: %w", err)
	}
	if err := preflightActivationSelectionFixture(root, filepath.Join(root, "fixture")); err != nil {
		return fmt.Errorf("fresh fixture preflight: %w", err)
	}
	return nil
}

func preflightActivationSelectionFixture(parentRoot, fixtureRoot string) error {
	paths := activationSelectionFixturePaths(fixtureRoot)
	for label, path := range paths {
		if err := requireHiddenSelectionPathWithin(parentRoot, path); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s must be fresh: %w", label, err)
		}
	}
	return nil
}

type activationSelectionGame struct {
	root, install, serverMods, clientPlugins string
}

func activationSelectionGamePaths(root string) activationSelectionGame {
	return activationSelectionGame{
		root: root, install: filepath.Join(root, ".mod_keeper"),
		serverMods: filepath.Join(root, "SPT", "user", "mods"), clientPlugins: filepath.Join(root, "BepInEx", "plugins"),
	}
}

func activationSelectionFixturePaths(fixtureRoot string) map[string]string {
	alpha := activationSelectionGamePaths(filepath.Join(fixtureRoot, "game"))
	beta := activationSelectionGamePaths(filepath.Join(fixtureRoot, "game-beta"))
	return activationSelectionAllPaths(fixtureRoot, alpha, beta, filepath.Join(fixtureRoot, "config", "config.toml"),
		filepath.Join(fixtureRoot, "libraries", "alpha"), filepath.Join(fixtureRoot, "libraries", "beta"))
}

func activationSelectionActualPaths(fixtureRoot string, fixture *testkit.Fixture, betaGameRoot string) map[string]string {
	alpha := activationSelectionGame{root: fixture.Env.GameRoot, install: fixture.Env.LibraryRoot, serverMods: fixture.Env.ServerMods, clientPlugins: fixture.Env.ClientPlugins}
	beta := activationSelectionGamePaths(betaGameRoot)
	return activationSelectionAllPaths(fixtureRoot, alpha, beta, fixture.ConfigPath,
		filepath.Join(fixtureRoot, "libraries", "alpha"), filepath.Join(fixtureRoot, "libraries", "beta"))
}

func activationSelectionAllPaths(fixtureRoot string, alphaGame, betaGame activationSelectionGame, configPath, alphaRoot, betaRoot string) map[string]string {
	paths := map[string]string{
		"fixture root":       fixtureRoot,
		"application config": configPath,
		"archive Alpha":      filepath.Join(fixtureRoot, activationSelectionAlphaName+".zip"),
		"archive Beta":       filepath.Join(fixtureRoot, activationSelectionBetaName+".zip"),
	}
	addActivationSelectionGamePaths(paths, "Alpha", alphaGame)
	addActivationSelectionGamePaths(paths, "Beta", betaGame)
	addActivationSelectionLibraryPaths(paths, "Alpha", alphaRoot)
	addActivationSelectionLibraryPaths(paths, "Beta", betaRoot)
	return paths
}

func addActivationSelectionGamePaths(paths map[string]string, label string, game activationSelectionGame) {
	paths[label+" game root"] = game.root
	paths[label+" server destination"] = game.serverMods
	paths[label+" client destination"] = game.clientPlugins
	paths[label+" game config"] = filepath.Join(game.root, "BepInEx", "config")
	paths[label+" server executable"] = filepath.Join(game.root, "SPT", "SPT.Server.exe")
	paths[label+" server registry"] = filepath.Join(game.root, "SPT", "user", "sptRegistry", "registry.json")
	paths[label+" client executable"] = filepath.Join(game.root, "EscapeFromTarkov.exe")
	addActivationSelectionLibraryPaths(paths, label+" game install", game.install)
}

func createActivationSelectionBetaGame(t *testing.T, fixtureRoot, gameRoot string) error {
	t.Helper()
	game := activationSelectionGamePaths(gameRoot)
	paths := map[string]string{}
	addActivationSelectionGamePaths(paths, "Beta", game)
	for label, path := range paths {
		if err := requireHiddenSelectionPathWithin(fixtureRoot, path); err != nil {
			return fmt.Errorf("Beta %s path: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("Beta %s path must be fresh: %w", label, err)
		}
	}
	for _, directory := range []string{
		game.install, filepath.Join(game.install, "mods"), filepath.Join(game.install, "staging"), filepath.Join(game.install, "backups"),
		game.serverMods, game.clientPlugins, filepath.Join(game.root, "BepInEx", "config"),
	} {
		if err := os.MkdirAll(directory, 0700); err != nil {
			return err
		}
	}
	testenv.WriteTree(t, game.root, map[string]string{
		filepath.Join("SPT", "SPT.Server.exe"):                       "dummy",
		filepath.Join("SPT", "user", "sptRegistry", "registry.json"): `{"SPT_Version":"SPT 4.0.11 - 278e72"}`,
		"EscapeFromTarkov.exe":                                       "dummy",
	})
	return nil
}

func addActivationSelectionLibraryPaths(paths map[string]string, label, root string) {
	paths[label+" library root"] = root
	paths[label+" library mods"] = filepath.Join(root, "mods")
	paths[label+" library staging"] = filepath.Join(root, "staging")
	paths[label+" library backups"] = filepath.Join(root, "backups")
	paths[label+" library manifest"] = filepath.Join(root, "manifest.toml")
	paths[label+" library cache"] = filepath.Join(root, "cache.toml")
	paths[label+" deployment state"] = filepath.Join(root, "deployment-v2.toml")
	paths[label+" sync intent"] = filepath.Join(root, "sync-intent.toml")
}

func activationSelectionLibraryPaths(alphaRoot, betaRoot string) map[string]string {
	paths := map[string]string{}
	addActivationSelectionLibraryPaths(paths, "Alpha", alphaRoot)
	addActivationSelectionLibraryPaths(paths, "Beta", betaRoot)
	return paths
}

func activationSelectionActivationPaths(fixtureRoot string, fixture *testkit.Fixture, betaGameRoot, alphaRoot, betaRoot, alphaID, betaID string) activationSelectionPathSet {
	paths := activationSelectionActualPaths(fixtureRoot, fixture, betaGameRoot)
	alphaGame := activationSelectionGamePaths(fixture.Env.GameRoot)
	betaGame := activationSelectionGamePaths(betaGameRoot)
	return activationSelectionPathSet{
		fixtureRoot:  fixtureRoot,
		paths:        paths,
		libraryRoots: map[string]string{alphaID: alphaRoot, betaID: betaRoot},
		gameRoots:    map[string]string{alphaID: fixture.Env.GameRoot, betaID: betaGameRoot},
		recovery:     []string{alphaGame.install, betaGame.install, alphaRoot, betaRoot},
	}
}

func validateActivationSelectionActivationTarget(paths activationSelectionPathSet, libraryID string) error {
	if paths.fixtureRoot == "" || len(paths.paths) == 0 || len(paths.libraryRoots) == 0 {
		return fmt.Errorf("activation path set is incomplete")
	}
	if paths.libraryRoots[libraryID] == "" {
		return fmt.Errorf("library ID %q is not mapped to a disposable target", libraryID)
	}
	if err := validateHiddenSelectionPaths(paths.fixtureRoot, paths.paths); err != nil {
		return err
	}
	for _, root := range paths.recovery {
		if err := activationSelectionRecoveryClean(root); err != nil {
			return fmt.Errorf("recovery preflight for %q: %w", root, err)
		}
	}
	return nil
}

func activationSelectionInstallArchive(t *testing.T, fixture *testkit.Fixture, fixtureRoot, betaGameRoot, libraryRoot, archiveName string) {
	t.Helper()
	paths := activationSelectionActualPaths(fixtureRoot, fixture, betaGameRoot)
	if err := validateHiddenSelectionPaths(fixtureRoot, paths); err != nil {
		t.Fatalf("actual install and recovery paths before archive %s: %v", archiveName, err)
	}
	if err := activationSelectionRecoveryClean(libraryRoot); err != nil {
		t.Fatalf("recovery roots before archive %s: %v", archiveName, err)
	}
	archivePath := filepath.Join(fixtureRoot, archiveName+".zip")
	if err := requireHiddenSelectionPathWithin(fixtureRoot, archivePath); err != nil {
		t.Fatalf("archive path containment: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(archivePath); err != nil {
		t.Fatalf("archive path must be fresh: %v", err)
	}
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatalf("no active library before installing %s", archiveName)
	}
	wantLibraryName := "Alpha"
	if libraryRoot == filepath.Join(fixtureRoot, "libraries", "beta") {
		wantLibraryName = "Beta"
	}
	if got := activationSelectionLibraryName(workspace, *workspace.ActiveLibraryID); got != wantLibraryName {
		t.Fatalf("active library before %s archive install=%q; want %s", archiveName, got, wantLibraryName)
	}
	if _, err := fixture.App.InstallModArchives(models.InstallModArchivesInput{
		TaskID: "activation-selection-" + archiveName, LibraryID: *workspace.ActiveLibraryID, ArchivePaths: []string{fixture.WriteArchive(archiveName, "payload.txt")},
	}); err != nil {
		t.Fatalf("install real %s archive: %v", archiveName, err)
	}
	fixture.App.Library.Wait()
	workspace = fixture.Workspace()
	if len(workspace.ModsByLibraryID[*workspace.ActiveLibraryID]) != 1 {
		t.Fatalf("workspace after installing %s = %+v; want exactly one mod", archiveName, workspace)
	}
	if _, err := activationSelectionFindMod(workspace, *workspace.ActiveLibraryID, archiveName); err != nil {
		t.Fatalf("installed archive identity for %s: %v", archiveName, err)
	}
}

func activationSelectionRecoveryClean(root string) error {
	for _, name := range []string{"staging", "backups"} {
		path := filepath.Join(root, name)
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is not a real recovery directory: %v", path, err)
		}
		entries, err := os.ReadDir(path)
		if err != nil || len(entries) != 0 {
			return fmt.Errorf("%s entries=%v err=%v; want empty", path, entries, err)
		}
	}
	for _, name := range []string{"deployment-v2.toml", "sync-intent.toml"} {
		path := filepath.Join(root, name)
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return fmt.Errorf("recovery file %s exists or is unreadable: %v", path, err)
		}
	}
	return nil
}

func requireActivationSelectionLibrary(t *testing.T, workspace *models.LibraryWorkspace, name string) string {
	t.Helper()
	if workspace == nil {
		t.Fatalf("workspace is nil while resolving %s", name)
	}
	if len(workspace.Libraries) == 0 {
		t.Fatalf("workspace has no registered libraries while resolving %s", name)
	}
	var id string
	for _, entry := range workspace.Libraries {
		if entry.Summary != nil && entry.Summary.Name == name {
			if id != "" || entry.Summary.ID == "" {
				t.Fatalf("library %s has duplicate or empty ID: %+v", name, workspace.Libraries)
			}
			id = entry.Summary.ID
		}
	}
	if id == "" {
		t.Fatalf("workspace does not contain registered library %s: %+v", name, workspace.Libraries)
	}
	return id
}

func assertActivationSelectionLibraryLocations(t *testing.T, workspace *models.LibraryWorkspace, alphaID, betaID, alphaGameRoot, betaGameRoot, alphaRoot, betaRoot string) {
	t.Helper()
	if workspace == nil || len(workspace.Libraries) != 2 {
		t.Fatalf("registered library workspace=%+v; want exactly Alpha and Beta", workspace)
	}
	want := map[string]struct{ name, gameRoot, libraryRoot string }{
		alphaID: {name: "Alpha", gameRoot: alphaGameRoot, libraryRoot: alphaRoot},
		betaID:  {name: "Beta", gameRoot: betaGameRoot, libraryRoot: betaRoot},
	}
	seen := make(map[string]bool, len(want))
	for _, entry := range workspace.Libraries {
		if entry.Summary == nil || entry.Stub != nil {
			t.Fatalf("registered library entry=%+v; want a resolved summary", entry)
		}
		summary := entry.Summary
		expected, ok := want[summary.ID]
		if !ok || seen[summary.ID] {
			t.Fatalf("registered library identity=%+v; want distinct Alpha/Beta IDs %q and %q", summary, alphaID, betaID)
		}
		seen[summary.ID] = true
		if summary.Name != expected.name || filepath.Clean(summary.GameRoot) != filepath.Clean(expected.gameRoot) || filepath.Clean(summary.LibraryRoot) != filepath.Clean(expected.libraryRoot) {
			t.Fatalf("registered %s location name/game/library=%q/%q/%q; want %q/%q/%q", expected.name, summary.Name, summary.GameRoot, summary.LibraryRoot, expected.name, expected.gameRoot, expected.libraryRoot)
		}
	}
	if len(seen) != len(want) {
		t.Fatalf("registered library IDs=%v; want exactly Alpha/Beta %q/%q", seen, alphaID, betaID)
	}
}

func activationSelectionLibraryName(workspace *models.LibraryWorkspace, libraryID string) string {
	if workspace == nil {
		return ""
	}
	for _, entry := range workspace.Libraries {
		if entry.Summary != nil && entry.Summary.ID == libraryID {
			return entry.Summary.Name
		}
	}
	return ""
}

func requireActivationSelectionInstalledMod(t *testing.T, workspace *models.LibraryWorkspace, libraryID, name string) string {
	t.Helper()
	mod, err := activationSelectionFindMod(workspace, libraryID, name)
	if err != nil {
		t.Fatal(err)
	}
	return mod.ID
}

func activationSelectionFindMod(workspace *models.LibraryWorkspace, libraryID, name string) (models.ModSummary, error) {
	if workspace == nil {
		return models.ModSummary{}, fmt.Errorf("workspace is nil")
	}
	mods := workspace.ModsByLibraryID[libraryID]
	if len(mods) != 1 {
		return models.ModSummary{}, fmt.Errorf("library %q has %d installed mods, want one: %+v", libraryID, len(mods), mods)
	}
	mod := mods[0]
	if mod.ID == "" || mod.LibraryID != libraryID || mod.Name != name || !mod.IsEnabled {
		return models.ModSummary{}, fmt.Errorf("installed mod summary=%+v; want exact enabled %s in library %q", mod, name, libraryID)
	}
	return mod, nil
}

func activationSelectionModSnapshot(workspace *models.LibraryWorkspace, alphaID, betaID string) map[string]models.ModSummary {
	result := make(map[string]models.ModSummary, 2)
	for _, libraryID := range []string{alphaID, betaID} {
		for _, mod := range workspace.ModsByLibraryID[libraryID] {
			result[mod.ID] = mod
		}
	}
	return result
}

func assertActivationSelectionWorkspace(t *testing.T, workspace *models.LibraryWorkspace, activeID, alphaID, betaID string, expected map[string]models.ModSummary) {
	t.Helper()
	if workspace == nil || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != activeID {
		t.Fatalf("active workspace ID=%v; want %q: %+v", activationSelectionActiveID(workspace), activeID, workspace)
	}
	if len(workspace.Libraries) != 2 || len(workspace.ModsByLibraryID) != 2 {
		t.Fatalf("live workspace has %d libraries and %d mod sets; want two each: %+v", len(workspace.Libraries), len(workspace.ModsByLibraryID), workspace)
	}
	got := activationSelectionModSnapshot(workspace, alphaID, betaID)
	if len(got) != 2 || !reflect.DeepEqual(got, expected) {
		t.Fatalf("live Alpha/Beta mods changed across activation: got=%+v want=%+v", got, expected)
	}
}

func activationSelectionActiveID(workspace *models.LibraryWorkspace) any {
	if workspace == nil {
		return nil
	}
	return workspace.ActiveLibraryID
}

func assertActivationSelectionSession(t *testing.T, bus *uiapp.EventBus, activeID, alphaID, betaID string, expected map[string]models.ModSummary) {
	t.Helper()
	if bus.SessionState() == nil {
		t.Fatal("production root has no session state")
	}
	assertActivationSelectionWorkspace(t, bus.SessionState().Workspace(), activeID, alphaID, betaID, expected)
}
