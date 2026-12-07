//go:build e2e && !server

package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/deployment"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/spt"
)

const activationSelectionResultVersion = 1

type activationSelectionChildResult struct {
	Version         int    `json:"version"`
	Nonce           string `json:"nonce"`
	AlphaLibraryID  string `json:"alphaLibraryId"`
	BetaLibraryID   string `json:"betaLibraryId"`
	AlphaModID      string `json:"alphaModId"`
	BetaModID       string `json:"betaModId"`
	AlphaModEnabled bool   `json:"alphaModEnabled"`
	BetaModEnabled  bool   `json:"betaModEnabled"`
}

func writeActivationSelectionChildResult(root string, result activationSelectionChildResult) error {
	if err := validateActivationSelectionChildResult(result, result.Nonce); err != nil {
		return fmt.Errorf("validate child result before write: %w", err)
	}
	path := filepath.Join(root, activationSelectionResultFile)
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

func validateActivationSelectionChildResult(result activationSelectionChildResult, expectedNonce string) error {
	if result.Version != activationSelectionResultVersion {
		return fmt.Errorf("result version %d; want %d", result.Version, activationSelectionResultVersion)
	}
	if expectedNonce == "" || result.Nonce != expectedNonce {
		return fmt.Errorf("result nonce does not match parent nonce")
	}
	for label, id := range map[string]string{
		"Alpha library": result.AlphaLibraryID, "Beta library": result.BetaLibraryID,
		"Alpha mod": result.AlphaModID, "Beta mod": result.BetaModID,
	} {
		if !activationSelectionSafeID(id) {
			return fmt.Errorf("%s ID %q is not a safe path component", label, id)
		}
	}
	if result.AlphaLibraryID == result.BetaLibraryID || result.AlphaModID == result.BetaModID {
		return fmt.Errorf("Alpha and Beta library or mod IDs are not distinct")
	}
	if !result.AlphaModEnabled || !result.BetaModEnabled {
		return fmt.Errorf("captured archive-installed mod states are not both enabled")
	}
	return nil
}

func activationSelectionSafeID(id string) bool {
	return id != "" && id != "." && id != ".." && filepath.Clean(id) == id && filepath.Base(id) == id && !strings.ContainsAny(id, `/\\:`)
}

func readActivationSelectionChildResult(t *testing.T, root, nonce string) activationSelectionChildResult {
	t.Helper()
	path := filepath.Join(root, activationSelectionResultFile)
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		t.Fatalf("parent result path containment: %v", err)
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
	var result activationSelectionChildResult
	if err := decoder.Decode(&result); err != nil {
		t.Fatalf("decode child result: %v", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatalf("child result has trailing JSON or unreadable suffix: %v", err)
	}
	if err := validateActivationSelectionChildResult(result, nonce); err != nil {
		t.Fatalf("child result integrity: %v", err)
	}
	return result
}

func verifyActivationSelectionArtifacts(t *testing.T, root, nonce string) {
	t.Helper()
	fixtureRoot := filepath.Join(root, "fixture")
	result := readActivationSelectionChildResult(t, root, nonce)
	paths := activationSelectionFixturePaths(fixtureRoot)
	if err := validateHiddenSelectionPaths(fixtureRoot, paths); err != nil {
		t.Fatalf("parent read-only artifact path safety: %v", err)
	}
	alphaRoot := filepath.Join(fixtureRoot, "libraries", "alpha")
	betaRoot := filepath.Join(fixtureRoot, "libraries", "beta")
	// Alpha holds the one expected successful Sync; the remaining fixture roots stay clean.
	for label, recoveryRoot := range map[string]string{
		"Alpha game install": filepath.Join(fixtureRoot, "game", ".mod_keeper"),
		"Beta game install":  filepath.Join(fixtureRoot, "game-beta", ".mod_keeper"),
		"Beta":               betaRoot,
	} {
		if err := activationSelectionRecoveryClean(recoveryRoot); err != nil {
			t.Fatalf("parent read-only %s recovery roots: %v", label, err)
		}
	}
	verifyActivationSelectionAlphaDeployment(t, fixtureRoot, alphaRoot)
	alpha := readActivationSelectionManifest(t, fixtureRoot, alphaRoot, "Alpha", activationSelectionAlphaName, result.AlphaLibraryID, result.AlphaModID, result.AlphaModEnabled)
	beta := readActivationSelectionManifest(t, fixtureRoot, betaRoot, "Beta", activationSelectionBetaName, result.BetaLibraryID, result.BetaModID, result.BetaModEnabled)
	if alpha.ID == beta.ID || alpha.ModID == beta.ModID {
		t.Fatalf("persisted libraries/mods are not disjoint: Alpha=%+v Beta=%+v", alpha, beta)
	}
	verifyActivationSelectionArchive(t, filepath.Join(fixtureRoot, activationSelectionAlphaName+".zip"), activationSelectionAlphaName)
	verifyActivationSelectionArchive(t, filepath.Join(fixtureRoot, activationSelectionBetaName+".zip"), activationSelectionBetaName)
	assertActivationSelectionSentinel(t, root)
}

func verifyActivationSelectionAlphaDeployment(t *testing.T, fixtureRoot, alphaRoot string) {
	t.Helper()
	for _, name := range []string{"staging", "backups"} {
		path := filepath.Join(alphaRoot, name)
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("Alpha %s must remain a real recovery directory: mode=%v err=%v", name, info, err)
		}
		entries, err := os.ReadDir(path)
		if err != nil || len(entries) != 0 {
			t.Fatalf("Alpha %s has leftover Sync artifacts: entries=%v err=%v", name, entries, err)
		}
	}
	gameRoot := filepath.Join(fixtureRoot, "game")
	rules, err := spt.Discover(gameRoot)
	if err != nil {
		t.Fatalf("discover disposable Alpha game layout after real Sync: %v", err)
	}
	layout := deployment.Layout{LibraryRoot: alphaRoot, GameRoot: gameRoot, Rules: rules}
	if err := deployment.CheckNoPendingSync(layout); err != nil {
		t.Fatalf("Alpha deployment has pending recovery after released real Sync: %v", err)
	}
	ownershipKey := filepath.Join(alphaRoot, ".deployment-ownership-key")
	if err := requireHiddenSelectionPathWithin(fixtureRoot, ownershipKey); err != nil {
		t.Fatalf("Alpha deployment ownership key path containment: %v", err)
	}
	keyInfo, err := os.Lstat(ownershipKey)
	if err != nil || !keyInfo.Mode().IsRegular() || keyInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("Alpha deployment ownership key must already exist as a regular file: mode=%v err=%v", keyInfo, err)
	}
	state, err := deployment.LoadState(layout)
	if err != nil {
		t.Fatalf("read Alpha deployment ownership state after real Sync: %v", err)
	}
	wantTarget := filepath.ToSlash(filepath.Join(rules.ServerMods, activationSelectionAlphaName, "payload.txt"))
	var foundTarget bool
	for _, artifact := range state.Artifacts {
		if filepath.ToSlash(artifact.Target) == wantTarget {
			foundTarget = true
			break
		}
	}
	if !foundTarget {
		t.Fatalf("Alpha deployment state does not own expected target %q: %+v", wantTarget, state.Artifacts)
	}
	target := filepath.Join(gameRoot, rules.ServerMods, activationSelectionAlphaName, "payload.txt")
	if err := requireHiddenSelectionPathWithin(fixtureRoot, target); err != nil {
		t.Fatalf("Alpha deployed payload path containment: %v", err)
	}
	info, err := os.Lstat(target)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("Alpha deployed payload must be a regular file: mode=%v err=%v", info, err)
	}
	contents, err := os.ReadFile(target)
	if err != nil || string(contents) != "test archive" {
		t.Fatalf("Alpha deployed payload=%q err=%v; want the exact fixture bytes", contents, err)
	}
}

type activationSelectionManifest struct {
	ID    string                `toml:"id"`
	Name  string                `toml:"name"`
	Mods  map[string]models.Mod `toml:"mods"`
	ModID string                `toml:"-"`
}

func readActivationSelectionManifest(t *testing.T, fixtureRoot, root, wantName, wantModName, wantLibraryID, wantModID string, wantEnabled bool) activationSelectionManifest {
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
	if manifest.ID != wantLibraryID || manifest.Name != wantName || len(manifest.Mods) != 1 {
		t.Fatalf("persisted %s manifest identity/name/mod count=%q/%q/%d; want child ID %q, exact name, and one mod", wantName, manifest.ID, manifest.Name, len(manifest.Mods), wantLibraryID)
	}
	for id, mod := range manifest.Mods {
		if id != wantModID || mod.ID != id || mod.Name != wantModName || mod.Enabled != wantEnabled {
			t.Fatalf("persisted %s mod key/entry=%q/%+v; want child mod ID %q, name %q, enabled=%t", wantName, id, mod, wantModID, wantModName, wantEnabled)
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
