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

const (
	hiddenBulkResultFile          = "library-hidden-bulk-result.json"
	hiddenBulkResultVersion       = 1
	hiddenBulkLegacyAlpha         = "hidden-bulk-alpha"
	hiddenBulkLegacyBeta          = "hidden-bulk-beta"
	hiddenBulkLegacyGamma         = "hidden-bulk-gamma"
	hiddenBulkScenarioLegacyID    = "hidden-selection"
	hiddenBulkScenarioSelectAllID = "select-all-visible"
)

type hiddenBulkDisableScenario struct {
	id                  string
	alphaName           string
	betaName            string
	gammaName           string
	filter              string
	selectAllVisible    bool
	selectedAfterAction [3]bool
	enabledAfterAction  [3]bool
	disabledNames       []string
}

func hiddenBulkScenarioForID(id string) (hiddenBulkDisableScenario, bool) {
	switch id {
	case hiddenBulkScenarioLegacyID:
		return hiddenBulkDisableScenario{
			id: hiddenBulkScenarioLegacyID, alphaName: hiddenBulkLegacyAlpha,
			betaName: hiddenBulkLegacyBeta, gammaName: hiddenBulkLegacyGamma,
			filter: hiddenBulkLegacyAlpha, selectedAfterAction: [3]bool{true, true, false},
			enabledAfterAction: [3]bool{false, false, true}, disabledNames: []string{hiddenBulkLegacyAlpha, hiddenBulkLegacyBeta},
		}, true
	case hiddenBulkScenarioSelectAllID:
		return hiddenBulkDisableScenario{
			id: hiddenBulkScenarioSelectAllID, alphaName: hiddenBulkAlpha,
			betaName: hiddenBulkBeta, gammaName: hiddenBulkGamma, filter: hiddenBulkQuery,
			selectAllVisible: true, selectedAfterAction: [3]bool{false, true, false},
			enabledAfterAction: [3]bool{true, false, true}, disabledNames: []string{hiddenBulkBeta},
		}, true
	default:
		return hiddenBulkDisableScenario{}, false
	}
}

func (scenario hiddenBulkDisableScenario) modNames() []string {
	return []string{scenario.alphaName, scenario.betaName, scenario.gammaName}
}

func hiddenBulkSentinelForNonce(nonce string) string {
	return hiddenBulkSentinel + ":" + nonce
}

type hiddenBulkDisableResult struct {
	Version                 int      `json:"version"`
	Nonce                   string   `json:"nonce"`
	Scenario                string   `json:"scenario"`
	LibraryID               string   `json:"libraryId"`
	AlphaName               string   `json:"alphaName"`
	BetaName                string   `json:"betaName"`
	GammaName               string   `json:"gammaName"`
	AlphaModID              string   `json:"alphaModId"`
	BetaModID               string   `json:"betaModId"`
	GammaModID              string   `json:"gammaModId"`
	AlphaInitiallyEnabled   bool     `json:"alphaInitiallyEnabled"`
	BetaInitiallyEnabled    bool     `json:"betaInitiallyEnabled"`
	GammaInitiallyEnabled   bool     `json:"gammaInitiallyEnabled"`
	AlphaEnabledAfterAction bool     `json:"alphaEnabledAfterAction"`
	BetaEnabledAfterAction  bool     `json:"betaEnabledAfterAction"`
	GammaEnabledAfterAction bool     `json:"gammaEnabledAfterAction"`
	BulkCallLibraryID       string   `json:"bulkCallLibraryId"`
	BulkCallAction          string   `json:"bulkCallAction"`
	BulkCallModIDs          []string `json:"bulkCallModIds"`
	BulkCallCount           int      `json:"bulkCallCount"`
	TaskAttemptCount        int      `json:"taskAttemptCount"`
}

func hiddenBulkArchivePaths(fixtureRoot string, scenario hiddenBulkDisableScenario) map[string]string {
	return map[string]string{
		"Alpha archive": filepath.Join(fixtureRoot, scenario.alphaName+".zip"),
		"Beta archive":  filepath.Join(fixtureRoot, scenario.betaName+".zip"),
		"Gamma archive": filepath.Join(fixtureRoot, scenario.gammaName+".zip"),
	}
}

func hiddenBulkEnvironmentPaths(root string) map[string]string {
	home := filepath.Join(root, "home")
	temporary := filepath.Join(root, "tmp")
	return map[string]string{
		"home": home, "config home": filepath.Join(root, "config"),
		"data home": filepath.Join(root, "data"), "cache home": filepath.Join(root, "cache"),
		"state home": filepath.Join(root, "state"), "runtime directory": filepath.Join(root, "runtime"),
		"temporary directory": temporary,
	}
}

func preflightHiddenBulkParent(root string, scenario hiddenBulkDisableScenario) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("validate canonical private parent root: %w", err)
	}
	fixtureRoot := filepath.Join(root, "fixture")
	if err := preflightHiddenSelectionFixture(root, fixtureRoot); err != nil {
		return fmt.Errorf("fixture paths: %w", err)
	}
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"),
		filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"),
		filepath.Join(gameRoot, "BepInEx", "plugins"), libraryRoot,
		filepath.Join(fixtureRoot, "config", "config.toml"),
	); err != nil {
		return fmt.Errorf("predicted game, library, install, recovery, and config paths: %w", err)
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, hiddenBulkArchivePaths(fixtureRoot, scenario)); err != nil {
		return fmt.Errorf("predicted archive paths: %w", err)
	}
	paths := map[string]string{
		"nonce marker":    filepath.Join(root, ".library-hidden-bulk-sandbox"),
		"parent sentinel": filepath.Join(root, "parent-sentinel.txt"),
		"child result":    filepath.Join(root, hiddenBulkResultFile),
		"task state":      filepath.Join(root, "task-state"),
	}
	for label, path := range hiddenBulkEnvironmentPaths(root) {
		paths[label] = path
	}
	for label, path := range paths {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s path: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s path must be fresh: %w", label, err)
		}
	}
	return nil
}

func createHiddenBulkEnvironment(root string) error {
	for _, path := range hiddenBulkEnvironmentPaths(root) {
		if err := os.Mkdir(path, 0700); err != nil {
			return fmt.Errorf("create isolated directory %q: %w", path, err)
		}
	}
	return validateHiddenBulkEnvironment(root)
}

func validateHiddenBulkEnvironment(root string) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("validate private parent-owned sandbox root: %w", err)
	}
	for label, path := range hiddenBulkEnvironmentPaths(root) {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s path containment and symlink preflight: %w", label, err)
		}
		if err := validateRegistryMissingParentPathAncestry(path, false); err != nil {
			return fmt.Errorf("%s complete directory ancestry: %w", label, err)
		}
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
			return fmt.Errorf("parent-created %s must be a real mode-0700 directory at %q: info=%v err=%v", label, path, info, err)
		}
		entries, err := os.ReadDir(path)
		if err != nil || len(entries) != 0 {
			return fmt.Errorf("parent-created %s must be empty at %q: entries=%v err=%v", label, path, entries, err)
		}
	}
	return nil
}

func writeHiddenBulkDisableResult(root string, result hiddenBulkDisableResult) error {
	scenario, ok := hiddenBulkScenarioForID(result.Scenario)
	if !ok {
		return fmt.Errorf("unknown child result scenario %q", result.Scenario)
	}
	if err := validateHiddenBulkDisableResult(result, result.Nonce, scenario); err != nil {
		return fmt.Errorf("validate child result before write: %w", err)
	}
	path := filepath.Join(root, hiddenBulkResultFile)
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

func readHiddenBulkDisableResult(t *testing.T, root, nonce string, scenario hiddenBulkDisableScenario) hiddenBulkDisableResult {
	t.Helper()
	path := filepath.Join(root, hiddenBulkResultFile)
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
	var result hiddenBulkDisableResult
	if err := decoder.Decode(&result); err != nil {
		t.Fatalf("decode child result: %v", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatalf("child result has trailing JSON or unreadable suffix: %v", err)
	}
	if err := validateHiddenBulkDisableResult(result, nonce, scenario); err != nil {
		t.Fatalf("child result integrity: %v", err)
	}
	return result
}

func validateHiddenBulkDisableResult(result hiddenBulkDisableResult, expectedNonce string, expectedScenario hiddenBulkDisableScenario) error {
	if result.Version != hiddenBulkResultVersion {
		return fmt.Errorf("result version=%d; want %d", result.Version, hiddenBulkResultVersion)
	}
	if expectedNonce == "" || result.Nonce != expectedNonce {
		return fmt.Errorf("result nonce does not match parent nonce")
	}
	if result.Scenario != expectedScenario.id || result.AlphaName != expectedScenario.alphaName || result.BetaName != expectedScenario.betaName || result.GammaName != expectedScenario.gammaName {
		return fmt.Errorf("result scenario/names=%q/%q/%q/%q; want %q/%q/%q/%q", result.Scenario, result.AlphaName, result.BetaName, result.GammaName, expectedScenario.id, expectedScenario.alphaName, expectedScenario.betaName, expectedScenario.gammaName)
	}
	ids := []struct {
		name string
		id   string
	}{
		{"library", result.LibraryID}, {"Alpha", result.AlphaModID},
		{"Beta", result.BetaModID}, {"Gamma", result.GammaModID},
	}
	seen := make(map[string]string, len(ids))
	for _, entry := range ids {
		if !hiddenBulkSafeID(entry.id) {
			return fmt.Errorf("%s ID %q is not a safe path component", entry.name, entry.id)
		}
		if previous, ok := seen[entry.id]; ok {
			return fmt.Errorf("%s and %s IDs are not distinct", previous, entry.name)
		}
		seen[entry.id] = entry.name
	}
	if !result.AlphaInitiallyEnabled || !result.BetaInitiallyEnabled || !result.GammaInitiallyEnabled {
		return fmt.Errorf("initial enabled states=%t/%t/%t; want all enabled", result.AlphaInitiallyEnabled, result.BetaInitiallyEnabled, result.GammaInitiallyEnabled)
	}
	gotEnabled := [3]bool{result.AlphaEnabledAfterAction, result.BetaEnabledAfterAction, result.GammaEnabledAfterAction}
	if gotEnabled != expectedScenario.enabledAfterAction {
		return fmt.Errorf("final enabled states=%t/%t/%t; want %t/%t/%t", gotEnabled[0], gotEnabled[1], gotEnabled[2], expectedScenario.enabledAfterAction[0], expectedScenario.enabledAfterAction[1], expectedScenario.enabledAfterAction[2])
	}
	if result.BulkCallCount != 1 || result.TaskAttemptCount != 0 {
		return fmt.Errorf("child observed bulk calls=%d and task attempts=%d; want exactly one call and no task attempts", result.BulkCallCount, result.TaskAttemptCount)
	}
	modIDByName := map[string]string{
		expectedScenario.alphaName: result.AlphaModID,
		expectedScenario.betaName:  result.BetaModID,
		expectedScenario.gammaName: result.GammaModID,
	}
	wantCallIDs := make([]string, 0, len(expectedScenario.disabledNames))
	for _, name := range expectedScenario.disabledNames {
		wantCallIDs = append(wantCallIDs, modIDByName[name])
	}
	gotCallIDs := append([]string(nil), result.BulkCallModIDs...)
	slices.Sort(wantCallIDs)
	slices.Sort(gotCallIDs)
	if result.BulkCallLibraryID != result.LibraryID || result.BulkCallAction != string(models.BulkActionDisable) || !slices.Equal(gotCallIDs, wantCallIDs) {
		return fmt.Errorf("child bulk call library/action/mod IDs=%q/%q/%v; want %q/%q/%v", result.BulkCallLibraryID, result.BulkCallAction, result.BulkCallModIDs, result.LibraryID, models.BulkActionDisable, wantCallIDs)
	}
	return nil
}

func hiddenBulkSafeID(id string) bool {
	return id != "" && id != "." && id != ".." && filepath.Clean(id) == id && filepath.Base(id) == id && !strings.ContainsAny(id, `/\\:`)
}

func validateHiddenBulkDisableArtifacts(t *testing.T, root, nonce string, scenario hiddenBulkDisableScenario) {
	t.Helper()
	result := readHiddenBulkDisableResult(t, root, nonce, scenario)
	fixtureRoot := filepath.Join(root, "fixture")
	gameRoot := filepath.Join(fixtureRoot, "game")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	artifactPaths := map[string]string{
		"library manifest":   filepath.Join(libraryRoot, "manifest.toml"),
		"library staging":    filepath.Join(libraryRoot, "staging"),
		"library backups":    filepath.Join(libraryRoot, "backups"),
		"library cache":      filepath.Join(libraryRoot, "cache.toml"),
		"deployment state":   filepath.Join(libraryRoot, "deployment-v2.toml"),
		"sync intent":        filepath.Join(libraryRoot, "sync-intent.toml"),
		"deployment mods":    filepath.Join(gameRoot, ".mod_keeper", "mods"),
		"deployment staging": filepath.Join(gameRoot, ".mod_keeper", "staging"),
		"deployment backups": filepath.Join(gameRoot, ".mod_keeper", "backups"),
		"application config": filepath.Join(fixtureRoot, "config", "config.toml"),
	}
	for label, path := range hiddenBulkArchivePaths(fixtureRoot, scenario) {
		artifactPaths[label] = path
	}
	expected := []struct {
		name string
		id   string
	}{
		{scenario.alphaName, result.AlphaModID},
		{scenario.betaName, result.BetaModID},
		{scenario.gammaName, result.GammaModID},
	}
	for _, mod := range expected {
		artifactPaths["payload "+mod.name] = filepath.Join(libraryRoot, "mods", mod.id, "SPT", "user", "mods", mod.name, "payload.txt")
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, artifactPaths); err != nil {
		t.Fatalf("parent read-only artifact paths: %v", err)
	}
	var manifest struct {
		ID      string                `toml:"id"`
		IsDirty bool                  `toml:"isDirty"`
		Mods    map[string]models.Mod `toml:"mods"`
	}
	manifestMetadata, err := toml.DecodeFile(filepath.Join(libraryRoot, "manifest.toml"), &manifest)
	if err != nil {
		t.Fatalf("parent read-only library manifest decode: %v", err)
	}
	if manifest.ID != result.LibraryID || !manifest.IsDirty || len(manifest.Mods) != 3 {
		t.Fatalf("parent read-only manifest identity/dirty/mod count = %q/%t/%d; want child library ID %q, dirty true, exactly three", manifest.ID, manifest.IsDirty, len(manifest.Mods), result.LibraryID)
	}
	for _, mod := range expected {
		persisted, ok := manifest.Mods[mod.id]
		if !ok || persisted.ID != mod.id || persisted.Name != mod.name {
			t.Fatalf("persisted mod for exact child ID %q = %+v found=%t; want name %q", mod.id, persisted, ok, mod.name)
		}
		var enabled bool
		switch mod.id {
		case result.AlphaModID:
			enabled = result.AlphaEnabledAfterAction
		case result.BetaModID:
			enabled = result.BetaEnabledAfterAction
		case result.GammaModID:
			enabled = result.GammaEnabledAfterAction
		}
		if persisted.Enabled != enabled {
			t.Fatalf("persisted enabled state for %s ID %s=%t, want child state %t", mod.name, mod.id, persisted.Enabled, enabled)
		}
		if !manifestMetadata.IsDefined("mods", mod.id, "isActive") {
			t.Fatalf("parent library manifest omits explicit mods.%s.isActive for %s", mod.id, mod.name)
		}
		payloadPath := filepath.Join(libraryRoot, "mods", mod.id, "SPT", "user", "mods", mod.name, "payload.txt")
		payload, err := os.ReadFile(payloadPath)
		if err != nil || string(payload) != "test archive" {
			t.Fatalf("parent installed payload bytes for %s = %q err=%v; want exact fixture payload", mod.id, payload, err)
		}
	}
	if len(manifest.Mods) != len(expected) {
		t.Fatalf("persisted manifest has %d mods; want exactly the three child IDs", len(manifest.Mods))
	}
	for _, name := range scenario.modNames() {
		archive, err := zip.OpenReader(filepath.Join(fixtureRoot, name+".zip"))
		if err != nil {
			t.Fatalf("parent read-only fixture payload archive %s: %v", name, err)
		}
		if len(archive.File) != 1 || archive.File[0].Name != "SPT/user/mods/"+name+"/payload.txt" {
			_ = archive.Close()
			t.Fatalf("fixture archive %s entries = %+v", name, archive.File)
		}
		payload, readErr := archive.File[0].Open()
		if readErr != nil {
			_ = archive.Close()
			t.Fatalf("open fixture archive payload %s: %v", name, readErr)
		}
		data, readErr := io.ReadAll(payload)
		closePayloadErr := payload.Close()
		archiveCloseErr := archive.Close()
		if readErr != nil || closePayloadErr != nil || archiveCloseErr != nil || string(data) != "test archive" {
			t.Fatalf("fixture archive payload %s = %q, errors read=%v payload-close=%v archive-close=%v; want exact bytes", name, data, readErr, closePayloadErr, archiveCloseErr)
		}
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	assertEmptyHiddenBulkDeploymentRoots(t, gameRoot)
	sentinelPath := filepath.Join(root, "parent-sentinel.txt")
	info, err := os.Lstat(sentinelPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		t.Fatalf("parent sentinel is not a regular mode-0600 file: info=%v err=%v", info, err)
	}
	contents, err := os.ReadFile(sentinelPath)
	wantSentinel := hiddenBulkSentinelForNonce(nonce)
	if err != nil || string(contents) != wantSentinel {
		t.Fatalf("parent sentinel bytes = %q err=%v; want unchanged %q", contents, err, wantSentinel)
	}
}

func assertEmptyHiddenBulkDeploymentRoots(t *testing.T, gameRoot string) {
	t.Helper()
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	for _, name := range []string{"mods", "staging", "backups"} {
		entries, err := os.ReadDir(filepath.Join(deploymentRoot, name))
		if err != nil || len(entries) != 0 {
			t.Fatalf("unused game deployment %s entries=%v err=%v; want empty", name, entries, err)
		}
	}
}
