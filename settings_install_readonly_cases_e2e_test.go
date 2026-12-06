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

type settingsInstallSafetyFixture struct {
	root, nonce, configPath      string
	libraryRoot                  string
	modID, modName, resultPath   string
	modManifestPath, payloadPath string
	externalSentinel             string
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
		{name: "missing result ID", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			if err := os.Remove(f.resultPath); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "unsafe result ID", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			if err := os.WriteFile(f.resultPath, []byte("../outside"), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "library mod record ID mismatch", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			path := filepath.Join(f.libraryRoot, "manifest.toml")
			var manifest settingsInstallLibraryManifest
			if _, err := toml.DecodeFile(path, &manifest); err != nil {
				t.Fatal(err)
			}
			mod := manifest.Mods[f.modID]
			mod.ID = "different-safe-id"
			manifest.Mods[f.modID] = mod
			writeSettingsInstallTOML(t, path, manifest)
		}},
		{name: "library mod map key mismatch", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			path := filepath.Join(f.libraryRoot, "manifest.toml")
			var manifest settingsInstallLibraryManifest
			if _, err := toml.DecodeFile(path, &manifest); err != nil {
				t.Fatal(err)
			}
			mod := manifest.Mods[f.modID]
			delete(manifest.Mods, f.modID)
			manifest.Mods["different-safe-id"] = mod
			writeSettingsInstallTOML(t, path, manifest)
		}},
		{name: "library mod record name mismatch", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			path := filepath.Join(f.libraryRoot, "manifest.toml")
			var manifest settingsInstallLibraryManifest
			if _, err := toml.DecodeFile(path, &manifest); err != nil {
				t.Fatal(err)
			}
			mod := manifest.Mods[f.modID]
			mod.Name = "different mod name"
			manifest.Mods[f.modID] = mod
			writeSettingsInstallTOML(t, path, manifest)
		}},
		{name: "installed manifest ID mismatch", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			var manifest modmanager.Manifest
			if _, err := toml.DecodeFile(f.modManifestPath, &manifest); err != nil {
				t.Fatal(err)
			}
			manifest.ID = "different-safe-id"
			writeSettingsInstallTOML(t, f.modManifestPath, manifest)
		}},
		{name: "installed manifest name mismatch", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			var manifest modmanager.Manifest
			if _, err := toml.DecodeFile(f.modManifestPath, &manifest); err != nil {
				t.Fatal(err)
			}
			manifest.Name = "different mod name"
			writeSettingsInstallTOML(t, f.modManifestPath, manifest)
		}},
		{name: "extra library mods", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			path := filepath.Join(f.libraryRoot, "manifest.toml")
			var manifest settingsInstallLibraryManifest
			if _, err := toml.DecodeFile(path, &manifest); err != nil {
				t.Fatal(err)
			}
			manifest.Mods["extra-safe-id"] = models.Mod{ID: "extra-safe-id", Name: "Extra mod"}
			writeSettingsInstallTOML(t, path, manifest)
		}},
		{name: "extra installed mod directory", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			if err := os.Mkdir(filepath.Join(f.libraryRoot, "mods", "extra-safe-id"), 0700); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "symlinked result file", mutate: func(t *testing.T, f settingsInstallSafetyFixture) {
			if err := os.Remove(f.resultPath); err != nil {
				t.Fatal(err)
			}
			createSettingsInstallSymlinkOrSkip(t, f.externalSentinel, f.resultPath)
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
	runSettingsInstallInstalledPathSymlinkCase(t)
	runSettingsInstallCopiedSymlinkCases(t)
}

func runSettingsInstallInstalledPathSymlinkCase(t *testing.T) {
	t.Helper()
	t.Run("symlinked installed mod path", func(t *testing.T) {
		fixture := newSettingsInstallSafetyFixture(t)
		if _, err := inspectSettingsInstallParentState(fixture.root, fixture.nonce); err != nil {
			t.Fatalf("fresh private fixture must pass validation before symlink mutation: %v", err)
		}
		installedPath := filepath.Join(fixture.libraryRoot, "mods", fixture.modID)
		outsideCopy := filepath.Join(fixture.root, "outside-installed-mod-copy")
		copied := copySettingsInstallTree(t, installedPath, outsideCopy)
		ownedBackup := filepath.Join(fixture.root, "owned-installed-mod")
		if err := os.Rename(installedPath, ownedBackup); err != nil {
			t.Fatalf("move owned installed mod directory aside: %v", err)
		}
		createSettingsInstallSymlinkOrSkip(t, outsideCopy, installedPath)

		_, err := inspectSettingsInstallParentState(fixture.root, fixture.nonce)
		wantErr := fmt.Sprintf("installed mod path is missing, resolves outside its fixture, or names its root: root=%q path=%q", fixture.libraryRoot, installedPath)
		if err == nil || err.Error() != wantErr {
			t.Fatalf("read-only validation error = %v; want exact installed-path containment rejection %q", err, wantErr)
		}
		assertSettingsInstallTreeUnchanged(t, outsideCopy, copied)
		assertSettingsInstallExternalSentinelUnchanged(t, fixture.externalSentinel)
	})
}

func runSettingsInstallCopiedSymlinkCases(t *testing.T) {
	t.Helper()
	for _, tc := range []struct {
		name, source, label, copyName string
	}{
		{
			name:   "config parent resolves outside fixture",
			source: "config", label: "fixture config", copyName: "outside-config-copy",
		},
		{
			name:   "mods parent resolves outside fixture",
			source: "mods", label: "mods directory", copyName: "outside-mods-copy",
		},
		{
			name:   "payload parent resolves outside fixture",
			source: "payload", label: "extracted mod payload directory", copyName: "outside-payload-copy",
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
			requiredFiles := settingsInstallRequiredCopyFiles(fixture, tc.source)
			for rel, want := range requiredFiles {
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

func settingsInstallRequiredCopyFiles(f settingsInstallSafetyFixture, sourceKind string) map[string]string {
	switch sourceKind {
	case "config":
		return map[string]string{"config.toml": ""}
	case "mods":
		return map[string]string{
			filepath.Join(f.modID, "manifest.toml"):                                                   "",
			filepath.Join(f.modID, "SPT", "user", "mods", f.modName, "payload.txt"):                   "test archive",
			filepath.Join(f.modID, "SPT", "user", "mods", f.modName, "settings-install-sentinel.txt"): "installed payload remains intact",
		}
	case "payload":
		return map[string]string{
			"payload.txt":                   "test archive",
			"settings-install-sentinel.txt": "installed payload remains intact",
		}
	default:
		return nil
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
	modID := "fixture-mod-id"
	modName := settingsInstallModName
	installedPath := filepath.Join(libraryRoot, "mods", modID)
	modManifestPath := filepath.Join(installedPath, "manifest.toml")
	payloadPath := filepath.Join(installedPath, "SPT", "user", "mods", modName, "payload.txt")
	configPath := filepath.Join(fixtureRoot, "config", "config.toml")
	resultPath := filepath.Join(root, settingsInstallResultFile)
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
		Mods: map[string]models.Mod{modID: {ID: modID, Name: modName, Enabled: false}},
	}
	writeSettingsInstallTOML(t, filepath.Join(libraryRoot, "manifest.toml"), libraryManifest)
	modManifest := modmanager.Manifest{ID: modID, IsActive: false, Name: modName}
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
	writeSettingsInstallResult(t, root, modID)
	return settingsInstallSafetyFixture{
		root: root, nonce: nonce, configPath: configPath,
		libraryRoot:     libraryRoot,
		modID:           modID,
		modName:         modName,
		resultPath:      resultPath,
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
