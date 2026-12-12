//go:build e2e && !server

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

const (
	registryWarningPreferenceMarker           = ".registry-warning-preference-sandbox"
	registryWarningPreferenceSentinelFile     = "parent-sentinel.txt"
	registryWarningPreferenceSentinelContents = "parent-owned Registry preference sentinel"
)

func validateRegistryWarningPreferenceRoot(root string) error {
	if !filepath.IsAbs(root) {
		return fmt.Errorf("Registry preference child root must be absolute, got %q", root)
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("Registry preference root must be an existing real directory at %q: %v", root, err)
	}
	return nil
}

func validateRegistryWarningPreferenceChild(root, nonce string) error {
	if err := validateRegistryWarningPreferenceRoot(root); err != nil {
		return err
	}
	markerPath := filepath.Join(root, registryWarningPreferenceMarker)
	markerInfo, err := os.Lstat(markerPath)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 || markerInfo.Mode().Perm() != 0600 {
		return fmt.Errorf("Registry preference nonce marker must be a regular mode-0600 file at %q: %v", markerPath, err)
	}
	if nonce == "" {
		return fmt.Errorf("Registry preference child nonce must not be empty")
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || string(marker) != nonce {
		return fmt.Errorf("Registry preference child has no matching parent-owned fixture nonce at %q: %v", root, err)
	}
	return nil
}

func registryWarningPreferenceIsolationEnvironment(root string) map[string]string {
	return map[string]string{
		"HOME":            filepath.Join(root, "home"),
		"USERPROFILE":     filepath.Join(root, "home"),
		"XDG_CONFIG_HOME": filepath.Join(root, "config"),
		"XDG_DATA_HOME":   filepath.Join(root, "data"),
		"XDG_CACHE_HOME":  filepath.Join(root, "cache"),
		"TMPDIR":          filepath.Join(root, "tmp"),
		"TMP":             filepath.Join(root, "tmp"),
		"TEMP":            filepath.Join(root, "tmp"),
	}
}

func validateRegistryWarningPreferenceIsolationEnvironment(root string) error {
	for key, expected := range registryWarningPreferenceIsolationEnvironment(root) {
		actual, ok := os.LookupEnv(key)
		if !ok || actual != expected {
			return fmt.Errorf("%s=%q; want isolated path %q", key, actual, expected)
		}
	}
	return nil
}

func registryWarningPreferenceIsolationPaths(root string) map[string]string {
	return map[string]string{
		"task state":          filepath.Join(root, "task-state"),
		"home":                filepath.Join(root, "home"),
		"config home":         filepath.Join(root, "config"),
		"data home":           filepath.Join(root, "data"),
		"cache home":          filepath.Join(root, "cache"),
		"temporary directory": filepath.Join(root, "tmp"),
	}
}

func preflightRegistryWarningPreferenceIsolation(root string) error {
	if err := validateRegistryWarningPreferenceRoot(root); err != nil {
		return fmt.Errorf("Registry preference isolation root: %w", err)
	}
	for label, path := range registryWarningPreferenceIsolationPaths(root) {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s isolation path: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s isolation path must be fresh: %w", label, err)
		}
	}
	return nil
}

func verifyRegistryWarningPreferenceSentinel(root string) error {
	path := filepath.Join(root, registryWarningPreferenceSentinelFile)
	if err := requireHiddenSelectionPathWithin(root, path); err != nil {
		return fmt.Errorf("parent sentinel path is unsafe: %w", err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		return fmt.Errorf("parent sentinel at %q is not a regular mode-0600 file: %v", path, err)
	}
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != registryWarningPreferenceSentinelContents {
		return fmt.Errorf("parent sentinel at %q contents=%q read=%v; want unchanged bytes", path, contents, err)
	}
	return nil
}

func TestRegistryWarningPreferenceChildPreflightRejectsInvalidNonceAndRoots(t *testing.T) {
	root := t.TempDir()
	const nonce = "parent-owned-test-nonce"
	markerPath := filepath.Join(root, registryWarningPreferenceMarker)
	if err := os.WriteFile(markerPath, []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(markerPath, 0600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		root  string
		nonce string
	}{
		{name: "empty nonce", root: root},
		{name: "mismatched nonce", root: root, nonce: nonce + "-wrong"},
		{name: "relative root", root: filepath.Base(root), nonce: nonce},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validateRegistryWarningPreferenceChild(test.root, test.nonce); err == nil {
				t.Fatal("unsafe child sandbox unexpectedly passed validation")
			}
		})
	}
	missingMarkerRoot := t.TempDir()
	if err := validateRegistryWarningPreferenceChild(missingMarkerRoot, nonce); err == nil {
		t.Fatal("child sandbox without a parent-owned nonce marker unexpectedly passed validation")
	}
	if runtime.GOOS != "windows" {
		rootLink := filepath.Join(t.TempDir(), "root-link")
		if err := os.Symlink(root, rootLink); err != nil {
			t.Fatal(err)
		}
		if err := validateRegistryWarningPreferenceChild(rootLink, nonce); err == nil {
			t.Fatal("symlink child root unexpectedly passed validation")
		}
		markerLinkRoot := t.TempDir()
		if err := os.Symlink(markerPath, filepath.Join(markerLinkRoot, registryWarningPreferenceMarker)); err != nil {
			t.Fatal(err)
		}
		if err := validateRegistryWarningPreferenceChild(markerLinkRoot, nonce); err == nil {
			t.Fatal("symlink nonce marker unexpectedly passed validation")
		}
	}
	wrongModeRoot := t.TempDir()
	wrongModeMarker := filepath.Join(wrongModeRoot, registryWarningPreferenceMarker)
	if err := os.WriteFile(wrongModeMarker, []byte(nonce), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(wrongModeMarker, 0644); err != nil {
		t.Fatal(err)
	}
	if err := validateRegistryWarningPreferenceChild(wrongModeRoot, nonce); err == nil {
		t.Fatal("non-private nonce marker unexpectedly passed validation")
	}
}

func TestRegistryWarningPreferenceIsolationPreflightRejectsUnsafePaths(t *testing.T) {
	t.Run("missing root", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "missing")
		if err := preflightRegistryWarningPreferenceIsolation(root); err == nil {
			t.Fatal("missing child root unexpectedly passed isolation preflight")
		}
	})
	const pathRoot = "fixture-root"
	for label, path := range registryWarningPreferenceIsolationPaths(pathRoot) {
		rel, err := filepath.Rel(pathRoot, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Run(label+" pre-existing", func(t *testing.T) {
			root := t.TempDir()
			if err := os.Mkdir(filepath.Join(root, rel), 0700); err != nil {
				t.Fatal(err)
			}
			if err := preflightRegistryWarningPreferenceIsolation(root); err == nil {
				t.Fatalf("pre-existing %s path unexpectedly passed isolation preflight", label)
			}
		})
		if runtime.GOOS != "windows" {
			t.Run(label+" symlink", func(t *testing.T) {
				root := t.TempDir()
				outside := t.TempDir()
				if err := os.Symlink(outside, filepath.Join(root, rel)); err != nil {
					t.Fatal(err)
				}
				if err := preflightRegistryWarningPreferenceIsolation(root); err == nil {
					t.Fatalf("symlinked %s path unexpectedly passed isolation preflight", label)
				}
			})
		}
	}
	t.Run("environment paths outside the child root", func(t *testing.T) {
		root := t.TempDir()
		outside := t.TempDir()
		expected := registryWarningPreferenceIsolationEnvironment(root)
		for key, value := range expected {
			t.Setenv(key, value)
		}
		if err := validateRegistryWarningPreferenceIsolationEnvironment(root); err != nil {
			t.Fatalf("valid isolated environment rejected: %v", err)
		}
		for key := range expected {
			t.Run(key, func(t *testing.T) {
				for envKey, value := range expected {
					t.Setenv(envKey, value)
				}
				t.Setenv(key, outside)
				if err := validateRegistryWarningPreferenceIsolationEnvironment(root); err == nil {
					t.Fatalf("environment override %s=%q unexpectedly passed isolation validation", key, outside)
				}
			})
		}
	})
}

func TestRegistryWarningPreferenceSentinelRejectsMissingOrChangedFiles(t *testing.T) {
	t.Run("missing sentinel", func(t *testing.T) {
		if err := verifyRegistryWarningPreferenceSentinel(t.TempDir()); err == nil {
			t.Fatal("missing parent sentinel unexpectedly passed validation")
		}
	})
	t.Run("changed contents", func(t *testing.T) {
		root := t.TempDir()
		path := filepath.Join(root, registryWarningPreferenceSentinelFile)
		if err := os.WriteFile(path, []byte("changed sentinel"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0600); err != nil {
			t.Fatal(err)
		}
		if err := verifyRegistryWarningPreferenceSentinel(root); err == nil {
			t.Fatal("changed parent sentinel unexpectedly passed validation")
		}
	})
	t.Run("wrong permissions", func(t *testing.T) {
		root := t.TempDir()
		path := filepath.Join(root, registryWarningPreferenceSentinelFile)
		if err := os.WriteFile(path, []byte(registryWarningPreferenceSentinelContents), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0644); err != nil {
			t.Fatal(err)
		}
		if err := verifyRegistryWarningPreferenceSentinel(root); err == nil {
			t.Fatal("non-private parent sentinel unexpectedly passed validation")
		}
	})
	if runtime.GOOS != "windows" {
		t.Run("symlink sentinel", func(t *testing.T) {
			root := t.TempDir()
			external := t.TempDir()
			externalPath := filepath.Join(external, "sentinel.txt")
			if err := os.WriteFile(externalPath, []byte(registryWarningPreferenceSentinelContents), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(externalPath, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(externalPath, filepath.Join(root, registryWarningPreferenceSentinelFile)); err != nil {
				t.Fatal(err)
			}
			if err := verifyRegistryWarningPreferenceSentinel(root); err == nil {
				t.Fatal("symlink parent sentinel unexpectedly passed validation")
			}
		})
	}
}
