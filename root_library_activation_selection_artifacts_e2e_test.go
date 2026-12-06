//go:build e2e && !server

package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/models"
)

func verifyActivationSelectionArtifacts(t *testing.T, root string) {
	t.Helper()
	fixtureRoot := filepath.Join(root, "fixture")
	paths := activationSelectionFixturePaths(fixtureRoot)
	if err := validateHiddenSelectionPaths(fixtureRoot, paths); err != nil {
		t.Fatalf("parent read-only artifact path safety: %v", err)
	}
	alphaRoot := filepath.Join(fixtureRoot, "libraries", "alpha")
	betaRoot := filepath.Join(fixtureRoot, "libraries", "beta")
	for label, recoveryRoot := range map[string]string{
		"Alpha game install": filepath.Join(fixtureRoot, "game", ".mod_keeper"),
		"Beta game install":  filepath.Join(fixtureRoot, "game-beta", ".mod_keeper"),
		"Alpha":              alphaRoot,
		"Beta":               betaRoot,
	} {
		if err := activationSelectionRecoveryClean(recoveryRoot); err != nil {
			t.Fatalf("parent read-only %s recovery roots: %v", label, err)
		}
	}
	alpha := readActivationSelectionManifest(t, fixtureRoot, alphaRoot, "Alpha", activationSelectionAlphaName)
	beta := readActivationSelectionManifest(t, fixtureRoot, betaRoot, "Beta", activationSelectionBetaName)
	if alpha.ID == beta.ID || alpha.ModID == beta.ModID {
		t.Fatalf("persisted libraries/mods are not disjoint: Alpha=%+v Beta=%+v", alpha, beta)
	}
	verifyActivationSelectionArchive(t, filepath.Join(fixtureRoot, activationSelectionAlphaName+".zip"), activationSelectionAlphaName)
	verifyActivationSelectionArchive(t, filepath.Join(fixtureRoot, activationSelectionBetaName+".zip"), activationSelectionBetaName)
	assertActivationSelectionSentinel(t, root)
}

type activationSelectionManifest struct {
	ID    string                `toml:"id"`
	Name  string                `toml:"name"`
	Mods  map[string]models.Mod `toml:"mods"`
	ModID string                `toml:"-"`
}

func readActivationSelectionManifest(t *testing.T, fixtureRoot, root, wantName, wantModName string) activationSelectionManifest {
	t.Helper()
	path := filepath.Join(root, "manifest.toml")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("persisted %s manifest is not a regular file: %v", wantName, err)
	}
	var manifest activationSelectionManifest
	if _, err := toml.DecodeFile(path, &manifest); err != nil {
		t.Fatalf("decode persisted %s manifest: %v", wantName, err)
	}
	if manifest.ID == "" || manifest.Name != wantName || len(manifest.Mods) != 1 {
		t.Fatalf("persisted %s manifest identity/name/mod count=%q/%q/%d; want exact library and one mod", wantName, manifest.ID, manifest.Name, len(manifest.Mods))
	}
	for id, mod := range manifest.Mods {
		if id == "" || mod.ID != id || mod.Name != wantModName || !mod.Enabled {
			t.Fatalf("persisted %s mod key/entry=%q/%+v; want exact enabled %s", wantName, id, mod, wantModName)
		}
		manifest.ModID = id
		payload := filepath.Join(root, "mods", id, "SPT", "user", "mods", wantModName, "payload.txt")
		if err := requireHiddenSelectionPathWithin(fixtureRoot, payload); err != nil {
			t.Fatalf("persisted %s payload path containment: %v", wantName, err)
		}
		contents, err := os.ReadFile(payload)
		if err != nil || string(contents) != "test archive" {
			t.Fatalf("persisted %s payload=%q err=%v; want unchanged fixture bytes", wantName, contents, err)
		}
	}
	return manifest
}

func verifyActivationSelectionArchive(t *testing.T, path, name string) {
	t.Helper()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("parent read-only archive %s: %v", name, err)
	}
	defer archive.Close()
	wantPath := "SPT/user/mods/" + name + "/payload.txt"
	if len(archive.File) != 1 || archive.File[0].Name != wantPath {
		t.Fatalf("archive %s entries=%+v; want one %s entry", name, archive.File, wantPath)
	}
	file, err := archive.File[0].Open()
	if err != nil {
		t.Fatalf("open read-only archive payload %s: %v", name, err)
	}
	contents, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if readErr != nil || closeErr != nil || string(contents) != "test archive" {
		t.Fatalf("archive payload %s=%q read=%v close=%v; want exact fixture bytes", name, contents, readErr, closeErr)
	}
}
