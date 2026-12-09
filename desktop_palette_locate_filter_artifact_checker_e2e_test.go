//go:build e2e && !server

package main

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/modmanager"
)

func TestDesktopPaletteFilterArtifactCheckerAcceptsArchiveInstalledServer(t *testing.T) {
	root, nonce := desktopPaletteFilterArtifactCheckerFixture(t, nil, 0)
	verifyDesktopPaletteFilterArtifacts(t, root, nonce, 0)
}

func TestDesktopPaletteFilterArtifactCheckerAcceptsOffscreenArchiveIdentities(t *testing.T) {
	offscreenMods := desktopPaletteFilterArtifactCheckerOffscreenMods()
	root, nonce := desktopPaletteFilterArtifactCheckerFixture(t, offscreenMods, desktopPaletteOffscreenModCount)
	verifyDesktopPaletteFilterArtifacts(t, root, nonce, desktopPaletteOffscreenModCount)
}

func desktopPaletteFilterArtifactCheckerFixture(t *testing.T, offscreenMods []desktopPaletteOffscreenMod, expectedOffscreenModCount int) (string, string) {
	t.Helper()
	root := t.TempDir()
	nonce := "artifact-checker-test-nonce"
	result := desktopPaletteFilterChildResult{
		Version:       desktopPaletteFilterResultVersion,
		Nonce:         nonce,
		LibraryID:     "artifact-checker-library",
		ServerModID:   "archive-installed-server-id",
		ClientModID:   "toggled-client-id",
		ServerActive:  true,
		ClientActive:  false,
		OffscreenMods: append([]desktopPaletteOffscreenMod(nil), offscreenMods...),
	}
	if err := writeDesktopPaletteFilterChildResult(root, result, expectedOffscreenModCount); err != nil {
		t.Fatalf("write bounded fixture child result: %v", err)
	}

	fixtureRoot := filepath.Join(root, "fixture")
	gameRoot := filepath.Join(fixtureRoot, "game")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	serverModRoot := filepath.Join(libraryRoot, "mods", result.ServerModID)
	clientModRoot := filepath.Join(libraryRoot, "mods", result.ClientModID)
	directories := []string{
		fixtureRoot,
		filepath.Join(root, "cache"),
		filepath.Join(gameRoot, ".mod_keeper", "mods"),
		filepath.Join(gameRoot, ".mod_keeper", "staging"),
		filepath.Join(gameRoot, ".mod_keeper", "backups"),
		filepath.Join(libraryRoot, "staging"),
		filepath.Join(libraryRoot, "backups"),
		filepath.Join(serverModRoot, "SPT", "user", "mods", desktopPaletteServerMod),
		filepath.Join(clientModRoot, "BepInEx", "plugins", desktopPaletteClientMod),
	}
	manifestMods := map[string]models.Mod{
		result.ServerModID: {ID: result.ServerModID, Name: desktopPaletteServerMod, Type: models.ModTypeServer, Enabled: true},
		result.ClientModID: {ID: result.ClientModID, Name: desktopPaletteClientMod, Type: models.ModTypeClient, Enabled: false},
	}
	payloads := []string{
		filepath.Join(serverModRoot, "SPT", "user", "mods", desktopPaletteServerMod, "payload.txt"),
		filepath.Join(clientModRoot, "BepInEx", "plugins", desktopPaletteClientMod, "entry.dll"),
	}
	archives := map[string]string{
		filepath.Join(fixtureRoot, desktopPaletteServerMod+".zip"): "SPT/user/mods/" + desktopPaletteServerMod + "/payload.txt",
		filepath.Join(fixtureRoot, desktopPaletteClientMod+".zip"): "BepInEx/plugins/" + desktopPaletteClientMod + "/entry.dll",
	}
	for _, mod := range offscreenMods {
		modRoot := filepath.Join(libraryRoot, "mods", mod.ID)
		directories = append(directories, filepath.Join(modRoot, "SPT", "user", "mods", mod.Name))
		manifestMods[mod.ID] = models.Mod{ID: mod.ID, Name: mod.Name, Type: models.ModTypeServer, Enabled: mod.Enabled}
		payloads = append(payloads, filepath.Join(modRoot, "SPT", "user", "mods", mod.Name, "payload.txt"))
		archives[filepath.Join(fixtureRoot, mod.Name+".zip")] = "SPT/user/mods/" + mod.Name + "/payload.txt"
	}
	for _, directory := range directories {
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
		ID:   result.LibraryID,
		Mods: manifestMods,
	})
	writeDesktopPaletteFilterTestTOML(t, filepath.Join(clientModRoot, "manifest.toml"), modmanager.Manifest{
		ID: result.ClientModID, Name: desktopPaletteClientMod, Type: string(models.ModTypeClient), IsActive: false,
	})
	for _, mod := range offscreenMods {
		modRoot := filepath.Join(libraryRoot, "mods", mod.ID)
		writeDesktopPaletteFilterTestTOML(t, filepath.Join(modRoot, "manifest.toml"), modmanager.Manifest{
			ID: mod.ID, Name: mod.Name, Type: string(models.ModTypeServer), IsActive: mod.Enabled,
		})
	}
	for _, payload := range payloads {
		if err := os.WriteFile(payload, []byte("test archive"), 0600); err != nil {
			t.Fatalf("write installed archive payload %q: %v", payload, err)
		}
	}
	for path, entry := range archives {
		if err := writeDesktopPaletteFilterTestArchive(path, entry); err != nil {
			t.Fatalf("write persisted archive %q: %v", path, err)
		}
	}
	if err := requireFreshHiddenSelectionRoot(filepath.Join(serverModRoot, "manifest.toml")); err != nil {
		t.Fatalf("archive replacement should leave no per-mod server manifest: %v", err)
	}
	return root, nonce
}

func desktopPaletteFilterArtifactCheckerOffscreenMods() []desktopPaletteOffscreenMod {
	names := desktopPaletteOffscreenModNames()
	mods := make([]desktopPaletteOffscreenMod, len(names))
	for i, name := range names {
		mods[i] = desktopPaletteOffscreenMod{ID: fmt.Sprintf("artifact-checker-offscreen-%02d-id", i+1), Name: name}
	}
	return mods
}

func TestDesktopPaletteFilterChildResultRequiresParentExpectedOffscreenIdentities(t *testing.T) {
	const nonce = "expected-offscreen-result-nonce"
	base := desktopPaletteFilterChildResult{
		Version: desktopPaletteFilterResultVersion, Nonce: nonce,
		LibraryID: "expected-library", ServerModID: "expected-server-id", ClientModID: "expected-client-id",
		ServerActive: true, ClientActive: false,
	}
	validOffscreenMods := desktopPaletteFilterArtifactCheckerOffscreenMods()
	extraOffscreenMods := append([]desktopPaletteOffscreenMod(nil), validOffscreenMods...)
	extraOffscreenMods = append(extraOffscreenMods, desktopPaletteOffscreenMod{ID: "artifact-checker-extra-id", Name: "unexpected-offscreen-name"})
	duplicateIDMods := append([]desktopPaletteOffscreenMod(nil), validOffscreenMods...)
	duplicateIDMods[1].ID = duplicateIDMods[0].ID
	serverCollisionMods := append([]desktopPaletteOffscreenMod(nil), validOffscreenMods...)
	serverCollisionMods[0].ID = base.ServerModID
	wrongNameMods := append([]desktopPaletteOffscreenMod(nil), validOffscreenMods...)
	wrongNameMods[0].Name = "unexpected-offscreen-name"
	for _, tc := range []struct {
		name                      string
		expectedOffscreenModCount int
		offscreenMods             []desktopPaletteOffscreenMod
		wantError                 string
	}{
		{name: "selective journey expects zero", expectedOffscreenModCount: 0},
		{name: "offscreen journey rejects zero", expectedOffscreenModCount: desktopPaletteOffscreenModCount, wantError: "result count=0; want exactly 16"},
		{name: "offscreen journey rejects too few records", expectedOffscreenModCount: desktopPaletteOffscreenModCount, offscreenMods: validOffscreenMods[:desktopPaletteOffscreenModCount-1], wantError: "result count=15; want exactly 16"},
		{name: "offscreen journey rejects too many records", expectedOffscreenModCount: desktopPaletteOffscreenModCount, offscreenMods: extraOffscreenMods, wantError: "result count=17; want exactly 16"},
		{name: "offscreen journey accepts exact identities", expectedOffscreenModCount: desktopPaletteOffscreenModCount, offscreenMods: validOffscreenMods},
		{name: "offscreen journey rejects duplicate IDs", expectedOffscreenModCount: desktopPaletteOffscreenModCount, offscreenMods: duplicateIDMods, wantError: "unsafe or duplicate ID"},
		{name: "offscreen journey rejects IDs used by base mods", expectedOffscreenModCount: desktopPaletteOffscreenModCount, offscreenMods: serverCollisionMods, wantError: "unsafe or duplicate ID"},
		{name: "offscreen journey rejects wrong names", expectedOffscreenModCount: desktopPaletteOffscreenModCount, offscreenMods: wrongNameMods, wantError: "want exact fixture name"},
		{name: "selective journey rejects unexpected records", expectedOffscreenModCount: 0, offscreenMods: validOffscreenMods, wantError: "result count=16; want exactly 0"},
		{name: "rejects unsupported parent count", expectedOffscreenModCount: desktopPaletteOffscreenModCount - 1, wantError: "unsupported expected offscreen mod count=15"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := base
			result.OffscreenMods = append([]desktopPaletteOffscreenMod(nil), tc.offscreenMods...)
			err := validateDesktopPaletteFilterChildResult(result, nonce, tc.expectedOffscreenModCount)
			if tc.wantError == "" && err != nil {
				t.Fatalf("validation error = %v; want success", err)
			}
			if tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("validation error = %v; want it to contain %q", err, tc.wantError)
			}
		})
	}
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
