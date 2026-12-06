//go:build e2e && !server

package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/modmanager"
)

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
		filepath.Join(root, "cache"),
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
