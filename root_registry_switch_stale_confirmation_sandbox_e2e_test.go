//go:build e2e && !server

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/testenv"
)

const (
	registrySwitchStaleRootEnv        = "MODKEEPER_E2E_REGISTRY_SWITCH_STALE_ROOT"
	registrySwitchStaleNonceEnv       = "MODKEEPER_E2E_REGISTRY_SWITCH_STALE_NONCE"
	registrySwitchStaleMarker         = ".registry-switch-stale-sandbox"
	registrySwitchStaleResultFile     = "registry-switch-stale-result.json"
	registrySwitchStaleSentinel       = "parent-owned Registry switch stale-confirmation sentinel"
	registrySwitchStaleQuery          = "modkeeper stale addon confirmation 1941"
	registrySwitchStaleSPT            = "4.0.11"
	registrySwitchStaleAlphaName      = "Alpha"
	registrySwitchStaleBetaName       = "Beta"
	registrySwitchStaleAddonID        = uint32(1941)
	registrySwitchStaleAddonGUID      = "registry-switch-stale-addon-guid"
	registrySwitchStaleAddonName      = "Registry Switch Standalone Add-on"
	registrySwitchStaleAddonDetail    = "Local standalone add-on for stale Registry confirmation after a library switch"
	registrySwitchStaleVersionID      = uint32(194101)
	registrySwitchStaleVersion        = "9.1.0"
	registrySwitchStaleConstraint     = ">=9.0.0"
	registrySwitchStaleWarning        = "This version may not support your SPT version. Install anyway?"
	registrySwitchStaleChildLimit     = 90 * time.Second
	registrySwitchStaleOperation      = "activate"
	registrySwitchStaleEnvironmentTag = "MODKEEPER_E2E_"
)

func registrySwitchStaleOwnedPaths(root string) map[string]string {
	fixtureRoot := filepath.Join(root, "fixture")
	paths := registrySwitchStaleFixturePaths(fixtureRoot,
		filepath.Join(fixtureRoot, "game"), filepath.Join(fixtureRoot, "game-beta"),
		filepath.Join(fixtureRoot, "config", "config.toml"),
		filepath.Join(fixtureRoot, "libraries", "alpha"), filepath.Join(fixtureRoot, "libraries", "beta"))
	paths["task state"] = filepath.Join(root, "task-state")
	paths["nonce marker"] = filepath.Join(root, registrySwitchStaleMarker)
	paths["parent sentinel"] = filepath.Join(root, "parent-sentinel.txt")
	paths["child result"] = filepath.Join(root, registrySwitchStaleResultFile)
	for label, path := range registrySwitchStaleEnvironmentPaths(root) {
		paths[label] = path
	}
	return paths
}

func registrySwitchStaleEnvironmentPaths(root string) map[string]string {
	return map[string]string{
		"home": filepath.Join(root, "home"), "config home": filepath.Join(root, "config-home"),
		"data home": filepath.Join(root, "data"), "cache home": filepath.Join(root, "cache"),
		"state home": filepath.Join(root, "state"), "runtime directory": filepath.Join(root, "runtime"),
		"temporary directory": filepath.Join(root, "tmp"),
	}
}

func registrySwitchStaleEnvironment(root string) []string {
	return []string{
		"HOME=" + filepath.Join(root, "home"), "USERPROFILE=" + filepath.Join(root, "home"),
		"XDG_CONFIG_HOME=" + filepath.Join(root, "config-home"), "XDG_DATA_HOME=" + filepath.Join(root, "data"),
		"XDG_CACHE_HOME=" + filepath.Join(root, "cache"), "XDG_STATE_HOME=" + filepath.Join(root, "state"),
		"XDG_RUNTIME_DIR=" + filepath.Join(root, "runtime"), "TMPDIR=" + filepath.Join(root, "tmp"),
		"TMP=" + filepath.Join(root, "tmp"), "TEMP=" + filepath.Join(root, "tmp"),
	}
}

func registrySwitchStaleIsolatedEnvironmentKey(key string) bool {
	switch key {
	case "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "TMPDIR", "TMP", "TEMP":
		return true
	default:
		return false
	}
}

func preflightRegistrySwitchStaleParent(root string) error {
	// The private fixture assumes no concurrent untrusted writer between preflight and use.
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("canonical private root validation: %w", err)
	}
	for label, path := range registrySwitchStaleOwnedPaths(root) {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s containment: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s must be fresh before setup: %w", label, err)
		}
	}
	return nil
}

func createRegistrySwitchStaleEnvironment(root string) error {
	for _, path := range registrySwitchStaleEnvironmentPaths(root) {
		if err := os.Mkdir(path, 0700); err != nil {
			return err
		}
		if err := os.Chmod(path, 0700); err != nil {
			return err
		}
	}
	return nil
}

func validateRegistrySwitchStaleSandbox(root, nonce string) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("canonical child root validation: %w", err)
	}
	workingDirectory, err := os.Getwd()
	if err != nil || workingDirectory != root {
		return fmt.Errorf("child working directory=%q; want private root %q: %v", workingDirectory, root, err)
	}
	markerPath := filepath.Join(root, registrySwitchStaleMarker)
	markerInfo, err := os.Lstat(markerPath)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 || markerInfo.Mode().Perm() != 0600 {
		return fmt.Errorf("parent nonce marker must be a regular mode-0600 file at %q: %v", markerPath, err)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || nonce == "" || string(marker) != nonce {
		return fmt.Errorf("child nonce does not match parent marker at %q: %v", markerPath, err)
	}
	for _, entry := range registrySwitchStaleEnvironment(root) {
		key, expected, ok := strings.Cut(entry, "=")
		if !ok || os.Getenv(key) != expected {
			return fmt.Errorf("child %s=%q; want isolated path %q", key, os.Getenv(key), expected)
		}
	}
	for label, path := range registrySwitchStaleEnvironmentPaths(root) {
		info, statErr := os.Lstat(path)
		if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
			return fmt.Errorf("%s must be an isolated real mode-0700 directory at %q: %v", label, path, statErr)
		}
	}
	for label, path := range map[string]string{
		"task state":   filepath.Join(root, "task-state"),
		"child result": filepath.Join(root, registrySwitchStaleResultFile),
	} {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s containment: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s must be fresh before the journey: %w", label, err)
		}
	}
	if err := registrySwitchStaleAssertSentinel(root); err != nil {
		return fmt.Errorf("parent sentinel before child writes: %w", err)
	}
	for label, path := range registrySwitchStaleFixturePaths(filepath.Join(root, "fixture"),
		filepath.Join(root, "fixture", "game"), filepath.Join(root, "fixture", "game-beta"),
		filepath.Join(root, "fixture", "config", "config.toml"),
		filepath.Join(root, "fixture", "libraries", "alpha"), filepath.Join(root, "fixture", "libraries", "beta")) {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("predicted %s containment: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("predicted %s must be fresh before backend startup: %w", label, err)
		}
	}
	return nil
}

func registrySwitchStaleFixturePaths(fixtureRoot, alphaGameRoot, betaGameRoot, configPath, alphaLibraryRoot, betaLibraryRoot string) map[string]string {
	paths := map[string]string{
		"fixture root": fixtureRoot, "application config": configPath,
		"unused Alpha archive": filepath.Join(fixtureRoot, "registry-switch-alpha.zip"),
		"unused Beta archive":  filepath.Join(fixtureRoot, "registry-switch-beta.zip"),
	}
	addRegistrySwitchStaleGamePaths(paths, "Alpha", alphaGameRoot)
	addRegistrySwitchStaleGamePaths(paths, "Beta", betaGameRoot)
	addRegistrySwitchStaleLibraryPaths(paths, "Alpha", alphaLibraryRoot)
	addRegistrySwitchStaleLibraryPaths(paths, "Beta", betaLibraryRoot)
	return paths
}

func addRegistrySwitchStaleGamePaths(paths map[string]string, label, gameRoot string) {
	install := filepath.Join(gameRoot, ".mod_keeper")
	paths[label+" game root"] = gameRoot
	paths[label+" game install"] = install
	paths[label+" deployment mods"] = filepath.Join(install, "mods")
	paths[label+" deployment staging"] = filepath.Join(install, "staging")
	paths[label+" deployment backups"] = filepath.Join(install, "backups")
	paths[label+" server destination"] = filepath.Join(gameRoot, "SPT", "user", "mods")
	paths[label+" client destination"] = filepath.Join(gameRoot, "BepInEx", "plugins")
	paths[label+" game config"] = filepath.Join(gameRoot, "BepInEx", "config")
	paths[label+" server executable"] = filepath.Join(gameRoot, "SPT", "SPT.Server.exe")
	paths[label+" server registry"] = filepath.Join(gameRoot, "SPT", "user", "sptRegistry", "registry.json")
	paths[label+" client executable"] = filepath.Join(gameRoot, "EscapeFromTarkov.exe")
}

func addRegistrySwitchStaleLibraryPaths(paths map[string]string, label, root string) {
	paths[label+" library root"] = root
	paths[label+" library mods"] = filepath.Join(root, "mods")
	paths[label+" library staging"] = filepath.Join(root, "staging")
	paths[label+" library backups"] = filepath.Join(root, "backups")
	paths[label+" library manifest"] = filepath.Join(root, "manifest.toml")
	paths[label+" library cache"] = filepath.Join(root, "cache.toml")
	paths[label+" deployment state"] = filepath.Join(root, "deployment-v2.toml")
	paths[label+" sync intent"] = filepath.Join(root, "sync-intent.toml")
}

type registrySwitchStalePathSet struct {
	fixtureRoot  string
	paths        map[string]string
	libraryRoots map[string]string
	recovery     []string
}

func registrySwitchStaleActivationPaths(fixtureRoot, alphaGameRoot, betaGameRoot, configPath, alphaRoot, betaRoot, alphaID, betaID string) registrySwitchStalePathSet {
	return registrySwitchStalePathSet{
		fixtureRoot:  fixtureRoot,
		paths:        registrySwitchStaleFixturePaths(fixtureRoot, alphaGameRoot, betaGameRoot, configPath, alphaRoot, betaRoot),
		libraryRoots: map[string]string{alphaID: alphaRoot, betaID: betaRoot},
		recovery: []string{
			filepath.Join(alphaGameRoot, ".mod_keeper"), filepath.Join(betaGameRoot, ".mod_keeper"), alphaRoot, betaRoot,
		},
	}
}

func validateRegistrySwitchStaleActivationTarget(paths registrySwitchStalePathSet, libraryID string) error {
	if paths.fixtureRoot == "" || len(paths.paths) == 0 || paths.libraryRoots[libraryID] == "" {
		return fmt.Errorf("activation path set is incomplete for library %q", libraryID)
	}
	if err := validateHiddenSelectionPaths(paths.fixtureRoot, paths.paths); err != nil {
		return err
	}
	for _, root := range paths.recovery {
		if err := activationSelectionRecoveryClean(root); err != nil {
			return fmt.Errorf("pre-activation recovery paths at %q: %w", root, err)
		}
	}
	return nil
}

func createRegistrySwitchStaleBetaGame(t testing.TB, fixtureRoot, gameRoot string) {
	t.Helper()
	gamePaths := map[string]string{}
	addRegistrySwitchStaleGamePaths(gamePaths, "Beta", gameRoot)
	for label, path := range gamePaths {
		if err := requireHiddenSelectionPathWithin(fixtureRoot, path); err != nil {
			t.Fatalf("predicted Beta %s containment before writes: %v", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			t.Fatalf("predicted Beta %s must be fresh before writes: %v", label, err)
		}
	}
	for _, directory := range []string{
		filepath.Join(gameRoot, ".mod_keeper", "mods"), filepath.Join(gameRoot, ".mod_keeper", "staging"), filepath.Join(gameRoot, ".mod_keeper", "backups"),
		filepath.Join(gameRoot, "SPT", "user", "mods"), filepath.Join(gameRoot, "BepInEx", "plugins"), filepath.Join(gameRoot, "BepInEx", "config"),
	} {
		if err := os.MkdirAll(directory, 0700); err != nil {
			t.Fatalf("create private Beta fixture directory %q: %v", directory, err)
		}
	}
	testenv.WriteTree(t, gameRoot, map[string]string{
		filepath.Join("SPT", "SPT.Server.exe"):                       "dummy",
		filepath.Join("SPT", "user", "sptRegistry", "registry.json"): `{"SPT_Version":"SPT 4.0.11 - 278e72"}`,
		"EscapeFromTarkov.exe":                                       "dummy",
	})
}

func registrySwitchStaleAssertSentinel(root string) error {
	path := filepath.Join(root, "parent-sentinel.txt")
	info, statErr := os.Lstat(path)
	if statErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		return fmt.Errorf("parent sentinel at %q is not a regular mode-0600 file: %v", path, statErr)
	}
	contents, readErr := os.ReadFile(path)
	if readErr != nil || string(contents) != registrySwitchStaleSentinel {
		return fmt.Errorf("parent sentinel at %q contents=%q read=%v; want unchanged bytes", path, contents, readErr)
	}
	return nil
}

func TestRegistrySwitchStaleRootPreflightRejectsUnsafeRoots(t *testing.T) {
	privateRoot := newPrivateE2ERoot(t, "registry-switch-stale-root-validation-")
	validators := []struct {
		name string
		call func(string) error
	}{
		{name: "parent", call: preflightRegistrySwitchStaleParent},
		{name: "child", call: func(root string) error { return validateRegistrySwitchStaleSandbox(root, "") }},
	}
	unprivateRoot := filepath.Join(filepath.Dir(privateRoot), "registry-switch-stale-unprivate")
	if err := os.Mkdir(unprivateRoot, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(unprivateRoot, 0755); err != nil {
		t.Fatal(err)
	}
	for _, validator := range validators {
		err := validator.call(unprivateRoot)
		if err == nil || !strings.Contains(err.Error(), "permissions 0755") {
			t.Errorf("%s validation for mode-0755 root=%v; want private-mode rejection", validator.name, err)
		}
	}
	symlinkRoot := filepath.Join(filepath.Dir(privateRoot), "registry-switch-stale-root-link")
	if err := os.Symlink(privateRoot, symlinkRoot); err != nil {
		t.Fatal(err)
	}
	for _, validator := range validators {
		err := validator.call(symlinkRoot)
		if err == nil || !strings.Contains(err.Error(), "is a symlink") {
			t.Errorf("%s validation for symlink root=%v; want symlink rejection", validator.name, err)
		}
	}
}

func TestRegistrySwitchStaleCompleteParentAndChildPreflight(t *testing.T) {
	root := newPrivateE2ERoot(t, "registry-switch-stale-complete-")
	if err := preflightRegistrySwitchStaleParent(root); err != nil {
		t.Fatalf("fresh parent-owned root preflight: %v", err)
	}
	nonce := "registry-switch-stale-complete-validation-nonce"
	if err := writeRegistrySwitchStalePrivateFile(filepath.Join(root, registrySwitchStaleMarker), []byte(nonce)); err != nil {
		t.Fatal(err)
	}
	if err := writeRegistrySwitchStalePrivateFile(filepath.Join(root, "parent-sentinel.txt"), []byte(registrySwitchStaleSentinel)); err != nil {
		t.Fatal(err)
	}
	if err := createRegistrySwitchStaleEnvironment(root); err != nil {
		t.Fatal(err)
	}
	for _, entry := range registrySwitchStaleEnvironment(root) {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			t.Fatalf("invalid isolated environment entry %q", entry)
		}
		t.Setenv(key, value)
	}
	previousDirectory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previousDirectory); err != nil {
			t.Errorf("restore test working directory: %v", err)
		}
	})
	if err := validateRegistrySwitchStaleSandbox(root, nonce); err != nil {
		t.Fatalf("complete child sandbox validation: %v", err)
	}
	if err := validateRegistrySwitchStaleSandbox(root, nonce+"-wrong"); err == nil || !strings.Contains(err.Error(), "nonce") {
		t.Errorf("child sandbox with mismatched nonce=%v; want nonce rejection", err)
	}
	t.Setenv("TMPDIR", filepath.Join(root, "wrong-tmp"))
	if err := validateRegistrySwitchStaleSandbox(root, nonce); err == nil || !strings.Contains(err.Error(), "TMPDIR") {
		t.Errorf("child sandbox with non-isolated TMPDIR=%v; want environment rejection", err)
	}
}
