//go:build e2e && !server

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	forgeEndpointHandoffRootEnv        = "MODKEEPER_E2E_FORGE_ENDPOINT_HANDOFF_ROOT"
	forgeEndpointHandoffNonceEnv       = "MODKEEPER_E2E_FORGE_ENDPOINT_HANDOFF_NONCE"
	forgeEndpointHandoffMarker         = ".forge-endpoint-handoff-sandbox"
	forgeEndpointHandoffCleanupMarker  = ".forge-endpoint-fixture-cleanup-ran"
	forgeEndpointHandoffSentinel       = "parent-owned Forge endpoint handoff sentinel"
	forgeEndpointCleanupMarkerContents = "controlled child fixture cleanup ran"
)

func forgeEndpointHandoffEnvironment(root string) map[string]string {
	home := filepath.Join(root, "home")
	temp := filepath.Join(root, "tmp")
	return map[string]string{
		"HOME":            home,
		"USERPROFILE":     home,
		"XDG_CONFIG_HOME": filepath.Join(root, "config-home"),
		"XDG_DATA_HOME":   filepath.Join(root, "data-home"),
		"XDG_CACHE_HOME":  filepath.Join(root, "cache-home"),
		"XDG_STATE_HOME":  filepath.Join(root, "state-home"),
		"XDG_RUNTIME_DIR": filepath.Join(root, "runtime"),
		"TMPDIR":          temp,
		"TMP":             temp,
		"TEMP":            temp,
	}
}

func forgeEndpointHandoffEnvironmentDirectories(root string) []string {
	return []string{
		filepath.Join(root, "home"),
		filepath.Join(root, "config-home"),
		filepath.Join(root, "data-home"),
		filepath.Join(root, "cache-home"),
		filepath.Join(root, "state-home"),
		filepath.Join(root, "runtime"),
		filepath.Join(root, "tmp"),
	}
}

func preflightForgeEndpointHandoffRoot(root string) error {
	// This rejects stale targets and symlink escapes. Like the shared private-root
	// fixture validation, it assumes no untrusted concurrent writer mutates the
	// parent-owned mode-0700 sandbox during validation and use.
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("canonical private root: %w", err)
	}
	if err := preflightForgeEndpointHandoffFixture(root); err != nil {
		return err
	}
	paths := map[string]string{
		"nonce marker":           filepath.Join(root, forgeEndpointHandoffMarker),
		"fixture cleanup marker": filepath.Join(root, forgeEndpointHandoffCleanupMarker),
		"task state":             filepath.Join(root, "task-state"),
	}
	for index, path := range forgeEndpointHandoffEnvironmentDirectories(root) {
		paths[fmt.Sprintf("isolated environment directory %d", index)] = path
	}
	for label, path := range paths {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s containment: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s must be fresh: %w", label, err)
		}
	}
	return nil
}

func preflightForgeEndpointHandoffFixture(root string) error {
	fixtureRoot := filepath.Join(root, "fixture")
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	configPath := filepath.Join(fixtureRoot, "config", "config.toml")
	if err := requireHiddenSelectionPathWithin(root, fixtureRoot); err != nil {
		return fmt.Errorf("fixture root containment: %w", err)
	}
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"),
		filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"),
		filepath.Join(gameRoot, "BepInEx", "plugins"), libraryRoot, configPath,
	); err != nil {
		return fmt.Errorf("predicted backend fixture paths: %w", err)
	}
	fixtureWrites := map[string]string{
		"fixture root":                 fixtureRoot,
		"game root":                    gameRoot,
		"deployment root":              deploymentRoot,
		"deployment mods":              filepath.Join(deploymentRoot, "mods"),
		"deployment staging":           filepath.Join(deploymentRoot, "staging"),
		"deployment backups":           filepath.Join(deploymentRoot, "backups"),
		"server destination":           filepath.Join(gameRoot, "SPT", "user", "mods"),
		"server executable":            filepath.Join(gameRoot, "SPT", "SPT.Server.exe"),
		"server registry":              filepath.Join(gameRoot, "SPT", "user", "sptRegistry", "registry.json"),
		"client destination":           filepath.Join(gameRoot, "BepInEx", "plugins"),
		"client executable":            filepath.Join(gameRoot, "EscapeFromTarkov.exe"),
		"game configuration directory": filepath.Join(gameRoot, "BepInEx", "config"),
		"library root":                 libraryRoot,
		"library mods":                 filepath.Join(libraryRoot, "mods"),
		"library staging":              filepath.Join(libraryRoot, "staging"),
		"library backups":              filepath.Join(libraryRoot, "backups"),
		"library manifest":             filepath.Join(libraryRoot, "manifest.toml"),
		"library cache":                filepath.Join(libraryRoot, "cache.toml"),
		"deployment state":             filepath.Join(libraryRoot, "deployment-v2.toml"),
		"sync intent":                  filepath.Join(libraryRoot, "sync-intent.toml"),
		"configuration directory":      filepath.Dir(configPath),
		"application configuration":    configPath,
	}
	for label, path := range fixtureWrites {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s containment: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s must be fresh before NewFixtureAt: %w", label, err)
		}
	}
	return nil
}

func createForgeEndpointHandoffEnvironment(root string) error {
	for _, path := range forgeEndpointHandoffEnvironmentDirectories(root) {
		if err := os.Mkdir(path, 0700); err != nil {
			return fmt.Errorf("create isolated environment directory %q: %w", path, err)
		}
	}
	return nil
}

func validateForgeEndpointHandoffMarker(root, nonce string) error {
	markerPath := filepath.Join(root, forgeEndpointHandoffMarker)
	if err := requireHiddenSelectionPathWithin(root, markerPath); err != nil {
		return fmt.Errorf("nonce marker containment: %w", err)
	}
	info, err := os.Lstat(markerPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		return fmt.Errorf("nonce marker must be a regular mode-0600 file at %q: info=%v err=%v", markerPath, info, err)
	}
	contents, err := os.ReadFile(markerPath)
	if err != nil || nonce == "" || string(contents) != nonce {
		return fmt.Errorf("nonce marker at %q does not match parent proof: %v", markerPath, err)
	}
	return nil
}

func validateForgeEndpointHandoffSandbox(root, nonce string) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("canonical private child root: %w", err)
	}
	workingDirectory, err := os.Getwd()
	if err != nil || workingDirectory != root {
		return fmt.Errorf("child working directory=%q; want private root %q: %v", workingDirectory, root, err)
	}
	if err := validateForgeEndpointHandoffMarker(root, nonce); err != nil {
		return err
	}
	for key, expected := range forgeEndpointHandoffEnvironment(root) {
		if actual := os.Getenv(key); actual != expected {
			return fmt.Errorf("isolated child environment %s=%q; want %q", key, actual, expected)
		}
		if err := requireHiddenSelectionPathWithin(root, expected); err != nil {
			return fmt.Errorf("isolated %s containment: %w", key, err)
		}
		info, err := os.Lstat(expected)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
			return fmt.Errorf("isolated %s must be a real mode-0700 directory at %q: info=%v err=%v", key, expected, info, err)
		}
	}
	if err := preflightForgeEndpointHandoffFixture(root); err != nil {
		return err
	}
	taskState := filepath.Join(root, "task-state")
	if err := requireHiddenSelectionPathWithin(root, taskState); err != nil {
		return fmt.Errorf("task-state containment: %w", err)
	}
	if err := requireFreshHiddenSelectionRoot(taskState); err != nil {
		return fmt.Errorf("task-state must be fresh: %w", err)
	}
	cleanupMarker := filepath.Join(root, forgeEndpointHandoffCleanupMarker)
	if err := requireHiddenSelectionPathWithin(root, cleanupMarker); err != nil {
		return fmt.Errorf("fixture cleanup marker containment: %w", err)
	}
	if err := requireFreshHiddenSelectionRoot(cleanupMarker); err != nil {
		return fmt.Errorf("fixture cleanup marker must be fresh: %w", err)
	}
	return nil
}

func TestForgeEndpointHandoffPreflightRejectsExistingTargetsAndSymlinkDescendants(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*testing.T, string) (outside, sentinel string)
	}{
		{
			name: "existing fixture root",
			setup: func(t *testing.T, root string) (string, string) {
				if err := os.Mkdir(filepath.Join(root, "fixture"), 0700); err != nil {
					t.Fatal(err)
				}
				return "", ""
			},
		},
		{
			name: "symlinked fixture descendant",
			setup: func(t *testing.T, root string) (string, string) {
				fixtureRoot := filepath.Join(root, "fixture")
				gameRoot := filepath.Join(fixtureRoot, "game")
				outside := filepath.Join(filepath.Dir(root), "forge-endpoint-handoff-outside")
				if err := os.MkdirAll(gameRoot, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(outside, 0700); err != nil {
					t.Fatal(err)
				}
				sentinel := filepath.Join(outside, "sentinel.txt")
				if err := os.WriteFile(sentinel, []byte(forgeEndpointHandoffSentinel), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, filepath.Join(gameRoot, ".mod_keeper")); err != nil {
					t.Fatal(err)
				}
				return outside, sentinel
			},
		},
		{
			name: "existing task state target",
			setup: func(t *testing.T, root string) (string, string) {
				if err := os.Mkdir(filepath.Join(root, "task-state"), 0700); err != nil {
					t.Fatal(err)
				}
				return "", ""
			},
		},
		{
			name: "existing marker target",
			setup: func(t *testing.T, root string) (string, string) {
				if err := os.WriteFile(filepath.Join(root, forgeEndpointHandoffMarker), []byte("pre-existing"), 0600); err != nil {
					t.Fatal(err)
				}
				return "", ""
			},
		},
		{
			name: "existing cleanup marker target",
			setup: func(t *testing.T, root string) (string, string) {
				if err := os.WriteFile(filepath.Join(root, forgeEndpointHandoffCleanupMarker), []byte(forgeEndpointCleanupMarkerContents), 0600); err != nil {
					t.Fatal(err)
				}
				return "", ""
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := newPrivateE2ERoot(t, "modkeeper-forge-endpoint-preflight-")
			outside, sentinel := tc.setup(t, root)
			if err := preflightForgeEndpointHandoffRoot(root); err == nil {
				t.Fatalf("unsafe Forge endpoint sandbox was accepted for %q", tc.name)
			} else if tc.name == "symlinked fixture descendant" && !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("nested symlink rejection lacks a path-specific diagnostic: %v", err)
			}
			for _, path := range forgeEndpointHandoffEnvironmentDirectories(root) {
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Errorf("rejected preflight created isolated environment path %q: %v", path, err)
				}
			}
			for _, path := range []string{
				filepath.Join(root, "fixture", "config", "config.toml"),
				filepath.Join(root, "fixture", "game", "SPT", "SPT.Server.exe"),
				filepath.Join(root, "fixture", "game", "SPT", "user", "sptRegistry", "registry.json"),
				filepath.Join(root, "fixture", "game", "EscapeFromTarkov.exe"),
				filepath.Join(root, "fixture", "library", "manifest.toml"),
				filepath.Join(root, "task-state", "task-history.json"),
			} {
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Errorf("rejected preflight wrote fixture data at %q: %v", path, err)
				}
			}
			if tc.name != "existing marker target" {
				if _, err := os.Lstat(filepath.Join(root, forgeEndpointHandoffMarker)); !os.IsNotExist(err) {
					t.Errorf("rejected preflight created nonce marker: %v", err)
				}
			} else {
				contents, err := os.ReadFile(filepath.Join(root, forgeEndpointHandoffMarker))
				if err != nil || string(contents) != "pre-existing" {
					t.Errorf("rejected preflight changed existing nonce marker: contents=%q err=%v", contents, err)
				}
			}
			cleanupMarker := filepath.Join(root, forgeEndpointHandoffCleanupMarker)
			if tc.name != "existing cleanup marker target" {
				if _, err := os.Lstat(cleanupMarker); !os.IsNotExist(err) {
					t.Errorf("rejected preflight created fixture cleanup marker: %v", err)
				}
			} else {
				contents, err := os.ReadFile(cleanupMarker)
				if err != nil || string(contents) != forgeEndpointCleanupMarkerContents {
					t.Errorf("rejected preflight changed existing fixture cleanup marker: contents=%q err=%v", contents, err)
				}
			}
			if outside != "" {
				contents, err := os.ReadFile(sentinel)
				entries, readDirErr := os.ReadDir(outside)
				if err != nil || string(contents) != forgeEndpointHandoffSentinel || readDirErr != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(sentinel) {
					t.Errorf("outside fixture target changed after rejected preflight: contents=%q entries=%v read=%v dir=%v", contents, entries, err, readDirErr)
				}
			}
		})
	}
}
