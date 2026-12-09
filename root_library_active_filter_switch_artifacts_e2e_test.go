//go:build e2e && !server

package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/models"
)

type libraryActiveFilterToggleResult struct {
	Version                 int      `json:"version"`
	Nonce                   string   `json:"nonce"`
	LibraryID               string   `json:"libraryId"`
	AlphaName               string   `json:"alphaName"`
	BetaName                string   `json:"betaName"`
	AlphaModID              string   `json:"alphaModId"`
	BetaModID               string   `json:"betaModId"`
	AlphaInitiallyEnabled   bool     `json:"alphaInitiallyEnabled"`
	BetaInitiallyEnabled    bool     `json:"betaInitiallyEnabled"`
	AlphaEnabledAfterAction bool     `json:"alphaEnabledAfterAction"`
	BetaEnabledAfterAction  bool     `json:"betaEnabledAfterAction"`
	BulkCallLibraryID       string   `json:"bulkCallLibraryId"`
	BulkCallAction          string   `json:"bulkCallAction"`
	BulkCallModIDs          []string `json:"bulkCallModIds"`
	BulkCallCount           int      `json:"bulkCallCount"`
	TaskAttemptCount        int      `json:"taskAttemptCount"`
	SelectedModIDs          []string `json:"selectedModIds"`
}

func libraryActiveFilterArchivePaths(fixtureRoot string) map[string]string {
	return map[string]string{
		"Alpha archive": filepath.Join(fixtureRoot, libraryActiveFilterAlphaName+".zip"),
		"Beta archive":  filepath.Join(fixtureRoot, libraryActiveFilterBetaName+".zip"),
	}
}

func writeLibraryActiveFilterToggleResult(root string, result libraryActiveFilterToggleResult) error {
	if err := validateLibraryActiveFilterToggleResult(result, result.Nonce); err != nil {
		return fmt.Errorf("validate child result before write: %w", err)
	}
	path := filepath.Join(root, libraryActiveFilterResultFile)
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

func validateLibraryActiveFilterToggleResult(result libraryActiveFilterToggleResult, expectedNonce string) error {
	if result.Version != libraryActiveFilterResultSchema {
		return fmt.Errorf("result version=%d; want %d", result.Version, libraryActiveFilterResultSchema)
	}
	if expectedNonce == "" || result.Nonce != expectedNonce {
		return fmt.Errorf("result nonce does not match parent nonce")
	}
	if result.AlphaName != libraryActiveFilterAlphaName || result.BetaName != libraryActiveFilterBetaName {
		return fmt.Errorf("result fixture names=%q/%q; want exact Alpha/Beta names %q/%q", result.AlphaName, result.BetaName, libraryActiveFilterAlphaName, libraryActiveFilterBetaName)
	}
	ids := []struct{ label, value string }{
		{"library", result.LibraryID}, {"Alpha", result.AlphaModID}, {"Beta", result.BetaModID},
	}
	seen := make(map[string]string, len(ids))
	for _, item := range ids {
		if !libraryActiveFilterSafeID(item.value) {
			return fmt.Errorf("%s ID %q is not a safe path component", item.label, item.value)
		}
		if previous, duplicate := seen[item.value]; duplicate {
			return fmt.Errorf("%s and %s IDs are not distinct", previous, item.label)
		}
		seen[item.value] = item.label
	}
	if !result.AlphaInitiallyEnabled || !result.BetaInitiallyEnabled || result.AlphaEnabledAfterAction || !result.BetaEnabledAfterAction {
		return fmt.Errorf("enabled states initial=%t/%t final=%t/%t; want both initially enabled and only Alpha disabled", result.AlphaInitiallyEnabled, result.BetaInitiallyEnabled, result.AlphaEnabledAfterAction, result.BetaEnabledAfterAction)
	}
	if result.BulkCallCount != 1 || result.TaskAttemptCount != 0 {
		return fmt.Errorf("child observed BulkUpdateMods calls=%d and task attempts=%d; want exactly one call and no tasks", result.BulkCallCount, result.TaskAttemptCount)
	}
	if result.BulkCallLibraryID != result.LibraryID || result.BulkCallAction != string(models.BulkActionDisable) || !slices.Equal(result.BulkCallModIDs, []string{result.AlphaModID}) {
		return fmt.Errorf("exact forwarded call library/action/IDs=%q/%q/%v; want %q/%s/[%s]", result.BulkCallLibraryID, result.BulkCallAction, result.BulkCallModIDs, result.LibraryID, models.BulkActionDisable, result.AlphaModID)
	}
	if !slices.Equal(result.SelectedModIDs, []string{result.AlphaModID}) {
		return fmt.Errorf("retained selected IDs=%v; want exact Alpha ID %q", result.SelectedModIDs, result.AlphaModID)
	}
	return nil
}

func readLibraryActiveFilterToggleResult(t *testing.T, root, nonce string) libraryActiveFilterToggleResult {
	t.Helper()
	path := filepath.Join(root, libraryActiveFilterResultFile)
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
	var result libraryActiveFilterToggleResult
	if err := decoder.Decode(&result); err != nil {
		t.Fatalf("decode child result: %v", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatalf("child result has trailing JSON or unreadable suffix: %v", err)
	}
	if err := validateLibraryActiveFilterToggleResult(result, nonce); err != nil {
		t.Fatalf("child result integrity: %v", err)
	}
	return result
}

func validateLibraryActiveFilterToggleArtifacts(t *testing.T, root, nonce string) {
	t.Helper()
	result := readLibraryActiveFilterToggleResult(t, root, nonce)
	fixtureRoot := filepath.Join(root, "fixture")
	gameRoot := filepath.Join(fixtureRoot, "game")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	paths := map[string]string{
		"application config": filepath.Join(fixtureRoot, "config", "config.toml"),
		"library manifest":   filepath.Join(libraryRoot, "manifest.toml"),
		"library cache":      filepath.Join(libraryRoot, "cache.toml"),
		"library staging":    filepath.Join(libraryRoot, "staging"),
		"library backups":    filepath.Join(libraryRoot, "backups"),
		"deployment state":   filepath.Join(libraryRoot, "deployment-v2.toml"),
		"sync intent":        filepath.Join(libraryRoot, "sync-intent.toml"),
		"deployment mods":    filepath.Join(gameRoot, ".mod_keeper", "mods"),
		"deployment staging": filepath.Join(gameRoot, ".mod_keeper", "staging"),
		"deployment backups": filepath.Join(gameRoot, ".mod_keeper", "backups"),
	}
	for label, path := range libraryActiveFilterArchivePaths(fixtureRoot) {
		paths[label] = path
	}
	for _, mod := range []struct{ name, id string }{
		{libraryActiveFilterAlphaName, result.AlphaModID}, {libraryActiveFilterBetaName, result.BetaModID},
	} {
		paths["payload "+mod.name] = filepath.Join(libraryRoot, "mods", mod.id, "SPT", "user", "mods", mod.name, "payload.txt")
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, paths); err != nil {
		t.Fatalf("parent read-only artifact path safety: %v", err)
	}
	var manifest struct {
		ID      string                `toml:"id"`
		IsDirty bool                  `toml:"isDirty"`
		Mods    map[string]models.Mod `toml:"mods"`
	}
	metadata, err := toml.DecodeFile(filepath.Join(libraryRoot, "manifest.toml"), &manifest)
	if err != nil {
		t.Fatalf("parent read-only library manifest decode: %v", err)
	}
	if manifest.ID != result.LibraryID || !manifest.IsDirty || len(manifest.Mods) != 2 {
		t.Fatalf("persisted library manifest ID/dirty/mod count=%q/%t/%d; want child library ID %q, dirty, exactly two mods", manifest.ID, manifest.IsDirty, len(manifest.Mods), result.LibraryID)
	}
	for _, want := range []struct {
		name    string
		id      string
		enabled bool
	}{{libraryActiveFilterAlphaName, result.AlphaModID, false}, {libraryActiveFilterBetaName, result.BetaModID, true}} {
		mod, found := manifest.Mods[want.id]
		if !found || mod.ID != want.id || mod.Name != want.name || mod.Enabled != want.enabled {
			t.Fatalf("persisted mod for exact ID %q=%+v found=%t; want name %q and enabled=%t", want.id, mod, found, want.name, want.enabled)
		}
		if !metadata.IsDefined("mods", want.id, "isActive") {
			t.Fatalf("persisted manifest omits explicit mods.%s.isActive for %s", want.id, want.name)
		}
		payloadPath := filepath.Join(libraryRoot, "mods", want.id, "SPT", "user", "mods", want.name, "payload.txt")
		payload, err := os.ReadFile(payloadPath)
		if err != nil || string(payload) != "test archive" {
			t.Fatalf("parent installed payload for %s ID %s=%q err=%v; want exact fixture bytes", want.name, want.id, payload, err)
		}
		verifyLibraryActiveFilterArchive(t, filepath.Join(fixtureRoot, want.name+".zip"), want.name)
	}
	if len(manifest.Mods) != 2 {
		t.Fatalf("persisted manifest has %d mods; want exactly the two nonce-bound IDs", len(manifest.Mods))
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, gameRoot)
	assertLibraryActiveFilterSentinel(t, root, nonce)
}

func verifyLibraryActiveFilterArchive(t *testing.T, path, name string) {
	t.Helper()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("parent read-only fixture archive %s: %v", name, err)
	}
	if len(archive.File) != 1 || archive.File[0].Name != "SPT/user/mods/"+name+"/payload.txt" {
		_ = archive.Close()
		t.Fatalf("fixture archive %s entries=%+v; want its exact one-file payload", name, archive.File)
	}
	file, err := archive.File[0].Open()
	if err != nil {
		_ = archive.Close()
		t.Fatalf("open fixture archive payload %s: %v", name, err)
	}
	contents, readErr := io.ReadAll(file)
	closeFileErr := file.Close()
	closeArchiveErr := archive.Close()
	if readErr != nil || closeFileErr != nil || closeArchiveErr != nil || string(contents) != "test archive" {
		t.Fatalf("archive payload %s=%q read=%v file-close=%v archive-close=%v; want exact fixture bytes", name, contents, readErr, closeFileErr, closeArchiveErr)
	}
}
