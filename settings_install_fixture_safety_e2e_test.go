//go:build e2e && !server

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
)

type settingsInstallLibraryManifest struct {
	RepoRoot string `toml:"repoRoot"`
	GameRoot string `toml:"gameRoot"`
}

func validateSettingsInstallSandbox(t *testing.T, root, nonce string) {
	t.Helper()
	validateSettingsInstallOwnedRoot(t, root, nonce)
	fixturePath := filepath.Join(root, "fixture")
	if _, err := os.Lstat(fixturePath); !os.IsNotExist(err) {
		t.Fatalf("child fixture must not exist before parent ownership is validated: path=%q err=%v", fixturePath, err)
	}
}

func validateSettingsInstallOwnedRoot(t *testing.T, root, nonce string) {
	t.Helper()
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		t.Fatalf("Settings/install child root must be an absolute clean path, got %q", root)
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("Settings/install child root is not an owned directory at %q: %v", root, err)
	}
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil || rootReal != root {
		t.Fatalf("Settings/install child root does not resolve to its parent-owned path: root=%q real=%q err=%v", root, rootReal, err)
	}
	markerPath := filepath.Join(root, ".settings-install-sandbox")
	markerInfo, err := os.Lstat(markerPath)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("Settings/install child marker is not a regular parent-owned file at %q: %v", markerPath, err)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("Settings/install child has no parent-owned fixture proof at %q: %v", root, err)
	}
}

// Validate all persisted filesystem roots before App.Start can inspect them.
func validateSettingsInstallParentState(t *testing.T, root, nonce string) string {
	t.Helper()
	validateSettingsInstallOwnedRoot(t, root, nonce)
	fixturePath := filepath.Join(root, "fixture")
	fixtureRoot := settingsInstallContainedPath(t, root, fixturePath, "parent-owned fixture root")
	if fixtureRoot != fixturePath {
		t.Fatalf("fixture root resolves through an unexpected path: got %q want %q", fixtureRoot, fixturePath)
	}
	expectedLibraryRoot := settingsInstallContainedPath(t, fixtureRoot, filepath.Join(fixtureRoot, "library"), "expected fixture library root")
	expectedGameRoot := settingsInstallContainedPath(t, fixtureRoot, filepath.Join(fixtureRoot, "game"), "expected fixture game root")
	if expectedLibraryRoot != filepath.Join(fixtureRoot, "library") || expectedGameRoot != filepath.Join(fixtureRoot, "game") {
		t.Fatalf("fixture roots resolve through unexpected symlinks: library=%q game=%q", expectedLibraryRoot, expectedGameRoot)
	}
	if _, err := os.Stat(expectedLibraryRoot); err != nil {
		t.Fatalf("inspect expected fixture library root before backend reopen: %v", err)
	}
	if _, err := os.Stat(expectedGameRoot); err != nil {
		t.Fatalf("inspect expected fixture game root before backend reopen: %v", err)
	}

	configPath := filepath.Join(fixtureRoot, "config", "config.toml")
	resolvedConfigPath := settingsInstallExistingFile(t, fixtureRoot, configPath, "fixture config")
	if resolvedConfigPath != configPath {
		t.Fatalf("fixture config resolves through an unexpected path: got %q want %q", resolvedConfigPath, configPath)
	}
	var appConfig config.AppConfig
	if _, err := toml.DecodeFile(resolvedConfigPath, &appConfig); err != nil {
		t.Fatalf("decode fixture app config before backend reopen: %v", err)
	}
	if len(appConfig.KnownLibraries) != 1 || appConfig.AppState.ActiveLibraryID == nil {
		t.Fatalf("fixture config must contain exactly one active library before reopen: %+v", appConfig)
	}
	known := appConfig.KnownLibraries[0]
	if known.ID == "" || *appConfig.AppState.ActiveLibraryID != known.ID {
		t.Fatalf("fixture active library ID does not match its sole registered library: %+v", appConfig)
	}
	configuredLibraryRoot := settingsInstallContainedPath(t, fixtureRoot, known.LibraryRoot, "configured library root")
	if configuredLibraryRoot != expectedLibraryRoot {
		t.Fatalf("fixture config contains unexpected library root %q; want %q", configuredLibraryRoot, expectedLibraryRoot)
	}

	manifestPath := filepath.Join(expectedLibraryRoot, "manifest.toml")
	resolvedManifestPath := settingsInstallExistingFile(t, expectedLibraryRoot, manifestPath, "fixture library manifest")
	if resolvedManifestPath != manifestPath {
		t.Fatalf("fixture library manifest resolves through an unexpected path: got %q want %q", resolvedManifestPath, manifestPath)
	}
	var libraryManifest settingsInstallLibraryManifest
	if _, err := toml.DecodeFile(resolvedManifestPath, &libraryManifest); err != nil {
		t.Fatalf("decode fixture library manifest before backend reopen: %v", err)
	}
	recordedLibraryRoot := settingsInstallContainedPath(t, fixtureRoot, libraryManifest.RepoRoot, "recorded library root")
	if recordedLibraryRoot != expectedLibraryRoot {
		t.Fatalf("fixture manifest records unexpected library root %q; want %q", recordedLibraryRoot, expectedLibraryRoot)
	}
	recordedGameRoot := libraryManifest.GameRoot
	if !filepath.IsAbs(recordedGameRoot) {
		recordedGameRoot = filepath.Join(expectedLibraryRoot, recordedGameRoot)
	}
	recordedGameRoot = settingsInstallContainedPath(t, fixtureRoot, recordedGameRoot, "recorded game root")
	if recordedGameRoot != expectedGameRoot {
		t.Fatalf("fixture manifest records unexpected game root %q; want %q", recordedGameRoot, expectedGameRoot)
	}
	return resolvedConfigPath
}

func settingsInstallActiveLibraryRoots(t *testing.T, workspace *models.LibraryWorkspace, fixtureRoot string) (gameRoot, libraryRoot string) {
	t.Helper()
	if workspace == nil || workspace.ActiveLibraryID == nil {
		t.Fatal("workspace has no active library")
	}
	var active *models.LibrarySummary
	for _, entry := range workspace.Libraries {
		if entry.Summary == nil || entry.Stub != nil || entry.Summary.ID != *workspace.ActiveLibraryID {
			continue
		}
		if active != nil {
			t.Fatalf("workspace contains duplicate summaries for active library %q", *workspace.ActiveLibraryID)
		}
		active = entry.Summary
	}
	if active == nil {
		t.Fatalf("workspace has no full summary for active library %q", *workspace.ActiveLibraryID)
	}
	gameRoot = settingsInstallContainedPath(t, fixtureRoot, active.GameRoot, "active game root")
	libraryRoot = settingsInstallContainedPath(t, fixtureRoot, active.LibraryRoot, "active library root")
	expectedGameRoot := settingsInstallContainedPath(t, fixtureRoot, filepath.Join(fixtureRoot, "game"), "expected fixture game root")
	expectedLibraryRoot := settingsInstallContainedPath(t, fixtureRoot, filepath.Join(fixtureRoot, "library"), "expected fixture library root")
	if expectedGameRoot != filepath.Join(fixtureRoot, "game") || expectedLibraryRoot != filepath.Join(fixtureRoot, "library") {
		t.Fatalf("fixture roots resolve through unexpected symlinks: game=%q library=%q", expectedGameRoot, expectedLibraryRoot)
	}
	if gameRoot != expectedGameRoot || libraryRoot != expectedLibraryRoot {
		t.Fatalf("active workspace roots differ from fixture roots: game=%q want=%q library=%q want=%q", gameRoot, expectedGameRoot, libraryRoot, expectedLibraryRoot)
	}
	return gameRoot, libraryRoot
}

func settingsInstallContainedPath(t *testing.T, fixtureRoot, candidate, label string) string {
	t.Helper()
	path, err := resolveSettingsInstallContainedPath(fixtureRoot, candidate, label)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func resolveSettingsInstallContainedPath(fixtureRoot, candidate, label string) (string, error) {
	if !filepath.IsAbs(fixtureRoot) || !filepath.IsAbs(candidate) {
		return "", fmt.Errorf("%s and fixture root must be absolute: fixture=%q candidate=%q", label, fixtureRoot, candidate)
	}
	if !productionRootSyncPathWithin(fixtureRoot, candidate) {
		return "", fmt.Errorf("%s is missing, resolves outside its fixture, or names the fixture root: fixture=%q path=%q", label, fixtureRoot, candidate)
	}
	candidateReal, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve %s %q: %w", label, candidate, err)
	}
	return candidateReal, nil
}

func settingsInstallExistingDirectory(t *testing.T, allowedRoot, candidate, label string) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		t.Fatalf("resolve %s %q: %v", label, candidate, err)
	}
	if !productionRootSyncPathWithin(allowedRoot, path) {
		t.Fatalf("%s resolves outside its allowed fixture root: root=%q path=%q", label, allowedRoot, path)
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		t.Fatalf("%s %q is not a directory: %v", label, path, err)
	}
	return path
}

func settingsInstallExistingFile(t *testing.T, allowedRoot, candidate, label string) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		t.Fatalf("resolve %s %q: %v", label, candidate, err)
	}
	if !productionRootSyncPathWithin(allowedRoot, path) {
		t.Fatalf("%s resolves outside its allowed fixture root: root=%q path=%q", label, allowedRoot, path)
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("%s %q is not a regular file: %v", label, path, err)
	}
	return path
}

func TestSettingsInstallPathSafety(t *testing.T) {
	base := t.TempDir()
	fixtureRoot := filepath.Join(base, "fixture")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	outsideRoot := filepath.Join(base, "outside")
	for _, path := range []string{libraryRoot, outsideRoot} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(fixtureRoot, "outside-library")
	if err := os.Symlink(outsideRoot, link); err != nil {
		t.Skipf("cannot create symlink for containment test: %v", err)
	}
	for _, tc := range []struct {
		name      string
		path      string
		wantValid bool
	}{
		{name: "fixture child", path: libraryRoot, wantValid: true},
		{name: "fixture root itself", path: fixtureRoot},
		{name: "outside sibling", path: outsideRoot},
		{name: "symlink outside fixture", path: link},
		{name: "missing path", path: filepath.Join(fixtureRoot, "missing")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveSettingsInstallContainedPath(fixtureRoot, tc.path, tc.name)
			if tc.wantValid {
				if err != nil || got != libraryRoot {
					t.Fatalf("resolve contained fixture path = %q, %v; want %q", got, err, libraryRoot)
				}
				return
			}
			if err == nil {
				t.Fatalf("unexpectedly accepted unsafe fixture path %q as %q", tc.path, got)
			}
		})
	}
}
