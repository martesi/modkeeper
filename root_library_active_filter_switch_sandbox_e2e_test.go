//go:build e2e && !server

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/martes/modkeeper/uiapp/testkit"
)

func libraryActiveFilterEnvironmentPaths(root string) map[string]string {
	return map[string]string{
		"home": filepath.Join(root, "home"), "config home": filepath.Join(root, "config"),
		"data home": filepath.Join(root, "data"), "cache home": filepath.Join(root, "cache"),
		"state home": filepath.Join(root, "state"), "runtime directory": filepath.Join(root, "runtime"),
		"temporary directory": filepath.Join(root, "tmp"),
	}
}

func libraryActiveFilterEnvironment(root string) map[string]string {
	paths := libraryActiveFilterEnvironmentPaths(root)
	return map[string]string{
		"HOME": paths["home"], "USERPROFILE": paths["home"],
		"XDG_CONFIG_HOME": paths["config home"], "XDG_DATA_HOME": paths["data home"],
		"XDG_CACHE_HOME": paths["cache home"], "XDG_STATE_HOME": paths["state home"],
		"XDG_RUNTIME_DIR": paths["runtime directory"],
		"TMPDIR":          paths["temporary directory"], "TMP": paths["temporary directory"],
		"TEMP": paths["temporary directory"],
	}
}

func libraryActiveFilterPredictedFixturePaths(fixtureRoot string) map[string]string {
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	paths := map[string]string{
		"fixture root": fixtureRoot, "game root": gameRoot,
		"deployment root": deploymentRoot, "deployment mods": filepath.Join(deploymentRoot, "mods"),
		"deployment staging": filepath.Join(deploymentRoot, "staging"), "deployment backups": filepath.Join(deploymentRoot, "backups"),
		"server destination": filepath.Join(gameRoot, "SPT", "user", "mods"),
		"client destination": filepath.Join(gameRoot, "BepInEx", "plugins"),
		"game config":        filepath.Join(gameRoot, "BepInEx", "config"),
		"server executable":  filepath.Join(gameRoot, "SPT", "SPT.Server.exe"),
		"server registry":    filepath.Join(gameRoot, "SPT", "user", "sptRegistry", "registry.json"),
		"client executable":  filepath.Join(gameRoot, "EscapeFromTarkov.exe"),
		"application config": filepath.Join(fixtureRoot, "config", "config.toml"),
		"library root":       libraryRoot, "library mods": filepath.Join(libraryRoot, "mods"),
		"library staging": filepath.Join(libraryRoot, "staging"), "library backups": filepath.Join(libraryRoot, "backups"),
		"library manifest": filepath.Join(libraryRoot, "manifest.toml"), "library cache": filepath.Join(libraryRoot, "cache.toml"),
		"deployment state": filepath.Join(libraryRoot, "deployment-v2.toml"), "sync intent": filepath.Join(libraryRoot, "sync-intent.toml"),
	}
	for label, path := range libraryActiveFilterArchivePaths(fixtureRoot) {
		paths[label] = path
	}
	return paths
}

func preflightLibraryActiveFilterToggleParent(root string) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("validate canonical private parent root: %w", err)
	}
	fixtureRoot := filepath.Join(root, "fixture")
	paths := libraryActiveFilterPredictedFixturePaths(fixtureRoot)
	paths["task state"] = filepath.Join(root, "task-state")
	paths["nonce marker"] = filepath.Join(root, libraryActiveFilterMarker)
	paths["parent sentinel"] = filepath.Join(root, "parent-sentinel.txt")
	paths["child result"] = filepath.Join(root, libraryActiveFilterResultFile)
	for label, path := range libraryActiveFilterEnvironmentPaths(root) {
		paths[label] = path
	}
	for label, path := range paths {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s containment and symlink preflight: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s must be absent before parent writes: %w", label, err)
		}
	}
	return nil
}

func createLibraryActiveFilterEnvironment(root string) error {
	for label, path := range libraryActiveFilterEnvironmentPaths(root) {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s containment before directory creation: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s must be fresh before directory creation: %w", label, err)
		}
		if err := os.Mkdir(path, 0700); err != nil {
			return fmt.Errorf("create private %s %q: %w", label, path, err)
		}
	}
	return validateLibraryActiveFilterEnvironment(root)
}

func validateLibraryActiveFilterEnvironment(root string) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("validate private parent-owned root: %w", err)
	}
	for label, path := range libraryActiveFilterEnvironmentPaths(root) {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s containment and symlink preflight: %w", label, err)
		}
		if err := validateRegistryMissingParentPathAncestry(path, false); err != nil {
			return fmt.Errorf("%s ancestry: %w", label, err)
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

func validateLibraryActiveFilterEnvironmentVariables(root string) error {
	for key, want := range libraryActiveFilterEnvironment(root) {
		if got := os.Getenv(key); got != want {
			return fmt.Errorf("isolated child %s=%q; want %q", key, got, want)
		}
	}
	return nil
}

func validateLibraryActiveFilterToggleChildRoot(root, nonce string) error {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return fmt.Errorf("single-toggle child root must be absolute and clean, got %q", root)
	}
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("single-toggle child root must be canonical and private: %w", err)
	}
	workingDirectory, err := os.Getwd()
	if err != nil || workingDirectory != root {
		return fmt.Errorf("single-toggle child working directory=%q, want %q: %v", workingDirectory, root, err)
	}
	markerPath := filepath.Join(root, libraryActiveFilterMarker)
	if err := requireHiddenSelectionPathWithin(root, markerPath); err != nil {
		return fmt.Errorf("parent-owned nonce marker containment: %w", err)
	}
	markerInfo, err := os.Lstat(markerPath)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 || markerInfo.Mode().Perm() != 0600 {
		return fmt.Errorf("nonce marker must be a regular mode-0600 file at %q: info=%v err=%v", markerPath, markerInfo, err)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || nonce == "" || string(marker) != nonce {
		return fmt.Errorf("child nonce does not match parent-owned marker at %q: %v", markerPath, err)
	}
	sentinelPath := filepath.Join(root, "parent-sentinel.txt")
	if err := requireHiddenSelectionPathWithin(root, sentinelPath); err != nil {
		return fmt.Errorf("parent sentinel containment: %w", err)
	}
	sentinelInfo, err := os.Lstat(sentinelPath)
	if err != nil || !sentinelInfo.Mode().IsRegular() || sentinelInfo.Mode()&os.ModeSymlink != 0 || sentinelInfo.Mode().Perm() != 0600 {
		return fmt.Errorf("parent sentinel must be a regular mode-0600 file: info=%v err=%v", sentinelInfo, err)
	}
	sentinel, err := os.ReadFile(sentinelPath)
	if err != nil || string(sentinel) != libraryActiveFilterSentinel+":"+nonce {
		return fmt.Errorf("parent sentinel bytes do not match unchanged nonce-bound value: %v", err)
	}
	resultPath := filepath.Join(root, libraryActiveFilterResultFile)
	if err := requireHiddenSelectionPathWithin(root, resultPath); err != nil {
		return fmt.Errorf("child result path containment: %w", err)
	}
	if err := requireFreshHiddenSelectionRoot(resultPath); err != nil {
		return fmt.Errorf("child result must be absent before the journey: %w", err)
	}
	if err := validateLibraryActiveFilterEnvironmentVariables(root); err != nil {
		return err
	}
	return validateLibraryActiveFilterEnvironment(root)
}

func writeLibraryActiveFilterPrivateFile(path string, contents []byte) error {
	if err := requireHiddenSelectionPathWithin(filepath.Dir(path), path); err != nil {
		return fmt.Errorf("private file path containment: %w", err)
	}
	if err := requireFreshHiddenSelectionRoot(path); err != nil {
		return fmt.Errorf("private file path must be fresh: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return err
	}
	_, writeErr := file.Write(contents)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return nil
}

func preflightLibraryActiveFilterFixture(parentRoot, fixtureRoot string) error {
	if err := requireHiddenSelectionPathWithin(parentRoot, fixtureRoot); err != nil {
		return err
	}
	if err := requireFreshHiddenSelectionRoot(fixtureRoot); err != nil {
		return err
	}
	return validateHiddenSelectionPaths(fixtureRoot, libraryActiveFilterPredictedFixturePaths(fixtureRoot))
}

func validateLibraryActiveFilterArchivePaths(fixtureRoot string) error {
	paths := libraryActiveFilterArchivePaths(fixtureRoot)
	if err := validateHiddenSelectionPaths(fixtureRoot, paths); err != nil {
		return err
	}
	for label, path := range paths {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s must be a regular non-symlink archive path at %q: info=%v err=%v", label, path, info, err)
		}
	}
	return nil
}

func validateLibraryActiveFilterActualPaths(fixtureRoot string, fixture *testkit.Fixture, libraryRoot string, modIDs ...string) error {
	paths := map[string]string{
		"fixture root":       fixtureRoot,
		"game root":          fixture.Env.GameRoot,
		"deployment root":    fixture.Env.LibraryRoot,
		"deployment mods":    fixture.Env.ModsDir,
		"deployment staging": fixture.Env.StagingDir,
		"deployment backups": filepath.Join(fixture.Env.LibraryRoot, "backups"),
		"server destination": fixture.Env.ServerMods,
		"client destination": fixture.Env.ClientPlugins,
		"library root":       libraryRoot,
		"library mods":       filepath.Join(libraryRoot, "mods"),
		"library staging":    filepath.Join(libraryRoot, "staging"),
		"library backups":    filepath.Join(libraryRoot, "backups"),
		"library manifest":   filepath.Join(libraryRoot, "manifest.toml"),
		"library cache":      filepath.Join(libraryRoot, "cache.toml"),
		"deployment state":   filepath.Join(libraryRoot, "deployment-v2.toml"),
		"sync intent":        filepath.Join(libraryRoot, "sync-intent.toml"),
		"application config": fixture.ConfigPath,
	}
	for label, path := range libraryActiveFilterArchivePaths(fixtureRoot) {
		paths[label] = path
	}
	if len(modIDs) != 0 && len(modIDs) != 2 {
		return fmt.Errorf("expected zero or two installed mod IDs, got %d", len(modIDs))
	}
	for index, id := range modIDs {
		if !libraryActiveFilterSafeID(id) {
			return fmt.Errorf("installed mod ID %q is not a safe path component", id)
		}
		name := libraryActiveFilterAlphaName
		if index == 1 {
			name = libraryActiveFilterBetaName
		}
		paths["payload "+name] = filepath.Join(libraryRoot, "mods", id, "SPT", "user", "mods", name, "payload.txt")
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, paths); err != nil {
		return err
	}
	return validateLibraryActiveFilterArchivePaths(fixtureRoot)
}

func libraryActiveFilterSafeID(id string) bool {
	return id != "" && id != "." && id != ".." && filepath.Clean(id) == id && filepath.Base(id) == id && !strings.ContainsAny(id, `/\\:`)
}

func assertLibraryActiveFilterSentinel(t testing.TB, root, nonce string) {
	t.Helper()
	path := filepath.Join(root, "parent-sentinel.txt")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		t.Errorf("parent sentinel is not a regular mode-0600 file after child exit: info=%v err=%v", info, err)
		return
	}
	contents, err := os.ReadFile(path)
	want := libraryActiveFilterSentinel + ":" + nonce
	if err != nil || string(contents) != want {
		t.Errorf("parent sentinel bytes after child exit=%q err=%v; want unchanged %q", contents, err, want)
	}
}
