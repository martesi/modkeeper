//go:build windows

package backend

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/deployment"
	"golang.org/x/sys/windows"
)

func windowsAssertEmptyRecoveryInputs(layout deployment.Layout) error {
	return windowsAssertRecoveryInputs(layout, false)
}

func windowsAssertCompletedSyncRecoveryState(layout deployment.Layout) error {
	return windowsAssertRecoveryInputs(layout, true)
}

func windowsAssertRecoveryInputs(layout deployment.Layout, completedSync bool) error {
	if err := windowsRequireOrdinaryDirectory(layout.LibraryRoot); err != nil {
		return fmt.Errorf("library root: %w", err)
	}
	paths := layout.Paths()
	for _, dir := range []string{paths.Staging, paths.Backups} {
		if err := windowsRequireOrdinaryDirectory(dir); err != nil {
			return fmt.Errorf("recovery directory %q: %w", dir, err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return fmt.Errorf("read recovery directory %q: %w", dir, err)
		}
		if len(entries) != 0 {
			return fmt.Errorf("recovery directory %q contains %d entries: %v", dir, len(entries), entries)
		}
	}
	for _, path := range []string{
		filepath.Join(layout.LibraryRoot, ".deployment-policy.pending"),
		filepath.Join(layout.LibraryRoot, ".modkeeper-purge-recovery.toml"),
	} {
		if err := windowsRequireNoReparseThrough(path); err != nil {
			return fmt.Errorf("recovery path %q: %w", path, err)
		}
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("recovery input %q is not absent: %v", path, err)
		}
	}
	if err := windowsRequireOrdinaryDirectory(layout.LibraryRoot); err != nil {
		return err
	}
	entries, err := os.ReadDir(layout.LibraryRoot)
	if err != nil {
		return fmt.Errorf("read library root for per-operation Sync journals: %w", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".sync-intent-op-") || strings.HasPrefix(entry.Name(), ".sync-intent-retired-") || strings.HasPrefix(entry.Name(), ".mkp-") {
			return fmt.Errorf("orphaned Sync or purge recovery input remains: %q", filepath.Join(layout.LibraryRoot, entry.Name()))
		}
	}
	if completedSync {
		if err := windowsRequireRegularFile(paths.SyncIntent); err != nil {
			return fmt.Errorf("completed Sync journal is not an owned regular file: %w", err)
		}
		journalData, err := os.ReadFile(paths.SyncIntent)
		if err != nil {
			return fmt.Errorf("read retained Sync completion journal: %w", err)
		}
		var journal struct {
			Records []struct {
				Completed bool `toml:"completed"`
			} `toml:"records"`
		}
		if _, err := toml.Decode(string(journalData), &journal); err != nil {
			return fmt.Errorf("decode retained Sync completion journal: %w", err)
		}
		completed := false
		for _, record := range journal.Records {
			completed = completed || record.Completed
		}
		if !completed {
			return fmt.Errorf("retained Sync journal has no completion record")
		}
		if err := deployment.CheckNoPendingSync(layout); err != nil {
			return fmt.Errorf("completed Sync journal is unauthenticated or still pending: %w", err)
		}
	} else {
		if err := windowsRequireNoReparseThrough(paths.SyncIntent); err != nil {
			return fmt.Errorf("Sync journal path: %w", err)
		}
		if _, err := os.Lstat(paths.SyncIntent); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("Sync intent %q must be absent before startup: %v", paths.SyncIntent, err)
		}
	}
	if err := windowsRequireOrdinaryDirectory(paths.Mods); err != nil {
		return fmt.Errorf("mods root before reading or installing: %w", err)
	}
	if err := windowsRequireNoReparseTree(paths.Mods); err != nil {
		return fmt.Errorf("mods tree before reading or installing: %w", err)
	}
	mods, err := os.ReadDir(paths.Mods)
	if err != nil {
		return fmt.Errorf("read mod root: %w", err)
	}
	for _, mod := range mods {
		if strings.HasPrefix(mod.Name(), ".modkeeper-tmp-") {
			return fmt.Errorf("mod recovery temporary remains: %q", filepath.Join(paths.Mods, mod.Name()))
		}
		if mod.Type()&os.ModeSymlink != 0 || !mod.IsDir() {
			return fmt.Errorf("unexpected non-directory mod root entry %q (%v)", mod.Name(), mod.Type())
		}
	}
	return nil
}

// windowsPreflightOwnedLibrary is the test's fail-closed gate immediately
// before active-library NewAppAt/Start and before operations on that library.
func windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot string, layout deployment.Layout, completedSync bool) error {
	if err := windowsAssertOwnedLibraryRoots(root, nonce, configPath, gameRoot, libraryRoot); err != nil {
		return err
	}
	for _, directory := range []string{libraryRoot, filepath.Join(libraryRoot, "mods"), filepath.Join(libraryRoot, "staging"), filepath.Join(libraryRoot, "backups")} {
		if err := windowsRequireOrdinaryDirectory(directory); err != nil {
			return err
		}
	}
	manifestPath := filepath.Join(libraryRoot, "manifest.toml")
	cachePath := filepath.Join(libraryRoot, "cache.toml")
	if err := windowsRequireRegularFile(manifestPath); err != nil {
		return fmt.Errorf("library manifest: %w", err)
	}
	if err := windowsRequireRegularFile(cachePath); err != nil {
		return fmt.Errorf("library cache: %w", err)
	}
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("read validated library manifest: %w", err)
	}
	if err := windowsValidateManifestGameRoot(libraryRoot, gameRoot, manifest); err != nil {
		return err
	}
	if err := windowsRequireNoReparseTree(gameRoot); err != nil {
		return fmt.Errorf("game/library tree before backend use: %w", err)
	}
	if completedSync {
		if err := windowsAssertCompletedSyncRecoveryState(layout); err != nil {
			return err
		}
		return windowsAssertDeploymentStateOwned(layout)
	}
	if err := windowsAssertEmptyRecoveryInputs(layout); err != nil {
		return err
	}
	return windowsAssertNoDeploymentState(layout)
}

func windowsValidateManifestGameRoot(libraryRoot, expectedGameRoot string, data []byte) error {
	var manifest struct {
		GameRoot string `toml:"gameRoot"`
	}
	if _, err := toml.Decode(string(data), &manifest); err != nil {
		return fmt.Errorf("decode owned library manifest before startup: %w", err)
	}
	if manifest.GameRoot == "" {
		return fmt.Errorf("library manifest has an empty game root")
	}
	resolved := manifest.GameRoot
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(libraryRoot, resolved)
	}
	if !windowsSamePath(resolved, expectedGameRoot) {
		return fmt.Errorf("library manifest resolves game root %q outside exact owned root %q", filepath.Clean(resolved), filepath.Clean(expectedGameRoot))
	}
	return nil
}

func windowsAssertRejectsEscapingOwnedManifest(t *testing.T, root, nonce, libraryRoot, gameRoot string, layout deployment.Layout, manifestBytes []byte) {
	t.Helper()
	configPath := filepath.Join(root, "config", "Modkeeper", "config.toml")
	if err := windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot, layout, false); err != nil {
		t.Fatalf("original owned library fails the preflight before manifest mutation: %v", err)
	}
	guardRoot, err := os.MkdirTemp(filepath.Dir(root), "modkeeper-windows-link-guard-")
	if err != nil {
		t.Fatalf("create separately owned escape-guard root: %v", err)
	}
	if err := windowsRequireOrdinaryDirectory(guardRoot); err != nil {
		t.Fatalf("separate escape-guard root is not an ordinary owned directory: %v", err)
	}
	guardNonce := "guard-" + nonce
	guardMarker := filepath.Join(guardRoot, ".windows-link-proof-nonce")
	guardSentinel := filepath.Join(guardRoot, "sentinel.txt")
	defer func() {
		if err := windowsRequireOwnedRoot(guardRoot, guardNonce, true); err != nil {
			t.Errorf("refuse guard cleanup because ownership proof failed: %v", err)
			return
		}
		if err := windowsAssertGuardSentinel(guardSentinel); err != nil {
			t.Errorf("preserve guard root because sentinel changed: %v", err)
			return
		}
		if err := os.RemoveAll(guardRoot); err != nil {
			t.Errorf("remove only separately owned escape-guard root: %v", err)
		}
	}()
	if err := windowsRequireFreshOwnedPath(guardRoot, guardMarker); err != nil {
		t.Fatalf("guard nonce path: %v", err)
	}
	if err := windowsRequireFreshOwnedPath(guardRoot, guardSentinel); err != nil {
		t.Fatalf("guard sentinel path: %v", err)
	}
	if err := os.WriteFile(guardMarker, []byte(guardNonce), 0600); err != nil {
		t.Fatalf("write guard ownership marker: %v", err)
	}
	if err := os.WriteFile(guardSentinel, []byte("separate owned escape sentinel"), 0600); err != nil {
		t.Fatalf("write guard sentinel: %v", err)
	}
	if err := windowsRequireRegularFile(guardMarker); err != nil {
		t.Fatalf("validate guard marker: %v", err)
	}
	manifest := make(map[string]any)
	if _, err := toml.Decode(string(manifestBytes), &manifest); err != nil {
		t.Fatalf("decode original owned manifest for adversarial fixture: %v", err)
	}
	manifest["gameRoot"] = filepath.Join(guardRoot, "must-not-be-opened")
	maliciousBytes, err := toml.Marshal(manifest)
	if err != nil {
		t.Fatalf("encode escaping owned manifest: %v", err)
	}
	manifestPath := filepath.Join(libraryRoot, "manifest.toml")
	if err := windowsRequireRegularFile(manifestPath); err != nil {
		t.Fatalf("manifest must be owned regular file before adversarial write: %v", err)
	}
	restored := false
	defer func() {
		if restored {
			return
		}
		if err := windowsRequireRegularFile(manifestPath); err != nil {
			t.Errorf("refuse manifest restore because owned path changed type: %v", err)
			return
		}
		if err := os.WriteFile(manifestPath, manifestBytes, 0600); err != nil {
			t.Errorf("restore exact original owned manifest after escape test: %v", err)
		}
	}()
	if err := os.WriteFile(manifestPath, maliciousBytes, 0600); err != nil {
		t.Fatalf("write escaping gameRoot into owned manifest: %v", err)
	}
	err = windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot, layout, false)
	if err == nil {
		t.Fatal("startup preflight accepted an owned manifest whose resolved game root escapes the fixture")
	}
	if !strings.Contains(err.Error(), "resolves game root") {
		t.Fatalf("escaping manifest failed for an unrelated reason instead of the owned-root comparison: %v", err)
	}
	if err := windowsAssertGuardSentinel(guardSentinel); err != nil {
		t.Fatalf("escape preflight touched separately owned sentinel: %v", err)
	}
	if err := windowsRequireOrdinaryDirectory(guardRoot); err != nil {
		t.Fatalf("escape preflight changed the separately owned guard root: %v", err)
	}
	if err := os.WriteFile(manifestPath, manifestBytes, 0600); err != nil {
		t.Fatalf("restore original manifest before normal backend journey: %v", err)
	}
	restored = true
	if err := windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot, layout, false); err != nil {
		t.Fatalf("restored fixture fails the exact startup preflight: %v", err)
	}
	if err := windowsAssertGuardSentinel(guardSentinel); err != nil {
		t.Fatalf("normal preflight changed separately owned sentinel: %v", err)
	}
}

func windowsAssertGuardSentinel(path string) error {
	if err := windowsRequireRegularFile(path); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if string(data) != "separate owned escape sentinel" {
		return fmt.Errorf("separate owned sentinel bytes changed to %q", data)
	}
	return nil
}

func windowsAssertEmptyJunctionRejected(t *testing.T, root, nonce string, layout deployment.Layout) {
	t.Helper()
	mods := layout.Paths().Mods
	savedMods := filepath.Join(layout.LibraryRoot, "mods-before-junction-proof")
	target := filepath.Join(root, "empty junction target")
	for _, path := range []string{savedMods, target} {
		if err := windowsRequireFreshOwnedPath(root, path); err != nil {
			t.Fatalf("junction regression fixture path %q: %v", path, err)
		}
	}
	if err := windowsRequireOrdinaryDirectory(mods); err != nil {
		t.Fatalf("refuse junction regression because mods root is not an ordinary owned directory: %v", err)
	}
	if err := windowsAssertEmptyRecoveryInputs(layout); err != nil {
		t.Fatalf("refuse junction regression because recovery state is not empty: %v", err)
	}
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatalf("create empty owned junction target: %v", err)
	}
	if err := os.Rename(mods, savedMods); err != nil {
		t.Fatalf("temporarily move owned empty mods directory for junction regression: %v", err)
	}
	moved := true
	restore := func() error {
		if !moved {
			return nil
		}
		if _, err := os.Lstat(mods); err == nil {
			attributes, tag, attrErr := windowsAttributes(mods)
			if attrErr != nil {
				return fmt.Errorf("inspect mods path before restoring owned directory: %w", attrErr)
			}
			if attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 || tag != windows.IO_REPARSE_TAG_MOUNT_POINT {
				return fmt.Errorf("refuse to replace unexpected mods path (attributes=%#x tag=%#x)", attributes, tag)
			}
			targetPath, readErr := os.Readlink(mods)
			if readErr != nil {
				return fmt.Errorf("read junction target without traversing it: %w", readErr)
			}
			if !windowsSamePath(targetPath, target) {
				return fmt.Errorf("refuse to remove junction to unexpected target %q", targetPath)
			}
			if err := os.Remove(mods); err != nil {
				return fmt.Errorf("remove only the verified owned test junction: %w", err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect mods path before restoring owned directory: %w", err)
		}
		if err := os.Rename(savedMods, mods); err != nil {
			return fmt.Errorf("restore original owned mods directory: %w", err)
		}
		moved = false
		return nil
	}
	defer func() {
		if err := restore(); err != nil {
			t.Errorf("restore mods path after junction regression: %v", err)
		}
	}()
	if err := windowsRequireOwnedRoot(root, nonce, true); err != nil {
		t.Fatalf("revalidate fixture root before writing junction command: %v", err)
	}
	const scriptName = "create-owned-junction.cmd"
	scriptPath := filepath.Join(root, scriptName)
	if err := windowsRequireFreshOwnedPath(root, scriptPath); err != nil {
		t.Fatalf("junction command script path: %v", err)
	}
	const script = "@echo off\r\nsetlocal DisableDelayedExpansion\r\nmklink /J \"%MODKEEPER_JUNCTION_PATH%\" \"%MODKEEPER_JUNCTION_TARGET%\"\r\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0600); err != nil {
		t.Fatalf("write owned junction command script: %v", err)
	}
	if err := windowsRequireRegularFile(scriptPath); err != nil {
		t.Fatalf("validate owned junction command script: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Keep path quoting in a batch file. Go's Windows argument quoting is not
	// cmd.exe's /c quoting, so embedding quoted, space-containing paths in the
	// /c command string can make mklink receive malformed path arguments.
	command := exec.CommandContext(ctx, "cmd.exe", "/d", "/c", scriptName)
	command.Dir = root
	command.Env = windowsLinkHelperEnvironment(os.Environ(), map[string]string{
		"MODKEEPER_JUNCTION_PATH": mods, "MODKEEPER_JUNCTION_TARGET": target,
	})
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded empty-junction creator timed out: %v: %s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("mklink /J must work for this native Windows safety proof: %v: %s", err, output)
	}
	if err := windowsRequireRegularFile(scriptPath); err != nil {
		t.Fatalf("junction command script changed type after execution: %v", err)
	}
	if err := os.Remove(scriptPath); err != nil {
		t.Fatalf("remove only owned junction command script: %v", err)
	}
	attributes, tag, err := windowsAttributes(mods)
	if err != nil || attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 || tag != windows.IO_REPARSE_TAG_MOUNT_POINT {
		t.Fatalf("fixture is not an actual empty junction: attributes=%#x tag=%#x err=%v", attributes, tag, err)
	}
	if err := windowsAssertEmptyRecoveryInputs(layout); err == nil {
		t.Fatal("empty mods-root junction passed preflight before ReadDir")
	}
	entries, err := os.ReadDir(target)
	if err != nil || len(entries) != 0 {
		t.Fatalf("preflight followed or modified empty junction target: entries=%v err=%v", entries, err)
	}
	if err := restore(); err != nil {
		t.Fatalf("restore original mods directory after junction regression: %v", err)
	}
	if err := os.Remove(target); err != nil {
		t.Fatalf("remove only empty owned junction target: %v", err)
	}
	if err := windowsAssertEmptyRecoveryInputs(layout); err != nil {
		t.Fatalf("restored library fails recovery preflight: %v", err)
	}
}

func windowsRequireOrdinaryDirectory(path string) error {
	if err := windowsRequireNoReparseThrough(path); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("expected an ordinary directory at %q, found %v", path, info.Mode())
	}
	return nil
}

func windowsRequireRegularFile(path string) error {
	if err := windowsRequireNoReparseThrough(path); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("expected an ordinary file at %q, found %v", path, info.Mode())
	}
	return nil
}

func windowsRequireNoReparseTree(root string) error {
	if err := windowsRequireOrdinaryDirectory(root); err != nil {
		return err
	}
	var walk func(string) error
	walk = func(directory string) error {
		entries, err := os.ReadDir(directory)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			path := filepath.Join(directory, entry.Name())
			attributes, tag, err := windowsAttributes(path)
			if err != nil {
				return fmt.Errorf("inspect fixture tree entry %q: %w", path, err)
			}
			if attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
				return fmt.Errorf("fixture tree contains reparse point %q (tag %#x)", path, tag)
			}
			if attributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
				if err := walk(path); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return walk(root)
}

func windowsAssertDeploymentStateOwned(layout deployment.Layout) error {
	if err := windowsRequireRegularFile(layout.Paths().Deployment); err != nil {
		return fmt.Errorf("deployment state is not an owned regular file: %w", err)
	}
	return nil
}
