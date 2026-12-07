//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	desktopArchiveDropMarkerFile   = ".desktop-archive-drop-sandbox"
	desktopArchiveDropSentinelFile = "parent-sentinel.txt"
	desktopArchiveDropResultFile   = "archive-drop-result.json"
	desktopArchiveDropSentinel     = "parent-owned mixed archive-drop sentinel"
	desktopArchiveDropCorruptBytes = "PK\x03\x04missing-central-directory"
)

func desktopArchiveDropNames(nonce string) (string, string, error) {
	if len(nonce) < 16 {
		return "", "", fmt.Errorf("archive-drop nonce must contain at least 16 characters")
	}
	suffix := nonce[:16]
	return "archive-drop-valid-" + suffix, "archive-drop-corrupt-" + suffix, nil
}

func runMixedArchiveDropParent(t *testing.T) {
	t.Helper()
	root := newPrivateE2ERoot(t, "desktop-archive-drop-")
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(proof)
	if err := preflightDesktopArchiveDropParent(root, nonce); err != nil {
		t.Fatalf("parent-owned archive-drop sandbox preflight before writes: %v", err)
	}
	if err := writeDesktopArchiveDropPrivateFile(filepath.Join(root, desktopArchiveDropMarkerFile), []byte(nonce)); err != nil {
		t.Fatalf("write archive-drop nonce marker: %v", err)
	}
	sentinel := desktopArchiveDropSentinel + ":" + nonce
	sentinelPath := filepath.Join(root, desktopArchiveDropSentinelFile)
	if err := writeDesktopArchiveDropPrivateFile(sentinelPath, []byte(sentinel)); err != nil {
		t.Fatalf("write parent-owned archive-drop sentinel: %v", err)
	}
	t.Cleanup(func() { assertDesktopArchiveDropSentinel(t, sentinelPath, sentinel) })
	if err := createHiddenBulkEnvironment(root); err != nil {
		t.Fatalf("create isolated archive-drop child environment: %v", err)
	}
	if err := validateHiddenBulkEnvironment(root); err != nil {
		t.Fatalf("validate parent-created isolated archive-drop environment: %v", err)
	}
	if output, err := runMixedArchiveDropChild(root, nonce); err != nil {
		t.Fatalf("production mixed archive-drop child failed: %v\n%s", err, output)
	}
	validateDesktopArchiveDropParentArtifacts(t, root, nonce)
}

func preflightDesktopArchiveDropParent(root, nonce string) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("canonical private sandbox root: %w", err)
	}
	if err := preflightDesktopArchiveDropFixture(root, nonce); err != nil {
		return err
	}
	paths := map[string]string{
		"nonce marker":    filepath.Join(root, desktopArchiveDropMarkerFile),
		"parent sentinel": filepath.Join(root, desktopArchiveDropSentinelFile),
		"child result":    filepath.Join(root, desktopArchiveDropResultFile),
		"task state":      filepath.Join(root, "task-state"),
	}
	for label, path := range hiddenBulkEnvironmentPaths(root) {
		paths[label] = path
	}
	for label, path := range paths {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s containment/symlink preflight: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s must be absent before setup: %w", label, err)
		}
	}
	return nil
}

func preflightDesktopArchiveDropFixture(root, nonce string) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("private parent-owned root: %w", err)
	}
	successName, corruptName, err := desktopArchiveDropNames(nonce)
	if err != nil {
		return err
	}
	fixtureRoot := filepath.Join(root, "fixture")
	if err := preflightHiddenSelectionFixture(root, fixtureRoot); err != nil {
		return fmt.Errorf("fixture tree containment/freshness preflight: %w", err)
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
		return fmt.Errorf("predicted game, library, config, install, and recovery paths: %w", err)
	}
	archives := map[string]string{
		"valid archive":   filepath.Join(fixtureRoot, successName+".zip"),
		"corrupt archive": filepath.Join(fixtureRoot, corruptName+".zip"),
	}
	staging := map[string]string{
		"valid archive staging destination":   filepath.Join(libraryRoot, "staging", successName+".zip-stage"),
		"corrupt archive staging destination": filepath.Join(libraryRoot, "staging", corruptName+".zip-stage"),
	}
	for label, path := range archives {
		if err := requireHiddenSelectionPathWithin(fixtureRoot, path); err != nil {
			return fmt.Errorf("%s confinement/symlink preflight: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s must be absent before creation: %w", label, err)
		}
	}
	for label, path := range staging {
		if err := requireHiddenSelectionPathWithin(fixtureRoot, path); err != nil {
			return fmt.Errorf("%s confinement/symlink preflight: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s must be absent before installation: %w", label, err)
		}
	}
	for label, path := range map[string]string{
		"task state":   filepath.Join(root, "task-state"),
		"child result": filepath.Join(root, desktopArchiveDropResultFile),
	} {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s confinement/symlink preflight: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s must be absent before fixture startup: %w", label, err)
		}
	}
	return nil
}

func validateDesktopArchiveDropActualInstallPaths(fixtureRoot, gameRoot, deploymentRoot, deploymentMods, deploymentStaging, serverDestination, clientDestination, configPath string) error {
	return validateHiddenSelectionInstallPaths(
		fixtureRoot, gameRoot, deploymentRoot, deploymentMods, deploymentStaging,
		serverDestination, clientDestination, filepath.Join(fixtureRoot, "library"), configPath,
	)
}

func preflightDesktopArchiveDropInputs(fixtureRoot, activeLibraryRoot, successArchive, corruptArchive string) error {
	paths := map[string]string{
		"valid archive":      successArchive,
		"corrupt archive":    corruptArchive,
		"valid staging root": filepath.Join(activeLibraryRoot, "staging", filepath.Base(successArchive)+"-stage"),
		"bad staging root":   filepath.Join(activeLibraryRoot, "staging", filepath.Base(corruptArchive)+"-stage"),
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, paths); err != nil {
		return fmt.Errorf("archive input/staging confinement and symlink preflight: %w", err)
	}
	for label, path := range paths {
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s must be absent before creation: %w", label, err)
		}
	}
	return nil
}

func validateDesktopArchiveDropInputs(fixtureRoot, activeLibraryRoot, successArchive, corruptArchive string) error {
	paths := map[string]string{
		"valid archive":      successArchive,
		"corrupt archive":    corruptArchive,
		"valid staging root": filepath.Join(activeLibraryRoot, "staging", filepath.Base(successArchive)+"-stage"),
		"bad staging root":   filepath.Join(activeLibraryRoot, "staging", filepath.Base(corruptArchive)+"-stage"),
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, paths); err != nil {
		return fmt.Errorf("archive input/staging confinement and symlink check: %w", err)
	}
	for _, archive := range []string{successArchive, corruptArchive} {
		info, err := os.Lstat(archive)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("archive input %q must be a regular file: info=%v err=%v", archive, info, err)
		}
	}
	for label, path := range paths {
		if strings.Contains(label, "staging") {
			if err := requireFreshHiddenSelectionRoot(path); err != nil {
				return fmt.Errorf("%s must be absent before dispatch: %w", label, err)
			}
		}
	}
	return nil
}

func writeDesktopArchiveDropCorruptArchive(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return err
	}
	_, writeErr := file.Write([]byte(desktopArchiveDropCorruptBytes))
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func validateMixedArchiveDropSandbox(t *testing.T, root, nonce string) {
	t.Helper()
	if err := validateRegistryMissingParentRoot(root); err != nil {
		t.Fatalf("archive-drop child root must be canonical and private: %v", err)
	}
	workingDirectory, err := os.Getwd()
	if err != nil || workingDirectory != root {
		t.Fatalf("archive-drop child working directory=%q, want %q: %v", workingDirectory, root, err)
	}
	if nonce == "" {
		t.Fatal("archive-drop child has no parent nonce")
	}
	if err := validateDesktopArchiveDropPrivateFile(filepath.Join(root, desktopArchiveDropMarkerFile), nonce); err != nil {
		t.Fatalf("archive-drop parent nonce marker: %v", err)
	}
	if err := validateDesktopArchiveDropPrivateFile(filepath.Join(root, desktopArchiveDropSentinelFile), desktopArchiveDropSentinel+":"+nonce); err != nil {
		t.Fatalf("archive-drop parent sentinel: %v", err)
	}
	envPaths := hiddenBulkEnvironmentPaths(root)
	for key, path := range map[string]string{
		"HOME": envPaths["home"], "USERPROFILE": envPaths["home"],
		"XDG_CONFIG_HOME": envPaths["config home"], "XDG_DATA_HOME": envPaths["data home"],
		"XDG_CACHE_HOME": envPaths["cache home"], "XDG_STATE_HOME": envPaths["state home"],
		"XDG_RUNTIME_DIR": envPaths["runtime directory"], "TMPDIR": envPaths["temporary directory"],
		"TMP": envPaths["temporary directory"], "TEMP": envPaths["temporary directory"],
	} {
		if got := os.Getenv(key); got != path {
			t.Fatalf("archive-drop child %s=%q; want isolated path %q", key, got, path)
		}
	}
	if err := validateHiddenBulkEnvironment(root); err != nil {
		t.Fatalf("archive-drop child environment must remain parent-created, private, and empty before startup: %v", err)
	}
	if err := preflightDesktopArchiveDropFixture(root, nonce); err != nil {
		t.Fatalf("archive-drop fixture preflight before backend startup: %v", err)
	}
}

func runMixedArchiveDropChild(root, nonce string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopRootArchiveDropMixedSuccessRealArchives$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case rootArchiveDropRootEnv, rootArchiveDropNonceEnv,
			"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "TMPDIR", "TMP", "TEMP":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	envPaths := hiddenBulkEnvironmentPaths(root)
	cmd.Env = append(cmd.Env,
		"HOME="+envPaths["home"], "USERPROFILE="+envPaths["home"],
		"XDG_CONFIG_HOME="+envPaths["config home"], "XDG_DATA_HOME="+envPaths["data home"],
		"XDG_CACHE_HOME="+envPaths["cache home"], "XDG_STATE_HOME="+envPaths["state home"],
		"XDG_RUNTIME_DIR="+envPaths["runtime directory"], "TMPDIR="+envPaths["temporary directory"],
		"TMP="+envPaths["temporary directory"], "TEMP="+envPaths["temporary directory"],
		rootArchiveDropRootEnv+"="+root, rootArchiveDropNonceEnv+"="+nonce,
	)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return string(output), fmt.Errorf("bounded production archive-drop child exceeded 90 seconds: %w", ctx.Err())
	}
	if err != nil {
		return string(output), err
	}
	return string(output), nil
}

func writeDesktopArchiveDropPrivateFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return err
	}
	_, writeErr := file.Write(data)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func validateDesktopArchiveDropPrivateFile(path, want string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		return fmt.Errorf("private proof file %q must be a regular mode-0600 file: info=%v err=%v", path, info, err)
	}
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != want {
		return fmt.Errorf("private proof file %q contents do not match: %v", path, err)
	}
	return nil
}

func assertDesktopArchiveDropSentinel(t *testing.T, path, want string) {
	t.Helper()
	if err := validateDesktopArchiveDropPrivateFile(path, want); err != nil {
		t.Errorf("parent-owned archive-drop sentinel changed: %v", err)
	}
}
