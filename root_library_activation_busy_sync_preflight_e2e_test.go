//go:build e2e && !server

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/backend/models"
)

type activationSelectionBusySyncPreflightFixture struct {
	sandboxRoot string
	nonce       string
	paths       activationSelectionPathSet
	workspace   *models.LibraryWorkspace
	alphaID     string
	betaID      string
}

func newActivationSelectionBusySyncPreflightFixture(t *testing.T) activationSelectionBusySyncPreflightFixture {
	t.Helper()
	sandboxRoot := newPrivateE2ERoot(t, "activation-selection-busy-preflight-")
	nonce := "activation-selection-busy-preflight-nonce"
	for path, contents := range map[string]string{
		filepath.Join(sandboxRoot, ".library-activation-selection-sandbox"): nonce,
		filepath.Join(sandboxRoot, "parent-sentinel.txt"):                   activationSelectionSentinel,
	} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	fixtureRoot := filepath.Join(sandboxRoot, "fixture")
	if err := os.Mkdir(fixtureRoot, 0700); err != nil {
		t.Fatal(err)
	}
	alphaID, betaID := "alpha-library-id", "beta-library-id"
	alphaRoot := filepath.Join(fixtureRoot, "libraries", "alpha")
	betaRoot := filepath.Join(fixtureRoot, "libraries", "beta")
	alphaGame := filepath.Join(fixtureRoot, "game")
	betaGame := filepath.Join(fixtureRoot, "game-beta")
	recovery := []string{
		filepath.Join(alphaGame, ".mod_keeper"),
		filepath.Join(betaGame, ".mod_keeper"),
		alphaRoot,
		betaRoot,
	}
	for _, root := range recovery {
		for _, name := range []string{"staging", "backups"} {
			if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
	activeID := alphaID
	paths := activationSelectionPathSet{
		fixtureRoot:  fixtureRoot,
		paths:        activationSelectionFixturePaths(fixtureRoot),
		libraryRoots: map[string]string{alphaID: alphaRoot, betaID: betaRoot},
		gameRoots:    map[string]string{alphaID: alphaGame, betaID: betaGame},
		recovery:     recovery,
	}
	workspace := &models.LibraryWorkspace{
		ActiveLibraryID: &activeID,
		Libraries: []models.LibraryEntry{
			models.SummaryEntry(models.LibrarySummary{ID: alphaID, Name: "Alpha", GameRoot: alphaGame, LibraryRoot: alphaRoot}),
			models.SummaryEntry(models.LibrarySummary{ID: betaID, Name: "Beta", GameRoot: betaGame, LibraryRoot: betaRoot}),
		},
	}
	return activationSelectionBusySyncPreflightFixture{
		sandboxRoot: sandboxRoot, nonce: nonce, paths: paths, workspace: workspace,
		alphaID: alphaID, betaID: betaID,
	}
}

func (f activationSelectionBusySyncPreflightFixture) validate(activeID, targetID, nonce string) error {
	return validateActivationSelectionBusySyncPreflight(f.sandboxRoot, nonce, f.paths.fixtureRoot, f.paths, f.workspace, activeID, targetID, f.alphaID, f.betaID)
}

func validateActivationSelectionBusySyncPreflight(sandboxRoot, nonce, actualFixtureRoot string, paths activationSelectionPathSet, workspace *models.LibraryWorkspace, activeID, targetID, alphaID, betaID string) error {
	if sandboxRoot == "" || nonce == "" {
		return fmt.Errorf("busy Sync preflight requires its private sandbox root and nonce")
	}
	if err := validateRegistryMissingParentRoot(sandboxRoot); err != nil {
		return fmt.Errorf("private sandbox root: %w", err)
	}
	wantFixtureRoot := filepath.Join(sandboxRoot, "fixture")
	if filepath.Clean(actualFixtureRoot) != filepath.Clean(paths.fixtureRoot) || filepath.Clean(paths.fixtureRoot) != filepath.Clean(wantFixtureRoot) {
		return fmt.Errorf("actual/path-set fixture roots %q/%q are not the owned sandbox fixture %q", actualFixtureRoot, paths.fixtureRoot, wantFixtureRoot)
	}
	if err := requireHiddenSelectionPathWithin(sandboxRoot, paths.fixtureRoot); err != nil {
		return fmt.Errorf("fixture root confinement: %w", err)
	}
	markerPath := filepath.Join(sandboxRoot, ".library-activation-selection-sandbox")
	if err := requireHiddenSelectionPathWithin(sandboxRoot, markerPath); err != nil {
		return fmt.Errorf("sandbox nonce marker confinement: %w", err)
	}
	markerInfo, err := os.Lstat(markerPath)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 || markerInfo.Mode().Perm() != 0600 {
		return fmt.Errorf("sandbox nonce marker is not a regular mode-0600 file: mode=%v err=%v", markerInfo, err)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || string(marker) != nonce {
		return fmt.Errorf("sandbox nonce marker does not match the owned child nonce: %v", err)
	}
	sentinelPath := filepath.Join(sandboxRoot, "parent-sentinel.txt")
	if err := requireHiddenSelectionPathWithin(sandboxRoot, sentinelPath); err != nil {
		return fmt.Errorf("parent sentinel confinement: %w", err)
	}
	sentinel, err := os.ReadFile(sentinelPath)
	if err != nil || string(sentinel) != activationSelectionSentinel {
		return fmt.Errorf("parent-owned sandbox sentinel changed before Sync: %v", err)
	}
	// The nonce-owned mode-0700 sandbox has one test child writer. As with the
	// fixture path checks elsewhere, this assumes no concurrent untrusted writer.
	if activeID != alphaID || targetID != betaID || alphaID == "" || betaID == "" || activeID == targetID {
		return fmt.Errorf("busy Sync must keep Alpha active and target only the distinct Beta library: active=%q target=%q Alpha=%q Beta=%q", activeID, targetID, alphaID, betaID)
	}
	expectedLibraryRoots := map[string]string{
		alphaID: filepath.Join(paths.fixtureRoot, "libraries", "alpha"),
		betaID:  filepath.Join(paths.fixtureRoot, "libraries", "beta"),
	}
	expectedGameRoots := map[string]string{
		alphaID: filepath.Join(paths.fixtureRoot, "game"),
		betaID:  filepath.Join(paths.fixtureRoot, "game-beta"),
	}
	if len(paths.libraryRoots) != len(expectedLibraryRoots) || len(paths.gameRoots) != len(expectedGameRoots) {
		return fmt.Errorf("busy Sync library/game path mappings are incomplete")
	}
	for id, expected := range expectedLibraryRoots {
		if filepath.Clean(paths.libraryRoots[id]) != filepath.Clean(expected) {
			return fmt.Errorf("library %q maps to %q; want its confined fixture root %q", id, paths.libraryRoots[id], expected)
		}
	}
	for id, expected := range expectedGameRoots {
		if filepath.Clean(paths.gameRoots[id]) != filepath.Clean(expected) {
			return fmt.Errorf("library %q maps to game root %q; want its confined fixture game %q", id, paths.gameRoots[id], expected)
		}
	}
	expectedPaths := activationSelectionFixturePaths(paths.fixtureRoot)
	if len(paths.paths) != len(expectedPaths) {
		return fmt.Errorf("busy Sync path set contains %d entries; want the %d known fixture paths", len(paths.paths), len(expectedPaths))
	}
	for label, expected := range expectedPaths {
		actual, ok := paths.paths[label]
		if !ok || filepath.Clean(actual) != filepath.Clean(expected) {
			return fmt.Errorf("busy Sync %s path is %q; want confined fixture path %q", label, actual, expected)
		}
	}
	if err := validateHiddenSelectionPaths(paths.fixtureRoot, paths.paths); err != nil {
		return fmt.Errorf("busy Sync fixture path safety: %w", err)
	}
	wantRecovery := []string{
		filepath.Join(paths.fixtureRoot, "game", ".mod_keeper"),
		filepath.Join(paths.fixtureRoot, "game-beta", ".mod_keeper"),
		expectedLibraryRoots[alphaID], expectedLibraryRoots[betaID],
	}
	if len(paths.recovery) != len(wantRecovery) {
		return fmt.Errorf("busy Sync recovery path set contains %d entries; want %d", len(paths.recovery), len(wantRecovery))
	}
	wantRecoverySet := make(map[string]bool, len(wantRecovery))
	for _, path := range wantRecovery {
		wantRecoverySet[filepath.Clean(path)] = true
	}
	for _, root := range paths.recovery {
		clean := filepath.Clean(root)
		if !wantRecoverySet[clean] {
			return fmt.Errorf("busy Sync recovery root %q is not one of the confined fixture roots", root)
		}
		delete(wantRecoverySet, clean)
		if err := requireHiddenSelectionPathWithin(paths.fixtureRoot, root); err != nil {
			return fmt.Errorf("busy Sync recovery root containment: %w", err)
		}
		if err := activationSelectionRecoveryClean(root); err != nil {
			return fmt.Errorf("busy Sync recovery root %q is not clean before task admission: %w", root, err)
		}
	}
	if len(wantRecoverySet) != 0 {
		return fmt.Errorf("busy Sync recovery path set omits expected fixture roots: %v", wantRecoverySet)
	}
	if err := activationSelectionProtectedPurgeQuarantineClean(
		paths.fixtureRoot,
		expectedGameRoots[alphaID],
		paths.paths["Alpha server destination"],
		paths.paths["Alpha client destination"],
	); err != nil {
		return fmt.Errorf("busy Sync purge-recovery preflight: %w", err)
	}
	if workspace == nil || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != activeID {
		var workspaceActive any
		if workspace != nil && workspace.ActiveLibraryID != nil {
			workspaceActive = *workspace.ActiveLibraryID
		}
		return fmt.Errorf("workspace active library=%v; want Alpha ID %q before Sync", workspaceActive, alphaID)
	}
	if len(workspace.Libraries) != 2 {
		return fmt.Errorf("workspace has %d libraries before Sync; want exactly Alpha and Beta", len(workspace.Libraries))
	}
	wantLocations := map[string]struct{ name, gameRoot, libraryRoot string }{
		alphaID: {name: "Alpha", gameRoot: expectedGameRoots[alphaID], libraryRoot: expectedLibraryRoots[alphaID]},
		betaID:  {name: "Beta", gameRoot: expectedGameRoots[betaID], libraryRoot: expectedLibraryRoots[betaID]},
	}
	seen := make(map[string]bool, len(wantLocations))
	for _, entry := range workspace.Libraries {
		if entry.Summary == nil || entry.Stub != nil {
			return fmt.Errorf("workspace contains an unresolved library entry before Sync")
		}
		summary := entry.Summary
		want, ok := wantLocations[summary.ID]
		if !ok || seen[summary.ID] {
			return fmt.Errorf("workspace library ID %q is unexpected or duplicated before Sync", summary.ID)
		}
		seen[summary.ID] = true
		if summary.Name != want.name || filepath.Clean(summary.GameRoot) != filepath.Clean(want.gameRoot) || filepath.Clean(summary.LibraryRoot) != filepath.Clean(want.libraryRoot) {
			return fmt.Errorf("workspace %s mapping is name/game/library %q/%q/%q; want %q/%q/%q", want.name, summary.Name, summary.GameRoot, summary.LibraryRoot, want.name, want.gameRoot, want.libraryRoot)
		}
	}
	if len(seen) != len(wantLocations) {
		return fmt.Errorf("workspace is missing an Alpha or Beta library mapping before Sync")
	}
	return nil
}

func TestActivationSelectionBusySyncPreflightRejectsUnsafeAndUnexpectedState(t *testing.T) {
	t.Run("accepts private clean fixture", func(t *testing.T) {
		fixture := newActivationSelectionBusySyncPreflightFixture(t)
		if err := fixture.validate(fixture.alphaID, fixture.betaID, fixture.nonce); err != nil {
			t.Fatalf("valid private clean fixture rejected: %v", err)
		}
	})
	t.Run("rejects non-private sandbox", func(t *testing.T) {
		fixture := newActivationSelectionBusySyncPreflightFixture(t)
		if err := os.Chmod(fixture.sandboxRoot, 0755); err != nil {
			t.Fatal(err)
		}
		if err := fixture.validate(fixture.alphaID, fixture.betaID, fixture.nonce); err == nil {
			t.Fatal("mode-0755 sandbox passed busy Sync preflight")
		}
	})
	t.Run("rejects escaped path", func(t *testing.T) {
		fixture := newActivationSelectionBusySyncPreflightFixture(t)
		fixture.paths.paths["Alpha game root"] = filepath.Join(fixture.sandboxRoot, "outside-game")
		if err := fixture.validate(fixture.alphaID, fixture.betaID, fixture.nonce); err == nil {
			t.Fatal("escaped game root passed busy Sync preflight")
		}
	})
	t.Run("rejects symlink path component", func(t *testing.T) {
		fixture := newActivationSelectionBusySyncPreflightFixture(t)
		path := filepath.Join(fixture.paths.fixtureRoot, "game", "EscapeFromTarkov.exe")
		if err := os.Symlink(fixture.sandboxRoot, path); err != nil {
			t.Fatal(err)
		}
		if err := fixture.validate(fixture.alphaID, fixture.betaID, fixture.nonce); err == nil {
			t.Fatal("symlinked game path passed busy Sync preflight")
		}
	})
	t.Run("rejects mismatched nonce", func(t *testing.T) {
		fixture := newActivationSelectionBusySyncPreflightFixture(t)
		if err := fixture.validate(fixture.alphaID, fixture.betaID, fixture.nonce+"-wrong"); err == nil {
			t.Fatal("mismatched sandbox nonce passed busy Sync preflight")
		}
	})
	t.Run("rejects unexpected active argument", func(t *testing.T) {
		fixture := newActivationSelectionBusySyncPreflightFixture(t)
		if err := fixture.validate(fixture.betaID, fixture.betaID, fixture.nonce); err == nil {
			t.Fatal("unexpected active library ID passed busy Sync preflight")
		}
	})
	t.Run("rejects unexpected workspace active library", func(t *testing.T) {
		fixture := newActivationSelectionBusySyncPreflightFixture(t)
		activeID := fixture.betaID
		fixture.workspace.ActiveLibraryID = &activeID
		if err := fixture.validate(fixture.alphaID, fixture.betaID, fixture.nonce); err == nil {
			t.Fatal("workspace with Beta active passed busy Sync preflight")
		}
	})
	t.Run("rejects unexpected target ID", func(t *testing.T) {
		fixture := newActivationSelectionBusySyncPreflightFixture(t)
		if err := fixture.validate(fixture.alphaID, "outside-library-id", fixture.nonce); err == nil {
			t.Fatal("unexpected target library ID passed busy Sync preflight")
		}
	})
	t.Run("rejects incorrect game mapping", func(t *testing.T) {
		fixture := newActivationSelectionBusySyncPreflightFixture(t)
		fixture.workspace.Libraries[0].Summary.GameRoot = fixture.paths.gameRoots[fixture.betaID]
		if err := fixture.validate(fixture.alphaID, fixture.betaID, fixture.nonce); err == nil {
			t.Fatal("Alpha mapped to Beta game root passed busy Sync preflight")
		}
	})
	t.Run("rejects dirty recovery root", func(t *testing.T) {
		fixture := newActivationSelectionBusySyncPreflightFixture(t)
		pending := filepath.Join(fixture.paths.libraryRoots[fixture.alphaID], "staging", "unexpected-pending-state")
		if err := os.WriteFile(pending, []byte("pending"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := fixture.validate(fixture.alphaID, fixture.betaID, fixture.nonce); err == nil {
			t.Fatal("dirty Alpha recovery root passed busy Sync preflight")
		}
	})
	for _, record := range []struct {
		name     string
		filename string
	}{
		{name: "canonical journal", filename: "sync-intent.toml"},
		{name: "operation journal", filename: ".sync-intent-op-test-token.toml"},
		{name: "retired journal", filename: ".sync-intent-retired-test-token.toml"},
	} {
		t.Run("rejects "+record.name, func(t *testing.T) {
			fixture := newActivationSelectionBusySyncPreflightFixture(t)
			path := filepath.Join(fixture.paths.libraryRoots[fixture.alphaID], record.filename)
			if err := os.WriteFile(path, []byte("record"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := fixture.validate(fixture.alphaID, fixture.betaID, fixture.nonce); err == nil {
				t.Fatalf("Sync intent record %q passed busy Sync preflight", record.filename)
			}
		})
	}
	t.Run("rejects purge recovery manifest", func(t *testing.T) {
		fixture := newActivationSelectionBusySyncPreflightFixture(t)
		path := filepath.Join(fixture.paths.libraryRoots[fixture.alphaID], ".modkeeper-purge-recovery.toml")
		if err := os.WriteFile(path, []byte("record"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := fixture.validate(fixture.alphaID, fixture.betaID, fixture.nonce); err == nil {
			t.Fatal("purge recovery manifest passed busy Sync preflight")
		}
	})
	t.Run("rejects library-root purge quarantine", func(t *testing.T) {
		fixture := newActivationSelectionBusySyncPreflightFixture(t)
		path := filepath.Join(fixture.paths.libraryRoots[fixture.alphaID], ".mkp-orphan")
		if err := os.WriteFile(path, []byte("quarantine"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := fixture.validate(fixture.alphaID, fixture.betaID, fixture.nonce); err == nil {
			t.Fatal("library-root purge quarantine passed busy Sync preflight")
		}
	})
	t.Run("rejects protected-root purge quarantine symlink", func(t *testing.T) {
		fixture := newActivationSelectionBusySyncPreflightFixture(t)
		serverRoot := fixture.paths.paths["Alpha server destination"]
		if err := os.MkdirAll(serverRoot, 0700); err != nil {
			t.Fatal(err)
		}
		quarantine := filepath.Join(serverRoot, ".mkp-orphan")
		if err := os.Symlink(fixture.paths.libraryRoots[fixture.alphaID], quarantine); err != nil {
			t.Fatal(err)
		}
		if err := fixture.validate(fixture.alphaID, fixture.betaID, fixture.nonce); err == nil {
			t.Fatal("protected-root purge quarantine symlink passed busy Sync preflight")
		}
	})
	for _, rootLabel := range []string{"Alpha server destination", "Alpha client destination"} {
		t.Run("rejects non-directory "+rootLabel, func(t *testing.T) {
			fixture := newActivationSelectionBusySyncPreflightFixture(t)
			protectedRoot := fixture.paths.paths[rootLabel]
			if err := os.MkdirAll(filepath.Dir(protectedRoot), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(protectedRoot, []byte("not a directory"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := fixture.validate(fixture.alphaID, fixture.betaID, fixture.nonce); err == nil {
				t.Fatalf("regular-file protected root %q passed busy Sync preflight", protectedRoot)
			}
		})
	}
}
