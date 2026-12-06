//go:build e2e && !server

package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/modmanager"
	"github.com/martes/modkeeper/uiapp"
)

const (
	desktopPaletteFilterResultFile    = "desktop-palette-filter-result.json"
	desktopPaletteFilterResultVersion = 1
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

func desktopPaletteFixturePaths(entries map[string]desktopPaletteFixtureEntry) []string {
	paths := make([]string, 0, len(entries))
	for path := range entries {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

type desktopPaletteFilterChildResult struct {
	Version      int    `json:"version"`
	Nonce        string `json:"nonce"`
	LibraryID    string `json:"libraryId"`
	ServerModID  string `json:"serverModId"`
	ClientModID  string `json:"clientModId"`
	ServerActive bool   `json:"serverActive"`
	ClientActive bool   `json:"clientActive"`
}

func writeDesktopPaletteFilterChildResult(root string, result desktopPaletteFilterChildResult) error {
	if err := validateDesktopPaletteFilterChildResult(result, result.Nonce); err != nil {
		return fmt.Errorf("validate child result before write: %w", err)
	}
	path := filepath.Join(root, desktopPaletteFilterResultFile)
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		return fmt.Errorf("child result path containment: %w", err)
	}
	if err := requireFreshHiddenSelectionRoot(path); err != nil {
		return fmt.Errorf("child result path must be fresh: %w", err)
	}
	data, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encode child result: %w", err)
	}
	if len(data)+1 > 4096 {
		return fmt.Errorf("encoded child result is %d bytes; maximum is 4096", len(data)+1)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("create child result: %w", err)
	}
	if err := file.Chmod(0600); err != nil {
		closeErr := file.Close()
		if closeErr != nil {
			return fmt.Errorf("set child result permissions: %v; close: %w", err, closeErr)
		}
		return fmt.Errorf("set child result permissions: %w", err)
	}
	_, writeErr := file.Write(append(data, '\n'))
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil {
		return fmt.Errorf("write child result: %w", writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close child result: %w", closeErr)
	}
	return nil
}

func validateDesktopPaletteFilterChildResult(result desktopPaletteFilterChildResult, expectedNonce string) error {
	if result.Version != desktopPaletteFilterResultVersion {
		return fmt.Errorf("result version %d; want %d", result.Version, desktopPaletteFilterResultVersion)
	}
	if expectedNonce == "" || result.Nonce != expectedNonce {
		return fmt.Errorf("result nonce does not match parent nonce")
	}
	for label, id := range map[string]string{
		"library": result.LibraryID, "server mod": result.ServerModID, "client mod": result.ClientModID,
	} {
		if !desktopPaletteFilterSafeID(id) {
			return fmt.Errorf("%s ID %q is not a safe path component", label, id)
		}
	}
	if result.ServerModID == result.ClientModID {
		return fmt.Errorf("server and client mod IDs are not distinct")
	}
	if !result.ServerActive || result.ClientActive {
		return fmt.Errorf("captured enabled states are server=%t client=%t; want true/false", result.ServerActive, result.ClientActive)
	}
	return nil
}

func desktopPaletteFilterSafeID(id string) bool {
	return id != "" && id != "." && id != ".." && filepath.Clean(id) == id && filepath.Base(id) == id && !strings.ContainsAny(id, `/\\:`)
}

func readDesktopPaletteFilterChildResult(t *testing.T, root, nonce string) desktopPaletteFilterChildResult {
	t.Helper()
	path := filepath.Join(root, desktopPaletteFilterResultFile)
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		t.Fatalf("parent result path containment: %v", err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		t.Fatalf("child result must be a regular mode-0600 file: info=%v err=%v", info, err)
	}
	if info.Size() <= 0 || info.Size() > 4096 {
		t.Fatalf("child result size=%d; want 1..4096 bytes", info.Size())
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open child result: %v", err)
	}
	contents, readErr := io.ReadAll(io.LimitReader(file, 4097))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil || len(contents) == 0 || len(contents) > 4096 {
		t.Fatalf("read bounded child result (%d bytes): read=%v close=%v", len(contents), readErr, closeErr)
	}
	decoder := json.NewDecoder(strings.NewReader(string(contents)))
	decoder.DisallowUnknownFields()
	var result desktopPaletteFilterChildResult
	if err := decoder.Decode(&result); err != nil {
		t.Fatalf("decode child result: %v", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatalf("child result has trailing JSON or unreadable suffix: %v", err)
	}
	if err := validateDesktopPaletteFilterChildResult(result, nonce); err != nil {
		t.Fatalf("child result integrity: %v", err)
	}
	return result
}

func verifyDesktopPaletteFilterArtifacts(t *testing.T, root, nonce string) {
	t.Helper()
	result := readDesktopPaletteFilterChildResult(t, root, nonce)
	fixtureRoot := filepath.Join(root, "fixture")
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	serverModRoot := filepath.Join(libraryRoot, "mods", result.ServerModID)
	clientModRoot := filepath.Join(libraryRoot, "mods", result.ClientModID)
	paths := map[string]string{
		"game root":                   gameRoot,
		"game deployment":             deploymentRoot,
		"game deployment mods":        filepath.Join(deploymentRoot, "mods"),
		"game deployment staging":     filepath.Join(deploymentRoot, "staging"),
		"game deployment backups":     filepath.Join(deploymentRoot, "backups"),
		"server destination":          filepath.Join(gameRoot, "SPT", "user", "mods"),
		"client destination":          filepath.Join(gameRoot, "BepInEx", "plugins"),
		"config":                      filepath.Join(fixtureRoot, "config", "config.toml"),
		"server archive":              filepath.Join(fixtureRoot, desktopPaletteServerMod+".zip"),
		"client archive":              filepath.Join(fixtureRoot, desktopPaletteClientMod+".zip"),
		"library root":                libraryRoot,
		"library manifest":            filepath.Join(libraryRoot, "manifest.toml"),
		"library cache":               filepath.Join(libraryRoot, "cache.toml"),
		"library mods":                filepath.Join(libraryRoot, "mods"),
		"library staging":             filepath.Join(libraryRoot, "staging"),
		"library backups":             filepath.Join(libraryRoot, "backups"),
		"deployment state":            filepath.Join(libraryRoot, "deployment-v2.toml"),
		"sync intent":                 filepath.Join(libraryRoot, "sync-intent.toml"),
		"server mod manifest path":    filepath.Join(serverModRoot, "manifest.toml"),
		"client mod manifest":         filepath.Join(clientModRoot, "manifest.toml"),
		"server payload":              filepath.Join(serverModRoot, "SPT", "user", "mods", desktopPaletteServerMod, "payload.txt"),
		"client payload":              filepath.Join(clientModRoot, "BepInEx", "plugins", desktopPaletteClientMod, "entry.dll"),
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, paths); err != nil {
		t.Fatalf("parent read-only artifact path containment/symlink checks: %v", err)
	}
	if err := requireHiddenSelectionPathWithin(root, filepath.Join(root, "task-state")); err != nil {
		t.Fatalf("parent task-state path containment: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(filepath.Join(root, "task-state")); err != nil {
		t.Fatalf("task state must remain absent after the palette-only journey: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, gameRoot)
	verifyDesktopPaletteFilterConfig(t, filepath.Join(fixtureRoot, "config", "config.toml"), libraryRoot, result.LibraryID)
	verifyDesktopPaletteFilterManifest(t, filepath.Join(libraryRoot, "manifest.toml"), result)
	verifyDesktopPaletteFilterModManifest(t, filepath.Join(clientModRoot, "manifest.toml"), result.ClientModID, desktopPaletteClientMod, models.ModTypeClient, result.ClientActive)
	verifyDesktopPaletteFilterArchive(t, paths["server archive"], "SPT/user/mods/"+desktopPaletteServerMod+"/payload.txt")
	verifyDesktopPaletteFilterArchive(t, paths["client archive"], "BepInEx/plugins/"+desktopPaletteClientMod+"/entry.dll")
	verifyDesktopPaletteFilterPayload(t, paths["server payload"])
	verifyDesktopPaletteFilterPayload(t, paths["client payload"])
}

func TestDesktopPaletteFilterArtifactCheckerAcceptsArchiveInstalledServer(t *testing.T) {
	root := t.TempDir()
	nonce := "artifact-checker-test-nonce"
	result := desktopPaletteFilterChildResult{
		Version:      desktopPaletteFilterResultVersion,
		Nonce:        nonce,
		LibraryID:    "artifact-checker-library",
		ServerModID:  "archive-installed-server-id",
		ClientModID:  "toggled-client-id",
		ServerActive: true,
		ClientActive: false,
	}
	if err := writeDesktopPaletteFilterChildResult(root, result); err != nil {
		t.Fatalf("write bounded fixture child result: %v", err)
	}

	fixtureRoot := filepath.Join(root, "fixture")
	gameRoot := filepath.Join(fixtureRoot, "game")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	serverModRoot := filepath.Join(libraryRoot, "mods", result.ServerModID)
	clientModRoot := filepath.Join(libraryRoot, "mods", result.ClientModID)
	for _, directory := range []string{
		fixtureRoot,
		filepath.Join(gameRoot, ".mod_keeper", "mods"),
		filepath.Join(gameRoot, ".mod_keeper", "staging"),
		filepath.Join(gameRoot, ".mod_keeper", "backups"),
		filepath.Join(libraryRoot, "staging"),
		filepath.Join(libraryRoot, "backups"),
		filepath.Join(serverModRoot, "SPT", "user", "mods", desktopPaletteServerMod),
		filepath.Join(clientModRoot, "BepInEx", "plugins", desktopPaletteClientMod),
	} {
		if err := os.MkdirAll(directory, 0700); err != nil {
			t.Fatalf("create disposable artifact fixture directory %q: %v", directory, err)
		}
	}

	activeLibraryID := result.LibraryID
	writeDesktopPaletteFilterTestTOML(t, filepath.Join(fixtureRoot, "config", "config.toml"), config.AppConfig{
		KnownLibraries: []config.KnownLibrary{{ID: result.LibraryID, LibraryRoot: libraryRoot}},
		AppState:       config.AppState{ActiveLibraryID: &activeLibraryID},
	})
	writeDesktopPaletteFilterTestTOML(t, filepath.Join(libraryRoot, "manifest.toml"), desktopPaletteFilterLibraryManifest{
		ID: result.LibraryID,
		Mods: map[string]models.Mod{
			result.ServerModID: {ID: result.ServerModID, Name: desktopPaletteServerMod, Type: models.ModTypeServer, Enabled: true},
			result.ClientModID: {ID: result.ClientModID, Name: desktopPaletteClientMod, Type: models.ModTypeClient, Enabled: false},
		},
	})
	writeDesktopPaletteFilterTestTOML(t, filepath.Join(clientModRoot, "manifest.toml"), modmanager.Manifest{
		ID: result.ClientModID, Name: desktopPaletteClientMod, Type: string(models.ModTypeClient), IsActive: false,
	})

	for _, payload := range []string{
		filepath.Join(serverModRoot, "SPT", "user", "mods", desktopPaletteServerMod, "payload.txt"),
		filepath.Join(clientModRoot, "BepInEx", "plugins", desktopPaletteClientMod, "entry.dll"),
	} {
		if err := os.WriteFile(payload, []byte("test archive"), 0600); err != nil {
			t.Fatalf("write installed archive payload %q: %v", payload, err)
		}
	}
	for path, entry := range map[string]string{
		filepath.Join(fixtureRoot, desktopPaletteServerMod+".zip"): "SPT/user/mods/" + desktopPaletteServerMod + "/payload.txt",
		filepath.Join(fixtureRoot, desktopPaletteClientMod+".zip"): "BepInEx/plugins/" + desktopPaletteClientMod + "/entry.dll",
	} {
		if err := writeDesktopPaletteFilterTestArchive(path, entry); err != nil {
			t.Fatalf("write persisted archive %q: %v", path, err)
		}
	}
	if err := requireFreshHiddenSelectionRoot(filepath.Join(serverModRoot, "manifest.toml")); err != nil {
		t.Fatalf("archive replacement should leave no per-mod server manifest: %v", err)
	}

	verifyDesktopPaletteFilterArtifacts(t, root, nonce)
}

func writeDesktopPaletteFilterTestTOML(t *testing.T, path string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatalf("create TOML fixture parent for %q: %v", path, err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatalf("create TOML fixture %q: %v", path, err)
	}
	if err := toml.NewEncoder(file).Encode(value); err != nil {
		_ = file.Close()
		t.Fatalf("encode TOML fixture %q: %v", path, err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close TOML fixture %q: %v", path, err)
	}
}

func writeDesktopPaletteFilterTestArchive(path, entry string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	archive := zip.NewWriter(file)
	member, createErr := archive.Create(entry)
	var writeErr error
	if createErr == nil {
		_, writeErr = io.WriteString(member, "test archive")
	}
	archiveErr := archive.Close()
	fileErr := file.Close()
	if createErr != nil {
		return createErr
	}
	if writeErr != nil {
		return writeErr
	}
	if archiveErr != nil {
		return archiveErr
	}
	return fileErr
}

func verifyDesktopPaletteFilterConfig(t *testing.T, path, libraryRoot, libraryID string) {
	t.Helper()
	var appConfig config.AppConfig
	if _, err := toml.DecodeFile(path, &appConfig); err != nil {
		t.Fatalf("decode persisted palette fixture config: %v", err)
	}
	if len(appConfig.KnownLibraries) != 1 || appConfig.KnownLibraries[0].ID != libraryID || filepath.Clean(appConfig.KnownLibraries[0].LibraryRoot) != libraryRoot {
		t.Fatalf("persisted known libraries=%+v; want exact child library ID %q and root %q", appConfig.KnownLibraries, libraryID, libraryRoot)
	}
	if appConfig.AppState.ActiveLibraryID == nil || *appConfig.AppState.ActiveLibraryID != libraryID {
		t.Fatalf("persisted active library=%v; want child library ID %q", appConfig.AppState.ActiveLibraryID, libraryID)
	}
}

type desktopPaletteFilterLibraryManifest struct {
	ID   string                `toml:"id"`
	Name string                `toml:"name"`
	Mods map[string]models.Mod `toml:"mods"`
}

func verifyDesktopPaletteFilterManifest(t *testing.T, path string, result desktopPaletteFilterChildResult) {
	t.Helper()
	var manifest desktopPaletteFilterLibraryManifest
	metadata, err := toml.DecodeFile(path, &manifest)
	if err != nil {
		t.Fatalf("decode persisted palette library manifest: %v", err)
	}
	if manifest.ID != result.LibraryID || len(manifest.Mods) != 2 {
		t.Fatalf("persisted library ID/mod count=%q/%d; want result ID %q and two exact mod IDs", manifest.ID, len(manifest.Mods), result.LibraryID)
	}
	for _, want := range []struct {
		id      string
		name    string
		kind    models.ModType
		active  bool
	}{{result.ServerModID, desktopPaletteServerMod, models.ModTypeServer, result.ServerActive}, {result.ClientModID, desktopPaletteClientMod, models.ModTypeClient, result.ClientActive}} {
		if !metadata.IsDefined("mods", want.id, "isActive") {
			t.Fatalf("persisted library manifest omits explicit mods.%s.isActive", want.id)
		}
		mod, ok := manifest.Mods[want.id]
		if !ok || mod.ID != want.id || mod.Name != want.name || mod.Type != want.kind || mod.Enabled != want.active {
			t.Fatalf("persisted mod key=%q entry=%+v found=%t; want name=%q type=%q enabled=%t", want.id, mod, ok, want.name, want.kind, want.active)
		}
	}
}

func verifyDesktopPaletteFilterModManifest(t *testing.T, path, id, name string, kind models.ModType, active bool) {
	t.Helper()
	var manifest modmanager.Manifest
	metadata, err := toml.DecodeFile(path, &manifest)
	if err != nil {
		t.Fatalf("decode persisted per-mod manifest %q: %v", path, err)
	}
	if !metadata.IsDefined("isActive") {
		t.Fatalf("persisted per-mod manifest %q omits explicit isActive", path)
	}
	if manifest.ID != id || manifest.Name != name || manifest.Type != string(kind) || manifest.IsActive != active {
		t.Fatalf("persisted per-mod manifest=%+v; want ID/name/type/active=%q/%q/%q/%t", manifest, id, name, kind, active)
	}
}

func verifyDesktopPaletteFilterPayload(t *testing.T, path string) {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != "test archive" {
		t.Fatalf("persisted palette payload %q=%q err=%v; want original fixture bytes", path, contents, err)
	}
}

func verifyDesktopPaletteFilterArchive(t *testing.T, path, wantEntry string) {
	t.Helper()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("open persisted real archive %q: %v", path, err)
	}
	defer archive.Close()
	if len(archive.File) != 1 || archive.File[0].Name != wantEntry {
		t.Fatalf("persisted archive entries=%+v; want one exact entry %q", archive.File, wantEntry)
	}
	file, err := archive.File[0].Open()
	if err != nil {
		t.Fatalf("open persisted archive entry %q: %v", wantEntry, err)
	}
	contents, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if readErr != nil || closeErr != nil || string(contents) != "test archive" {
		t.Fatalf("persisted archive entry %q bytes=%q read=%v close=%v", wantEntry, contents, readErr, closeErr)
	}
}

func assertDesktopPaletteWorkspaceSnapshotsEqual(t *testing.T, label string, left, right *models.LibraryWorkspace) {
	t.Helper()
	if !reflect.DeepEqual(left, right) {
		t.Fatalf("%s workspace content differs: left=%+v right=%+v", label, left, right)
	}
}
