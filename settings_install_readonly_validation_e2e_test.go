//go:build e2e && !server

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/modmanager"
	"github.com/martes/modkeeper/backend/security"
)

const settingsInstallResultFile = ".settings-install-result"

type settingsInstallDiskState struct {
	Config          config.AppConfig
	LibraryManifest settingsInstallLibraryManifest
	ModManifest     modmanager.Manifest
	ModID           string
	ModName         string
	Payload         string
	Sentinel        string
}

// inspectSettingsInstallParentState reads only fixed paths inside the private
// parent-owned fixture. The bounded child has exited; no untrusted writer can
// mutate this private temporary tree while the parent checks it.
func inspectSettingsInstallParentState(root, nonce string) (settingsInstallDiskState, error) {
	var state settingsInstallDiskState
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return state, fmt.Errorf("parent root is not an absolute clean path: %q", root)
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return state, fmt.Errorf("parent root is not a real directory: %q: %v", root, err)
	}
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil || rootReal != root {
		return state, fmt.Errorf("parent root does not resolve to its owned path: root=%q real=%q err=%v", root, rootReal, err)
	}
	markerPath := filepath.Join(root, ".settings-install-sandbox")
	if _, err := resolveSettingsInstallRegularFile(root, markerPath, "sandbox marker"); err != nil {
		return state, err
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || nonce == "" || string(marker) != nonce {
		return state, fmt.Errorf("parent-owned sandbox marker mismatch at %q: %v", markerPath, err)
	}
	modID, err := readSettingsInstallResult(root)
	if err != nil {
		return state, err
	}
	state.ModID = modID
	state.ModName = settingsInstallModName

	fixturePath := filepath.Join(root, "fixture")
	fixtureRoot, err := resolveSettingsInstallPathWithin(root, fixturePath, "fixture root")
	if err != nil || fixtureRoot != fixturePath {
		return state, fmt.Errorf("fixture root is not the expected owned directory: got=%q want=%q err=%v", fixtureRoot, fixturePath, err)
	}
	expectedLibraryRoot := filepath.Join(fixtureRoot, "library")
	expectedGameRoot := filepath.Join(fixtureRoot, "game")
	if _, err := resolveSettingsInstallDirectory(fixtureRoot, expectedLibraryRoot, "fixture library root"); err != nil {
		return state, err
	}
	if _, err := resolveSettingsInstallDirectory(fixtureRoot, expectedGameRoot, "fixture game root"); err != nil {
		return state, err
	}

	configPath := filepath.Join(fixtureRoot, "config", "config.toml")
	configFile, err := resolveSettingsInstallRegularFile(fixtureRoot, configPath, "fixture config")
	if err != nil {
		return state, err
	}
	configMetadata, err := toml.DecodeFile(configFile, &state.Config)
	if err != nil {
		return state, fmt.Errorf("decode fixture config: %w", err)
	}
	if !configMetadata.IsDefined("settings", "enableModsOnInstall") {
		return state, fmt.Errorf("fixture config omits settings.enableModsOnInstall")
	}
	if state.Config.Settings.EnableModsOnInstall {
		return state, fmt.Errorf("persisted settings.enableModsOnInstall is true")
	}
	if len(state.Config.KnownLibraries) != 1 || state.Config.AppState.ActiveLibraryID == nil {
		return state, fmt.Errorf("fixture config must contain exactly one active library")
	}
	known := state.Config.KnownLibraries[0]
	if known.ID == "" || *state.Config.AppState.ActiveLibraryID != known.ID {
		return state, fmt.Errorf("fixture active library ID does not match its sole registered library")
	}
	if !filepath.IsAbs(known.LibraryRoot) || filepath.Clean(known.LibraryRoot) != expectedLibraryRoot {
		return state, fmt.Errorf("fixture config contains unexpected library root %q; want %q", known.LibraryRoot, expectedLibraryRoot)
	}
	if _, err := resolveSettingsInstallDirectory(fixtureRoot, expectedLibraryRoot, "configured library root"); err != nil {
		return state, err
	}

	libraryManifestPath := filepath.Join(expectedLibraryRoot, "manifest.toml")
	libraryManifestFile, err := resolveSettingsInstallRegularFile(expectedLibraryRoot, libraryManifestPath, "library manifest")
	if err != nil {
		return state, err
	}
	libraryMetadata, err := toml.DecodeFile(libraryManifestFile, &state.LibraryManifest)
	if err != nil {
		return state, fmt.Errorf("decode fixture library manifest: %w", err)
	}
	if state.LibraryManifest.ID != known.ID {
		return state, fmt.Errorf("library manifest ID %q does not match configured ID %q", state.LibraryManifest.ID, known.ID)
	}
	if !filepath.IsAbs(state.LibraryManifest.RepoRoot) || filepath.Clean(state.LibraryManifest.RepoRoot) != expectedLibraryRoot {
		return state, fmt.Errorf("library manifest contains unexpected library root %q; want %q", state.LibraryManifest.RepoRoot, expectedLibraryRoot)
	}
	recordedGameRoot := state.LibraryManifest.GameRoot
	if !filepath.IsAbs(recordedGameRoot) {
		recordedGameRoot = filepath.Join(expectedLibraryRoot, recordedGameRoot)
	}
	if filepath.Clean(recordedGameRoot) != expectedGameRoot {
		return state, fmt.Errorf("library manifest contains unexpected game root %q; want %q", state.LibraryManifest.GameRoot, expectedGameRoot)
	}
	if _, err := resolveSettingsInstallDirectory(fixtureRoot, expectedGameRoot, "recorded game root"); err != nil {
		return state, err
	}
	if len(state.LibraryManifest.Mods) != 1 {
		return state, fmt.Errorf("library manifest contains unexpected mods: %d entries", len(state.LibraryManifest.Mods))
	}
	mod, ok := state.LibraryManifest.Mods[modID]
	if !ok || mod.ID != modID || mod.Name != state.ModName || !libraryMetadata.IsDefined("mods", modID, "isActive") || mod.Enabled {
		return state, fmt.Errorf("library manifest does not contain expected disabled mod ID %q and name %q", modID, state.ModName)
	}

	modsRoot := filepath.Join(expectedLibraryRoot, "mods")
	modsRoot, err = resolveSettingsInstallDirectory(expectedLibraryRoot, modsRoot, "mods directory")
	if err != nil {
		return state, err
	}
	entries, err := os.ReadDir(modsRoot)
	if err != nil {
		return state, fmt.Errorf("read fixture mods directory: %w", err)
	}
	if len(entries) != 1 || entries[0].Name() != modID {
		return state, fmt.Errorf("fixture mods directory contains unexpected entries")
	}

	statePath := filepath.Join(expectedLibraryRoot, "mods", modID)
	statePath, err = resolveSettingsInstallDirectory(expectedLibraryRoot, statePath, "installed mod path")
	if err != nil {
		return state, err
	}
	state.ModManifest, err = readSettingsInstallModManifest(statePath, modID, state.ModName)
	if err != nil {
		return state, err
	}
	payloadRoot := filepath.Join(statePath, "SPT", "user", "mods", state.ModName)
	payloadRoot, err = resolveSettingsInstallDirectory(statePath, payloadRoot, "extracted mod payload directory")
	if err != nil {
		return state, err
	}
	payloadPath := filepath.Join(payloadRoot, "payload.txt")
	payloadFile, err := resolveSettingsInstallRegularFile(statePath, payloadPath, "archive payload")
	if err != nil {
		return state, err
	}
	payload, err := os.ReadFile(payloadFile)
	if err != nil {
		return state, fmt.Errorf("read archive payload: %w", err)
	}
	state.Payload = string(payload)
	sentinelPath := filepath.Join(payloadRoot, "settings-install-sentinel.txt")
	sentinelFile, err := resolveSettingsInstallRegularFile(statePath, sentinelPath, "mod sentinel")
	if err != nil {
		return state, err
	}
	sentinel, err := os.ReadFile(sentinelFile)
	if err != nil {
		return state, fmt.Errorf("read mod sentinel: %w", err)
	}
	state.Sentinel = string(sentinel)
	return state, nil
}

func resolveSettingsInstallPathWithin(root, candidate, label string) (string, error) {
	if !filepath.IsAbs(root) || !filepath.IsAbs(candidate) || filepath.Clean(candidate) != candidate {
		return "", fmt.Errorf("%s path is not absolute and clean: root=%q path=%q", label, root, candidate)
	}
	if !productionRootSyncPathWithin(root, candidate) {
		return "", fmt.Errorf("%s is missing, resolves outside its fixture, or names its root: root=%q path=%q", label, root, candidate)
	}
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", label, err)
	}
	if resolved != candidate {
		return "", fmt.Errorf("%s contains a symlink: path=%q resolved=%q", label, candidate, resolved)
	}
	return resolved, nil
}

func resolveSettingsInstallDirectory(root, candidate, label string) (string, error) {
	resolved, err := resolveSettingsInstallPathWithin(root, candidate, label)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory: path=%q err=%v", label, resolved, err)
	}
	return resolved, nil
}

func resolveSettingsInstallRegularFile(root, candidate, label string) (string, error) {
	resolved, err := resolveSettingsInstallPathWithin(root, candidate, label)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file: path=%q err=%v", label, resolved, err)
	}
	return resolved, nil
}

func readSettingsInstallModManifest(installedPath, modID, modName string) (modmanager.Manifest, error) {
	path := filepath.Join(installedPath, "manifest.toml")
	file, err := resolveSettingsInstallRegularFile(installedPath, path, "installed mod manifest")
	if err != nil {
		return modmanager.Manifest{}, err
	}
	var manifest modmanager.Manifest
	metadata, err := toml.DecodeFile(file, &manifest)
	if err != nil {
		return manifest, fmt.Errorf("decode installed mod manifest: %w", err)
	}
	if manifest.ID != modID || manifest.Name != modName || !metadata.IsDefined("isActive") || manifest.IsActive {
		return manifest, fmt.Errorf("installed mod manifest does not identify disabled mod ID %q and name %q", modID, modName)
	}
	return manifest, nil
}

func validateSettingsInstallModID(id string) error {
	if err := security.ValidateModID(id); err != nil {
		return fmt.Errorf("invalid mod ID: %w", err)
	}
	if filepath.Clean(id) != id || filepath.Base(id) != id || strings.ContainsAny(id, "\r\n") {
		return fmt.Errorf("mod ID is not one clean path component")
	}
	return nil
}

func readSettingsInstallResult(root string) (string, error) {
	path := filepath.Join(root, settingsInstallResultFile)
	file, err := resolveSettingsInstallRegularFile(root, path, "parent-owned install result")
	if err != nil {
		return "", err
	}
	info, err := os.Stat(file)
	if err != nil {
		return "", fmt.Errorf("stat parent-owned install result %q: %w", file, err)
	}
	if info.Size() <= 0 || info.Size() > 255 {
		return "", fmt.Errorf("parent-owned install result has invalid size: path=%q size=%d", file, info.Size())
	}
	idBytes, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("read parent-owned install result: %w", err)
	}
	id := string(idBytes)
	if err := validateSettingsInstallModID(id); err != nil {
		return "", fmt.Errorf("parent-owned install result contains unsafe mod ID %q: %w", id, err)
	}
	return id, nil
}

func writeSettingsInstallResult(t *testing.T, root, modID string) {
	t.Helper()
	if err := validateSettingsInstallModID(modID); err != nil {
		t.Fatalf("refuse unsafe installed mod ID %q in parent result: %v", modID, err)
	}
	path := filepath.Join(root, settingsInstallResultFile)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatalf("create parent-owned install result: %v", err)
	}
	if _, err := file.WriteString(modID); err != nil {
		_ = file.Close()
		t.Fatalf("write parent-owned install result: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close parent-owned install result: %v", err)
	}
}
