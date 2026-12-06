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
	desktopPaletteFilterRootEnv  = "MODKEEPER_E2E_PALETTE_FILTER_ROOT"
	desktopPaletteFilterNonceEnv = "MODKEEPER_E2E_PALETTE_FILTER_NONCE"
	desktopPaletteFilterSentinel = "parent-owned palette filter sentinel"
	desktopPaletteServerMod      = "palette-server-alpha"
	desktopPaletteClientMod      = "palette-client-beta"
)

type desktopPaletteFilterJourneyKind uint8

const (
	desktopPaletteFilterJourneySelective desktopPaletteFilterJourneyKind = iota
	desktopPaletteFilterJourneyOffscreen
)

func (journey desktopPaletteFilterJourneyKind) testName() string {
	switch journey {
	case desktopPaletteFilterJourneySelective:
		return "TestHeadlessProductionDesktopRootPaletteLocatesHiddenInstalledModWithSelectiveFilters"
	case desktopPaletteFilterJourneyOffscreen:
		return "TestHeadlessProductionDesktopRootPaletteLocatesOffscreenInstalledMods"
	default:
		panic("unknown desktop palette filter journey")
	}
}

func (journey desktopPaletteFilterJourneyKind) expectedOffscreenModCount() int {
	switch journey {
	case desktopPaletteFilterJourneySelective:
		return 0
	case desktopPaletteFilterJourneyOffscreen:
		return desktopPaletteOffscreenModCount
	default:
		panic("unknown desktop palette filter journey")
	}
}

func TestHeadlessProductionDesktopRootPaletteLocatesHiddenInstalledModWithSelectiveFilters(t *testing.T) {
	runDesktopPaletteFilterJourney(t, desktopPaletteFilterJourneySelective)
}

func TestHeadlessProductionDesktopRootPaletteLocatesOffscreenInstalledMods(t *testing.T) {
	runDesktopPaletteFilterJourney(t, desktopPaletteFilterJourneyOffscreen)
}

func runDesktopPaletteFilterJourney(t *testing.T, journey desktopPaletteFilterJourneyKind) {
	t.Helper()
	root := os.Getenv(desktopPaletteFilterRootEnv)
	if root == "" {
		root = newPrivateE2ERoot(t, "desktop-palette-filter-")
		if err := preflightDesktopPaletteFilterParent(root); err != nil {
			t.Fatalf("parent-owned canonical fixture preflight before writes: %v", err)
		}
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".desktop-palette-filter-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		sentinelPath := filepath.Join(root, "parent-sentinel.txt")
		sentinel := desktopPaletteFilterSentinel + ":" + nonce
		if err := os.WriteFile(sentinelPath, []byte(sentinel), 0600); err != nil {
			t.Fatal(err)
		}
		if err := createHiddenBulkEnvironment(root); err != nil {
			t.Fatalf("create private child environment: %v", err)
		}
		defer assertDesktopPaletteFilterSentinel(t, sentinelPath, sentinel)
		runDesktopPaletteFilterChild(t, root, nonce, journey.testName())
		verifyDesktopPaletteFilterArtifacts(t, root, nonce, journey.expectedOffscreenModCount())
		return
	}
	nonce := os.Getenv(desktopPaletteFilterNonceEnv)
	validateDesktopPaletteFilterChild(t, root, nonce)
	desktopPaletteFilterJourneyChild(t, root, nonce, journey)
}

func preflightDesktopPaletteFilterParent(root string) error {
	if err := validateRegistryMissingParentRoot(root); err != nil {
		return fmt.Errorf("validate canonical private root: %w", err)
	}
	if err := preflightDesktopPaletteFilterFixture(root); err != nil {
		return err
	}
	paths := map[string]string{
		"nonce marker":    filepath.Join(root, ".desktop-palette-filter-sandbox"),
		"parent sentinel": filepath.Join(root, "parent-sentinel.txt"),
		"child result":    filepath.Join(root, desktopPaletteFilterResultFile),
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

func validateDesktopPaletteFilterCachePostcondition(root string) error {
	cacheDir := filepath.Join(root, "cache")
	if err := requireHiddenSelectionPathWithin(root, cacheDir); err != nil {
		return fmt.Errorf("cache path containment/symlink check: %w", err)
	}
	info, err := os.Lstat(cacheDir)
	if err != nil {
		return fmt.Errorf("lstat parent-created cache directory %q: %w", cacheDir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm() != 0700 {
		return fmt.Errorf("parent-created cache must remain a real mode-0700 directory at %q: mode=%s", cacheDir, info.Mode())
	}
	if _, err := desktopPaletteOptionalRealDirectory("private fontconfig cache", filepath.Join(cacheDir, "fontconfig")); err != nil {
		return err
	}
	return nil
}

func preflightDesktopPaletteFilterFixture(root string) error {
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
		"server archive": filepath.Join(fixtureRoot, desktopPaletteServerMod+".zip"),
		"client archive": filepath.Join(fixtureRoot, desktopPaletteClientMod+".zip"),
	}
	for _, name := range desktopPaletteOffscreenModNames() {
		archives["offscreen archive "+name] = filepath.Join(fixtureRoot, name+".zip")
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, archives); err != nil {
		return fmt.Errorf("predicted archive paths: %w", err)
	}
	return requireFreshHiddenSelectionRoot(filepath.Join(root, "task-state"))
}

func runDesktopPaletteFilterChild(t *testing.T, root, nonce, testName string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^"+testName+"$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case desktopPaletteFilterRootEnv, desktopPaletteFilterNonceEnv,
			"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "TMPDIR", "TMP", "TEMP":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env,
		"HOME="+filepath.Join(root, "home"), "USERPROFILE="+filepath.Join(root, "home"),
		"XDG_CONFIG_HOME="+filepath.Join(root, "config"), "XDG_DATA_HOME="+filepath.Join(root, "data"),
		"XDG_CACHE_HOME="+filepath.Join(root, "cache"), "XDG_STATE_HOME="+filepath.Join(root, "state"),
		"XDG_RUNTIME_DIR="+filepath.Join(root, "runtime"), "TMPDIR="+filepath.Join(root, "tmp"),
		"TMP="+filepath.Join(root, "tmp"), "TEMP="+filepath.Join(root, "tmp"),
		desktopPaletteFilterRootEnv+"="+root, desktopPaletteFilterNonceEnv+"="+nonce,
	)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded palette-filter child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root palette-filter child failed: %v\n%s", err, output)
	}
}

func validateDesktopPaletteFilterChild(t *testing.T, root, nonce string) {
	t.Helper()
	if err := validateRegistryMissingParentRoot(root); err != nil {
		t.Fatalf("palette-filter child root must be canonical and private: %v", err)
	}
	workingDirectory, err := os.Getwd()
	if err != nil || workingDirectory != root {
		t.Fatalf("palette-filter child working directory=%q, want %q: %v", workingDirectory, root, err)
	}
	markerPath := filepath.Join(root, ".desktop-palette-filter-sandbox")
	markerInfo, err := os.Lstat(markerPath)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 || markerInfo.Mode().Perm() != 0600 {
		t.Fatalf("palette-filter nonce marker must be a regular mode-0600 file: info=%v err=%v", markerInfo, err)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("palette-filter child nonce does not match its parent marker: %v", err)
	}
	sentinelPath := filepath.Join(root, "parent-sentinel.txt")
	sentinelInfo, err := os.Lstat(sentinelPath)
	if err != nil || !sentinelInfo.Mode().IsRegular() || sentinelInfo.Mode()&os.ModeSymlink != 0 || sentinelInfo.Mode().Perm() != 0600 {
		t.Fatalf("palette-filter parent sentinel must be a regular mode-0600 file: info=%v err=%v", sentinelInfo, err)
	}
	sentinel, err := os.ReadFile(sentinelPath)
	if err != nil || string(sentinel) != desktopPaletteFilterSentinel+":"+nonce {
		t.Fatalf("palette-filter parent sentinel does not match nonce: %v", err)
	}
	for key, want := range map[string]string{
		"HOME": filepath.Join(root, "home"), "USERPROFILE": filepath.Join(root, "home"),
		"XDG_CONFIG_HOME": filepath.Join(root, "config"), "XDG_DATA_HOME": filepath.Join(root, "data"),
		"XDG_CACHE_HOME": filepath.Join(root, "cache"), "XDG_STATE_HOME": filepath.Join(root, "state"),
		"XDG_RUNTIME_DIR": filepath.Join(root, "runtime"), "TMPDIR": filepath.Join(root, "tmp"),
		"TMP": filepath.Join(root, "tmp"), "TEMP": filepath.Join(root, "tmp"),
	} {
		if got := os.Getenv(key); got != want {
			t.Fatalf("palette-filter child %s=%q, want %q", key, got, want)
		}
	}
	if err := validateHiddenBulkEnvironment(root); err != nil {
		t.Fatalf("parent-created child environment must be contained, real, private, and empty: %v", err)
	}
	resultPath := filepath.Join(root, desktopPaletteFilterResultFile)
	if err := requireHiddenSelectionPathWithin(root, resultPath); err != nil {
		t.Fatalf("child result path containment before fixture setup: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(resultPath); err != nil {
		t.Fatalf("child result path must be absent before fixture setup: %v", err)
	}
	if err := preflightDesktopPaletteFilterFixture(root); err != nil {
		t.Fatalf("child fixture preflight before backend startup: %v", err)
	}
}

func assertDesktopPaletteFilterSentinel(t *testing.T, path, want string) {
	t.Helper()
	info, statErr := os.Lstat(path)
	contents, readErr := os.ReadFile(path)
	if statErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || readErr != nil || string(contents) != want {
		t.Errorf("parent sentinel after bounded palette-filter child = info %v bytes %q stat %v read %v; want unchanged regular mode-0600 bytes", info, contents, statErr, readErr)
	}
}
