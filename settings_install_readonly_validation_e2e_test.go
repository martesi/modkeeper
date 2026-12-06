//go:build e2e && !server

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/modmanager"
)

type settingsInstallDiskState struct {
	Config          config.AppConfig
	LibraryManifest settingsInstallLibraryManifest
	ModManifest     modmanager.Manifest
	Payload         string
	Sentinel        string
}

type settingsInstallSafetyFixture struct {
	root, nonce, configPath      string
	libraryRoot                  string
	modManifestPath, payloadPath string
	externalSentinel             string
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
	mod, ok := state.LibraryManifest.Mods[settingsInstallModID]
	if !ok || mod.ID != settingsInstallModID || !libraryMetadata.IsDefined("mods", settingsInstallModID, "isActive") || mod.Enabled {
		return state, fmt.Errorf("library manifest does not contain the expected disabled mod %q", settingsInstallModID)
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
	if len(entries) != 1 || entries[0].Name() != settingsInstallModID {
		return state, fmt.Errorf("fixture mods directory contains unexpected entries")
	}

	statePath := filepath.Join(expectedLibraryRoot, "mods", settingsInstallModID)
	statePath, err = resolveSettingsInstallDirectory(expectedLibraryRoot, statePath, "installed mod path")
	if err != nil {
		return state, err
	}
	state.ModManifest, err = readSettingsInstallModManifest(statePath)
	if err != nil {
		return state, err
	}
	payloadRoot := filepath.Join(statePath, "SPT", "user", "mods", settingsInstallModID)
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

func readSettingsInstallModManifest(installedPath string) (modmanager.Manifest, error) {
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
	if manifest.ID != settingsInstallModID || !metadata.IsDefined("isActive") || manifest.IsActive {
		return manifest, fmt.Errorf("installed mod manifest does not identify disabled mod %q", settingsInstallModID)
	}
	return manifest, nil
}

func TestSettingsInstallReadOnlyParentValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*testing.T, settingsInstallSafetyFixture)
	}{
		{name: "unexpected configured library root", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			var appConfig config.AppConfig
			if _, err := toml.DecodeFile(f.configPath, &appConfig); err != nil {
				t.Fatal(err)
			}
			appConfig.KnownLibraries[0].LibraryRoot = filepath.Join(f.root, "outside-library")
			writeSettingsInstallTOML(t, f.configPath, appConfig)
		}},
		{name: "unexpected recorded game root", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			path := filepath.Join(f.libraryRoot, "manifest.toml")
			var manifest settingsInstallLibraryManifest
			if _, err := toml.DecodeFile(path, &manifest); err != nil {
				t.Fatal(err)
			}
			manifest.GameRoot = filepath.Join(f.root, "outside-game")
			writeSettingsInstallTOML(t, path, manifest)
		}},
		{name: "missing saved preference key", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			removeSettingsInstallTOMLKey(t, f.configPath, "enableModsOnInstall")
		}},
		{name: "missing library disabled-state key", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			removeSettingsInstallTOMLKey(t, filepath.Join(f.libraryRoot, "manifest.toml"), "isActive")
		}},
		{name: "missing installed manifest disabled-state key", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			removeSettingsInstallTOMLKey(t, f.modManifestPath, "isActive")
		}},
		{name: "symlinked config", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			if err := os.Remove(f.configPath); err != nil {
				t.Fatal(err)
			}
			createSettingsInstallSymlinkOrSkip(t, f.externalSentinel, f.configPath)
		}},
		{name: "symlinked mod manifest", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			if err := os.Remove(f.modManifestPath); err != nil {
				t.Fatal(err)
			}
			createSettingsInstallSymlinkOrSkip(t, f.externalSentinel, f.modManifestPath)
		}},
		{name: "symlinked library manifest", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			path := filepath.Join(f.libraryRoot, "manifest.toml")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			createSettingsInstallSymlinkOrSkip(t, f.externalSentinel, path)
		}},
		{name: "symlinked archive payload", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			if err := os.Remove(f.payloadPath); err != nil {
				t.Fatal(err)
			}
			createSettingsInstallSymlinkOrSkip(t, f.externalSentinel, f.payloadPath)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newSettingsInstallSafetyFixture(t)
			tc.mutate(t, fixture)
			if _, err := inspectSettingsInstallParentState(fixture.root, fixture.nonce); err == nil {
				t.Fatal("read-only validator accepted an unsafe fixture")
			}
			got, err := os.ReadFile(fixture.externalSentinel)
			if err != nil || string(got) != "must remain unchanged" {
				t.Fatalf("external sentinel changed: %q, %v", got, err)
			}
		})
	}
	runSettingsInstallCopiedSymlinkCases(t)
}

func runSettingsInstallCopiedSymlinkCases(t *testing.T) {
	t.Helper()
	for _, tc := range []struct {
		name, source, label, copyName string
		requiredFiles                 map[string]string
	}{
		{
			name:   "config parent resolves outside fixture",
			source: "config", label: "fixture config", copyName: "outside-config-copy",
			requiredFiles: map[string]string{"config.toml": ""},
		},
		{
			name:   "mods parent resolves outside fixture",
			source: "mods", label: "mods directory", copyName: "outside-mods-copy",
			requiredFiles: map[string]string{
				settingsInstallModID + "/manifest.toml":                                                            "",
				settingsInstallModID + "/SPT/user/mods/" + settingsInstallModID + "/payload.txt":                   "test archive",
				settingsInstallModID + "/SPT/user/mods/" + settingsInstallModID + "/settings-install-sentinel.txt": "installed payload remains intact",
			},
		},
		{
			name:   "payload parent resolves outside fixture",
			source: "payload", label: "extracted mod payload directory", copyName: "outside-payload-copy",
			requiredFiles: map[string]string{
				"payload.txt":                   "test archive",
				"settings-install-sentinel.txt": "installed payload remains intact",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newSettingsInstallSafetyFixture(t)
			baseline, err := inspectSettingsInstallParentState(fixture.root, fixture.nonce)
			if err != nil {
				t.Fatalf("fresh private fixture must pass validation before symlink mutation: %v", err)
			}
			if baseline.Payload != "test archive" || baseline.Sentinel != "installed payload remains intact" {
				t.Fatalf("fresh private fixture has unexpected payload state: %+v", baseline)
			}

			fixtureRoot := filepath.Join(fixture.root, "fixture")
			source, root, linkPath, rejectionPath := settingsInstallSymlinkCasePaths(fixture, fixtureRoot, tc.source)
			copyPath := filepath.Join(fixture.root, tc.copyName)
			copied := copySettingsInstallTree(t, source, copyPath)
			for rel, want := range tc.requiredFiles {
				got, ok := copied.files[filepath.FromSlash(rel)]
				if !ok {
					t.Fatalf("outside copy is missing required file %q", rel)
				}
				if want != "" && string(got) != want {
					t.Fatalf("outside copy %q = %q, want %q", rel, got, want)
				}
			}

			ownedBackup := source + ".owned"
			if err := os.Rename(source, ownedBackup); err != nil {
				t.Fatalf("move owned %s directory aside: %v", tc.source, err)
			}
			createSettingsInstallSymlinkOrSkip(t, copyPath, linkPath)

			_, err = inspectSettingsInstallParentState(fixture.root, fixture.nonce)
			wantErr := fmt.Sprintf("%s is missing, resolves outside its fixture, or names its root: root=%q path=%q", tc.label, root, rejectionPath)
			if err == nil || err.Error() != wantErr {
				t.Fatalf("read-only validation error = %v; want exact containment rejection %q", err, wantErr)
			}
			assertSettingsInstallTreeUnchanged(t, copyPath, copied)
			assertSettingsInstallExternalSentinelUnchanged(t, fixture.externalSentinel)
		})
	}
}

func removeSettingsInstallTOMLKey(t *testing.T, path, key string) {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(contents), "\n")
	filtered := lines[:0]
	removed := false
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), key+" =") {
			removed = true
			continue
		}
		filtered = append(filtered, line)
	}
	if !removed {
		t.Fatalf("TOML key %q not found in %q", key, path)
	}
	if err := os.WriteFile(path, []byte(strings.Join(filtered, "\n")), 0600); err != nil {
		t.Fatal(err)
	}
}

func newSettingsInstallSafetyFixture(t *testing.T) settingsInstallSafetyFixture {
	t.Helper()
	root := t.TempDir()
	nonce := "read-only-fixture-proof"
	if err := os.WriteFile(filepath.Join(root, ".settings-install-sandbox"), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	fixtureRoot := filepath.Join(root, "fixture")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	gameRoot := filepath.Join(fixtureRoot, "game")
	installedPath := filepath.Join(libraryRoot, "mods", settingsInstallModID)
	modManifestPath := filepath.Join(installedPath, "manifest.toml")
	payloadPath := filepath.Join(installedPath, "SPT", "user", "mods", settingsInstallModID, "payload.txt")
	configPath := filepath.Join(fixtureRoot, "config", "config.toml")
	for _, dir := range []string{filepath.Dir(configPath), gameRoot, filepath.Join(libraryRoot, "mods"), filepath.Dir(payloadPath)} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	libraryID := "settings-fixture-library"
	appConfig := config.AppConfig{
		KnownLibraries: []config.KnownLibrary{{ID: libraryID, LibraryRoot: libraryRoot}},
		AppState:       config.AppState{ActiveLibraryID: &libraryID},
		Settings:       config.DefaultSettings(),
	}
	appConfig.Settings.EnableModsOnInstall = false
	writeSettingsInstallTOML(t, configPath, appConfig)
	libraryManifest := settingsInstallLibraryManifest{
		ID: libraryID, Name: "Settings fixture", RepoRoot: libraryRoot, GameRoot: gameRoot,
		Mods: map[string]models.Mod{settingsInstallModID: {ID: settingsInstallModID, Name: settingsInstallModID, Enabled: false}},
	}
	writeSettingsInstallTOML(t, filepath.Join(libraryRoot, "manifest.toml"), libraryManifest)
	modManifest := modmanager.Manifest{ID: settingsInstallModID, IsActive: false, Name: settingsInstallModID}
	writeSettingsInstallTOML(t, modManifestPath, modManifest)
	if err := os.WriteFile(payloadPath, []byte("test archive"), 0600); err != nil {
		t.Fatal(err)
	}
	sentinelPath := filepath.Join(filepath.Dir(payloadPath), "settings-install-sentinel.txt")
	if err := os.WriteFile(sentinelPath, []byte("installed payload remains intact"), 0600); err != nil {
		t.Fatal(err)
	}
	externalSentinel := filepath.Join(root, "external-sentinel.txt")
	if err := os.WriteFile(externalSentinel, []byte("must remain unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	return settingsInstallSafetyFixture{
		root: root, nonce: nonce, configPath: configPath,
		libraryRoot:     libraryRoot,
		modManifestPath: modManifestPath, payloadPath: payloadPath, externalSentinel: externalSentinel,
	}
}

func writeSettingsInstallTOML(t *testing.T, path string, value any) {
	t.Helper()
	var encoded bytes.Buffer
	if err := toml.NewEncoder(&encoded).Encode(value); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}
