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

func preflightRegistryPaginationParent(root string) error {
	// The private root assumes no concurrent untrusted writer between preflight and child use.
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("canonical private root: %w", err)
	}
	if err := preflightRegistryPaginationFixture(root); err != nil {
		return err
	}
	paths := registryMissingParentEnvironmentPaths(root)
	paths["task state"] = filepath.Join(root, "task-state")
	paths["nonce marker"] = filepath.Join(root, ".registry-pagination-sandbox")
	for label, path := range paths {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s containment: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s freshness: %w", label, err)
		}
	}
	return nil
}

func preflightRegistryPaginationFixture(root string) error {
	fixtureRoot := filepath.Join(root, "fixture")
	if err := preflightHiddenSelectionFixture(root, fixtureRoot); err != nil {
		return fmt.Errorf("fixture containment/freshness: %w", err)
	}
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"),
		filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"),
		filepath.Join(gameRoot, "BepInEx", "plugins"), filepath.Join(fixtureRoot, "library"),
		filepath.Join(fixtureRoot, "config", "config.toml"),
	); err != nil {
		return fmt.Errorf("predicted backend and install paths: %w", err)
	}
	taskState := filepath.Join(root, "task-state")
	if err := requireHiddenSelectionPathWithin(root, taskState); err != nil {
		return fmt.Errorf("task-state containment: %w", err)
	}
	if err := requireFreshHiddenSelectionRoot(taskState); err != nil {
		return fmt.Errorf("task-state freshness: %w", err)
	}
	return nil
}

func validateRegistryPaginationSandbox(root, nonce string) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("canonical child root: %w", err)
	}
	workingDirectory, err := os.Getwd()
	if err != nil || workingDirectory != root {
		return fmt.Errorf("child working directory=%q; want private root %q: %v", workingDirectory, root, err)
	}
	if err := validateRegistryPaginationMarker(root, nonce); err != nil {
		return err
	}
	for key, expected := range registryPaginationEnvironmentMap(root) {
		if actual := os.Getenv(key); actual != expected {
			return fmt.Errorf("isolated child environment %s=%q; want %q", key, actual, expected)
		}
	}
	for label, path := range registryMissingParentEnvironmentPaths(root) {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s containment: %w", label, err)
		}
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
			return fmt.Errorf("%s must be an isolated real mode-0700 directory at %q: info=%v err=%v", label, path, info, err)
		}
	}
	return preflightRegistryPaginationFixture(root)
}

func validateRegistryPaginationMarker(root, nonce string) error {
	markerPath := filepath.Join(root, ".registry-pagination-sandbox")
	if err := requireHiddenSelectionPathWithin(root, markerPath); err != nil {
		return fmt.Errorf("nonce marker containment: %w", err)
	}
	info, err := os.Lstat(markerPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		return fmt.Errorf("nonce marker must be a regular mode-0600 file at %q: info=%v err=%v", markerPath, info, err)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || nonce == "" || string(marker) != nonce {
		return fmt.Errorf("nonce marker at %q does not match child proof: %v", markerPath, err)
	}
	return nil
}

func registryPaginationEnvironmentMap(root string) map[string]string {
	paths := registryMissingParentEnvironmentPaths(root)
	return map[string]string{
		"HOME": paths["home"], "USERPROFILE": paths["home"],
		"XDG_CONFIG_HOME": paths["config home"], "XDG_DATA_HOME": paths["data home"],
		"XDG_CACHE_HOME": paths["cache home"], "XDG_STATE_HOME": paths["state home"],
		"XDG_RUNTIME_DIR": paths["runtime directory"], "TMPDIR": paths["temporary directory"],
		"TMP": paths["temporary directory"], "TEMP": paths["temporary directory"],
	}
}

func registryPaginationEnvironment(root string) []string {
	entries := make([]string, 0, 10)
	for key, value := range registryPaginationEnvironmentMap(root) {
		entries = append(entries, key+"="+value)
	}
	return entries
}

func validateRegistryPaginationActualFixture(root string, fixture *testkit.Fixture) error {
	fixtureRoot := filepath.Join(root, "fixture")
	if fixture.Env.Root != fixtureRoot || fixture.ConfigPath != filepath.Join(fixtureRoot, "config", "config.toml") {
		return fmt.Errorf("backend fixture root/config=%q/%q; want %q/%q", fixture.Env.Root, fixture.ConfigPath, fixtureRoot, filepath.Join(fixtureRoot, "config", "config.toml"))
	}
	if err := validateHiddenSelectionInstallPaths(
		fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir,
		fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins,
		filepath.Join(fixtureRoot, "library"), fixture.ConfigPath,
	); err != nil {
		return err
	}
	return nil
}

func TestRegistryPaginationFixturePreflightRejectsExistingAndSymlinkRoots(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(string, string) error
	}{
		{name: "preexisting app root", make: func(root, fixtureRoot string) error { return os.Mkdir(fixtureRoot, 0700) }},
		{name: "symlinked app root", make: func(root, fixtureRoot string) error {
			target := filepath.Join(root, "external-fixture")
			if err := os.Mkdir(target, 0700); err != nil {
				return err
			}
			return os.Symlink(target, fixtureRoot)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newPrivateE2ERoot(t, "modkeeper-registry-pagination-preflight-")
			fixtureRoot := filepath.Join(root, "fixture")
			if err := tc.make(root, fixtureRoot); err != nil {
				t.Fatal(err)
			}
			if err := preflightRegistryPaginationFixture(root); err == nil {
				t.Fatalf("unsafe fixture root %q was accepted", fixtureRoot)
			} else if !strings.Contains(err.Error(), "fixture") && !strings.Contains(err.Error(), "path") {
				t.Fatalf("preflight rejection lacks a path-specific diagnostic: %v", err)
			}
		})
	}
}

func TestRegistryPaginationSandboxRejectsInvalidProofBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, wantError string
		corrupt         func(*testing.T, string)
	}{
		{name: "valid isolated proof"},
		{name: "wrong nonce", wantError: "does not match child proof", corrupt: func(t *testing.T, root string) {
			marker := filepath.Join(root, ".registry-pagination-sandbox")
			if err := os.WriteFile(marker, []byte("wrong nonce"), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "marker permissions", wantError: "mode-0600", corrupt: func(t *testing.T, root string) {
			if err := os.Chmod(filepath.Join(root, ".registry-pagination-sandbox"), 0640); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "working directory", wantError: "working directory", corrupt: func(t *testing.T, root string) {
			if err := os.Chdir(filepath.Dir(root)); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "environment outside private root", wantError: "isolated child environment HOME", corrupt: func(t *testing.T, root string) {
			outside := filepath.Join(filepath.Dir(root), filepath.Base(root)+"-outside-home")
			if _, err := os.Lstat(outside); !os.IsNotExist(err) {
				t.Fatalf("outside HOME path must be absent before validation: %q: %v", outside, err)
			}
			t.Setenv("HOME", outside)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, nonce := prepareRegistryPaginationSandboxValidation(t)
			if tc.corrupt != nil {
				tc.corrupt(t, root)
			}
			err := validateRegistryPaginationSandbox(root, nonce)
			if tc.wantError == "" {
				if err != nil {
					t.Fatalf("valid isolated sandbox proof rejected: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("invalid sandbox proof error = %v; want diagnostic containing %q", err, tc.wantError)
			}
			if tc.name == "environment outside private root" {
				outside := filepath.Join(filepath.Dir(root), filepath.Base(root)+"-outside-home")
				if _, statErr := os.Lstat(outside); !os.IsNotExist(statErr) {
					t.Fatalf("sandbox validation created the outside HOME path %q: %v", outside, statErr)
				}
			}
		})
	}
}

func prepareRegistryPaginationSandboxValidation(t *testing.T) (string, string) {
	t.Helper()
	root := newPrivateE2ERoot(t, "modkeeper-registry-pagination-sandbox-validation-")
	if err := preflightRegistryPaginationParent(root); err != nil {
		t.Fatalf("sandbox validation fixture preflight: %v", err)
	}
	nonce := "registry-pagination-sandbox-validation-proof"
	if err := os.WriteFile(filepath.Join(root, ".registry-pagination-sandbox"), []byte(nonce), 0600); err != nil {
		t.Fatalf("write sandbox validation nonce: %v", err)
	}
	if err := createRegistryMissingParentEnvironment(root); err != nil {
		t.Fatalf("create sandbox validation environment directories: %v", err)
	}
	for key, value := range registryPaginationEnvironmentMap(root) {
		t.Setenv(key, value)
	}
	originalWorkingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatalf("read test working directory: %v", err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatalf("enter sandbox validation root: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(originalWorkingDirectory); err != nil {
			t.Errorf("restore test working directory: %v", err)
		}
	})
	return root, nonce
}
