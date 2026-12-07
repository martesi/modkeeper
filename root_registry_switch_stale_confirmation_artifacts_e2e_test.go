//go:build e2e && !server

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
)

const registrySwitchStaleResultVersion = 1

type registrySwitchStaleChildResult struct {
	Version                       int    `json:"version"`
	Nonce                         string `json:"nonce"`
	AlphaLibraryID                string `json:"alphaLibraryId"`
	BetaLibraryID                 string `json:"betaLibraryId"`
	FinalActiveLibraryID          string `json:"finalActiveLibraryId"`
	AddonID                       uint32 `json:"addonId"`
	AddonGUID                     string `json:"addonGuid"`
	VersionID                     uint32 `json:"versionId"`
	VersionName                   string `json:"versionName"`
	WarningVisibleOnAlpha         bool   `json:"warningVisibleOnAlpha"`
	WarningRetainedOnBeta         bool   `json:"warningRetainedOnBeta"`
	ConfirmClickedOnBeta          bool   `json:"confirmClickedOnBeta"`
	WarningDismissed              bool   `json:"warningDismissed"`
	RootSessionBetaAfterReturn    bool   `json:"rootSessionBetaAfterReturn"`
	LocalForgeConfigured          bool   `json:"localForgeConfigured"`
	SPTFilteredVersionObserved    bool   `json:"sptFilteredVersionObserved"`
	ManageActivationCount         int    `json:"manageActivationCount"`
	ManageActivationLibraryID     string `json:"manageActivationLibraryId"`
	ForgeDownloadSubmissions      int    `json:"forgeDownloadSubmissions"`
	InstallModArchivesSubmissions int    `json:"installModArchivesSubmissions"`
	ArchiveRequests               int    `json:"archiveRequests"`
	TaskAttemptsAfterDrain        int    `json:"taskAttemptsAfterDrain"`
}

func writeRegistrySwitchStalePrivateFile(path string, contents []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err := file.Chmod(0600); err != nil {
		closeErr := file.Close()
		if closeErr != nil {
			return fmt.Errorf("set private file permissions: %v; close: %w", err, closeErr)
		}
		return fmt.Errorf("set private file permissions: %w", err)
	}
	_, writeErr := file.Write(contents)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil {
		return fmt.Errorf("write private file: %w", writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close private file: %w", closeErr)
	}
	return nil
}

func writeRegistrySwitchStaleChildResult(root string, result registrySwitchStaleChildResult) error {
	if err := validateRegistrySwitchStaleChildResult(result, result.Nonce); err != nil {
		return fmt.Errorf("validate child result before write: %w", err)
	}
	path := filepath.Join(root, registrySwitchStaleResultFile)
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		return fmt.Errorf("child result containment: %w", err)
	}
	if err := requireFreshHiddenSelectionRoot(path); err != nil {
		return fmt.Errorf("child result must be fresh: %w", err)
	}
	data, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encode child result: %w", err)
	}
	return writeRegistrySwitchStalePrivateFile(path, append(data, '\n'))
}

func validateRegistrySwitchStaleChildResult(result registrySwitchStaleChildResult, expectedNonce string) error {
	if result.Version != registrySwitchStaleResultVersion {
		return fmt.Errorf("result version=%d; want %d", result.Version, registrySwitchStaleResultVersion)
	}
	if expectedNonce == "" || result.Nonce != expectedNonce {
		return fmt.Errorf("result nonce does not match the parent-owned marker")
	}
	if !activationSelectionSafeID(result.AlphaLibraryID) || !activationSelectionSafeID(result.BetaLibraryID) || result.AlphaLibraryID == result.BetaLibraryID {
		return fmt.Errorf("Alpha/Beta library IDs are unsafe or not distinct")
	}
	if result.FinalActiveLibraryID != result.BetaLibraryID || result.ManageActivationLibraryID != result.BetaLibraryID || result.ManageActivationCount != 1 {
		return fmt.Errorf("captured active/Manage library=%q/%q calls=%d; want one Manage activation of Beta %q", result.FinalActiveLibraryID, result.ManageActivationLibraryID, result.ManageActivationCount, result.BetaLibraryID)
	}
	if result.AddonID != registrySwitchStaleAddonID || result.AddonGUID != registrySwitchStaleAddonGUID || result.VersionID != registrySwitchStaleVersionID || result.VersionName != registrySwitchStaleVersion {
		return fmt.Errorf("captured add-on/version identity=%d/%q/%d/%q; want exact injected identity", result.AddonID, result.AddonGUID, result.VersionID, result.VersionName)
	}
	if !result.WarningVisibleOnAlpha || !result.WarningRetainedOnBeta || !result.ConfirmClickedOnBeta || !result.WarningDismissed || !result.RootSessionBetaAfterReturn {
		return fmt.Errorf("child did not prove the complete Alpha-warning/Beta-confirmation route: %+v", result)
	}
	if !result.LocalForgeConfigured || !result.SPTFilteredVersionObserved {
		return fmt.Errorf("child did not prove the local Forge fixture and real SPT-filtered incompatible version: %+v", result)
	}
	if result.ForgeDownloadSubmissions != 0 || result.InstallModArchivesSubmissions != 0 || result.ArchiveRequests != 0 || result.TaskAttemptsAfterDrain != 0 {
		return fmt.Errorf("child observed install side effects after confirmation: ForgeDownloadVersion=%d InstallModArchives=%d archives=%d tasks=%d", result.ForgeDownloadSubmissions, result.InstallModArchivesSubmissions, result.ArchiveRequests, result.TaskAttemptsAfterDrain)
	}
	return nil
}

func readRegistrySwitchStaleChildResult(t *testing.T, root, nonce string) registrySwitchStaleChildResult {
	t.Helper()
	path := filepath.Join(root, registrySwitchStaleResultFile)
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		t.Fatalf("parent result containment: %v", err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		t.Fatalf("child result must be a regular mode-0600 file: mode=%v err=%v", info, err)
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
	var result registrySwitchStaleChildResult
	if err := decoder.Decode(&result); err != nil {
		t.Fatalf("decode child result: %v", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatalf("child result contains trailing JSON or unreadable suffix: %v", err)
	}
	if err := validateRegistrySwitchStaleChildResult(result, nonce); err != nil {
		t.Fatalf("child result integrity: %v", err)
	}
	return result
}

func assertRegistrySwitchStaleNonceMarker(t *testing.T, root, nonce string) {
	t.Helper()
	path := filepath.Join(root, registrySwitchStaleMarker)
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		t.Fatalf("parent nonce-marker containment: %v", err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		t.Fatalf("parent nonce marker must remain a regular mode-0600 file: mode=%v err=%v", info, err)
	}
	contents, err := os.ReadFile(path)
	if err != nil || nonce == "" || string(contents) != nonce {
		t.Fatalf("parent nonce marker changed after child exit: bytes=%q err=%v", contents, err)
	}
}

func verifyRegistrySwitchStaleArtifacts(t *testing.T, root, nonce string) {
	t.Helper()
	if err := validateRegistryMissingParentRoot(root); err != nil {
		t.Fatalf("parent private root after bounded child exit: %v", err)
	}
	assertRegistrySwitchStaleNonceMarker(t, root, nonce)
	result := readRegistrySwitchStaleChildResult(t, root, nonce)
	fixtureRoot := filepath.Join(root, "fixture")
	alphaGameRoot, betaGameRoot := filepath.Join(fixtureRoot, "game"), filepath.Join(fixtureRoot, "game-beta")
	alphaLibraryRoot, betaLibraryRoot := filepath.Join(fixtureRoot, "libraries", "alpha"), filepath.Join(fixtureRoot, "libraries", "beta")
	configPath := filepath.Join(fixtureRoot, "config", "config.toml")
	paths := registrySwitchStaleFixturePaths(fixtureRoot, alphaGameRoot, betaGameRoot, configPath, alphaLibraryRoot, betaLibraryRoot)
	if err := validateHiddenSelectionPaths(root, paths); err != nil {
		t.Fatalf("parent read-only fixture path containment/symlink validation: %v", err)
	}
	for label, path := range map[string]string{
		"isolated home": filepath.Join(root, "home"), "config home": filepath.Join(root, "config-home"),
		"data home": filepath.Join(root, "data"), "cache home": filepath.Join(root, "cache"),
		"state home": filepath.Join(root, "state"), "runtime directory": filepath.Join(root, "runtime"),
		"temporary directory": filepath.Join(root, "tmp"), "task state": filepath.Join(root, "task-state"),
	} {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			t.Fatalf("parent %s containment: %v", label, err)
		}
	}
	for label, path := range registrySwitchStaleEnvironmentPaths(root) {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
			t.Fatalf("parent %s must remain an isolated real mode-0700 directory at %q: %v", label, path, err)
		}
	}
	assertRegistrySwitchStaleConfig(t, configPath, result, alphaLibraryRoot, betaLibraryRoot)
	assertRegistrySwitchStaleManifest(t, fixtureRoot, alphaLibraryRoot, registrySwitchStaleAlphaName, alphaGameRoot, result.AlphaLibraryID)
	assertRegistrySwitchStaleManifest(t, fixtureRoot, betaLibraryRoot, registrySwitchStaleBetaName, betaGameRoot, result.BetaLibraryID)
	for label, gameRoot := range map[string]string{"Alpha": alphaGameRoot, "Beta": betaGameRoot} {
		for _, directory := range []string{
			filepath.Join(gameRoot, ".mod_keeper", "mods"),
			filepath.Join(gameRoot, "SPT", "user", "mods"),
			filepath.Join(gameRoot, "BepInEx", "plugins"),
		} {
			assertRegistrySwitchStaleEmptyDirectory(t, directory, label+" game destination "+filepath.Base(directory))
		}
	}
	for label, recoveryRoot := range map[string]string{
		"Alpha game":    filepath.Join(alphaGameRoot, ".mod_keeper"),
		"Beta game":     filepath.Join(betaGameRoot, ".mod_keeper"),
		"Alpha library": alphaLibraryRoot, "Beta library": betaLibraryRoot,
	} {
		if err := activationSelectionRecoveryClean(recoveryRoot); err != nil {
			t.Fatalf("parent read-only %s staging/backups/deployment recovery: %v", label, err)
		}
	}
	assertRegistrySwitchStaleNoArchives(t, fixtureRoot)
	assertRegistrySwitchStaleSentinel(t, root)
}

func assertRegistrySwitchStaleConfig(t *testing.T, path string, result registrySwitchStaleChildResult, alphaRoot, betaRoot string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("persisted app config is not a regular file: %v", err)
	}
	var appConfig config.AppConfig
	if _, err := toml.DecodeFile(path, &appConfig); err != nil {
		t.Fatalf("decode persisted app config: %v", err)
	}
	if len(appConfig.KnownLibraries) != 2 || appConfig.AppState.ActiveLibraryID == nil || *appConfig.AppState.ActiveLibraryID != result.BetaLibraryID || !appConfig.Settings.WarnIncompatibleForgeInstall {
		t.Fatalf("persisted active library/count/warning=%v/%d/%t; want Beta %q, two libraries, warning enabled", appConfig.AppState.ActiveLibraryID, len(appConfig.KnownLibraries), appConfig.Settings.WarnIncompatibleForgeInstall, result.BetaLibraryID)
	}
	want := map[string]string{result.AlphaLibraryID: alphaRoot, result.BetaLibraryID: betaRoot}
	seen := map[string]bool{}
	for _, library := range appConfig.KnownLibraries {
		root, ok := want[library.ID]
		if !ok || seen[library.ID] || filepath.Clean(library.LibraryRoot) != filepath.Clean(root) {
			t.Fatalf("persisted known-library identity=%+v; want exactly the two child-owned roots %v", library, want)
		}
		seen[library.ID] = true
	}
	if len(seen) != 2 {
		t.Fatalf("persisted known-library IDs=%v; want Alpha and Beta", seen)
	}
}

type registrySwitchStaleManifest struct {
	ID               string                  `toml:"id"`
	Name             string                  `toml:"name"`
	GameRoot         string                  `toml:"gameRoot"`
	RepoRoot         string                  `toml:"repoRoot"`
	SPTVersion       string                  `toml:"sptVersion"`
	Mods             map[string]models.Mod   `toml:"mods"`
	IsDirty          bool                    `toml:"isDirty"`
	TargetRuntime    models.TargetRuntime    `toml:"targetRuntime"`
	DeploymentMethod models.DeploymentMethod `toml:"deploymentMethod"`
}

type registrySwitchStaleCache struct {
	Mods map[string]any `toml:"mods"`
}

func assertRegistrySwitchStaleManifest(t *testing.T, fixtureRoot, libraryRoot, name, gameRoot, libraryID string) {
	t.Helper()
	if err := requireHiddenSelectionPathWithin(fixtureRoot, libraryRoot); err != nil {
		t.Fatalf("persisted %s library root containment: %v", name, err)
	}
	entries, err := os.ReadDir(libraryRoot)
	wantEntries := []string{"backups", "cache.toml", "manifest.toml", "mods", "staging"}
	gotEntries := make([]string, 0, len(entries))
	for _, entry := range entries {
		gotEntries = append(gotEntries, entry.Name())
	}
	if err != nil || !slices.Equal(gotEntries, wantEntries) {
		t.Fatalf("empty %s library entries=%v err=%v; want exact %v", name, gotEntries, err, wantEntries)
	}
	manifestPath := filepath.Join(libraryRoot, "manifest.toml")
	manifestInfo, err := os.Lstat(manifestPath)
	if err != nil || !manifestInfo.Mode().IsRegular() || manifestInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("persisted %s manifest is not a regular file: %v", name, err)
	}
	var manifest registrySwitchStaleManifest
	if _, err := toml.DecodeFile(manifestPath, &manifest); err != nil {
		t.Fatalf("decode persisted %s manifest: %v", name, err)
	}
	if manifest.ID != libraryID || manifest.Name != name || filepath.Clean(manifest.GameRoot) != filepath.Clean(gameRoot) || filepath.Clean(manifest.RepoRoot) != filepath.Clean(libraryRoot) || manifest.SPTVersion != registrySwitchStaleSPT || len(manifest.Mods) != 0 || manifest.IsDirty || manifest.TargetRuntime != models.TargetWindows || manifest.DeploymentMethod != models.DeploymentMethodCopyFirst {
		t.Fatalf("persisted %s exact manifest identity/content=%+v; want empty library %q at %q for SPT %s", name, manifest, libraryID, gameRoot, registrySwitchStaleSPT)
	}
	cachePath := filepath.Join(libraryRoot, "cache.toml")
	cacheInfo, err := os.Lstat(cachePath)
	if err != nil || !cacheInfo.Mode().IsRegular() || cacheInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("persisted %s cache is not a regular file: %v", name, err)
	}
	var cache registrySwitchStaleCache
	if _, err := toml.DecodeFile(cachePath, &cache); err != nil || len(cache.Mods) != 0 {
		t.Fatalf("persisted %s cache mods=%v decode=%v; want empty cache", name, cache.Mods, err)
	}
	for _, directory := range []string{"mods", "staging", "backups"} {
		assertRegistrySwitchStaleEmptyDirectory(t, filepath.Join(libraryRoot, directory), name+" "+directory)
	}
}

func assertRegistrySwitchStaleEmptyDirectory(t *testing.T, path, label string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("%s must be a real directory at %q: %v", label, path, err)
	}
	entries, err := os.ReadDir(path)
	if err != nil || len(entries) != 0 {
		t.Fatalf("%s entries=%v err=%v; want empty", label, entries, err)
	}
}

func assertRegistrySwitchStaleNoArchives(t *testing.T, fixtureRoot string) {
	t.Helper()
	var archives []string
	err := filepath.WalkDir(fixtureRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := requireHiddenSelectionPathWithin(fixtureRoot, path); err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("fixture entry %q is a symlink", path)
		}
		if !entry.IsDir() && strings.EqualFold(filepath.Ext(path), ".zip") {
			archives = append(archives, path)
		}
		return nil
	})
	if err != nil || len(archives) != 0 {
		t.Fatalf("parent fixture archive scan found %v err=%v; want no archive files", archives, err)
	}
}

func assertRegistrySwitchStaleSentinel(t *testing.T, root string) {
	t.Helper()
	path := filepath.Join(root, "parent-sentinel.txt")
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		t.Errorf("parent sentinel containment after child exit: %v", err)
		return
	}
	info, statErr := os.Lstat(path)
	contents, readErr := os.ReadFile(path)
	if statErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || readErr != nil || string(contents) != registrySwitchStaleSentinel {
		t.Errorf("parent sentinel after bounded Registry journey = mode %v bytes %q stat %v read %v; want unchanged regular mode-0600 file", info, contents, statErr, readErr)
	}
}

func registrySwitchStaleArchiveRequestCount(requests []registrySwitchStaleRequest) int {
	count := 0
	for _, request := range requests {
		if request.Path == "/archive.zip" {
			count++
		}
	}
	return count
}
