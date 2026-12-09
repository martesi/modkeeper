//go:build e2e && !server

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

type desktopPaletteFixtureEntry struct {
	Mode      os.FileMode
	Directory bool
	Contents  string
}

func snapshotDesktopPaletteSandbox(root string) (map[string]desktopPaletteFixtureEntry, error) {
	return snapshotDesktopPaletteSandboxWithReadFile(root, os.ReadFile)
}

func snapshotDesktopPaletteSandboxWithReadFile(root string, readFile func(string) ([]byte, error)) (map[string]desktopPaletteFixtureEntry, error) {
	if readFile == nil {
		return nil, fmt.Errorf("sandbox snapshot file reader is nil")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve sandbox root %q: %w", root, err)
	}
	if err := requireDesktopPaletteRealDirectory("sandbox root", rootAbs); err != nil {
		return nil, err
	}
	cacheDir := filepath.Join(rootAbs, "cache")
	fontconfigDir := filepath.Join(cacheDir, "fontconfig")
	cacheExists, err := desktopPaletteOptionalRealDirectory("private XDG cache", cacheDir)
	if err != nil {
		return nil, err
	}
	if cacheExists {
		if _, err := desktopPaletteOptionalRealDirectory("private fontconfig cache", fontconfigDir); err != nil {
			return nil, err
		}
	}
	// Cache directories can materialize between snapshots. Validate them when
	// present, but omit their directory entries so those transitions compare
	// consistently. Cache siblings remain visible; only fontconfig contents are
	// skipped. The parent preflight and postcondition separately protect cache.
	entries := make(map[string]desktopPaletteFixtureEntry)
	err = filepath.WalkDir(rootAbs, func(path string, _ os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("lstat sandbox entry %q: %w", path, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unexpected sandbox symlink %q", path)
		}
		isCacheDirectory := filepath.Clean(path) == cacheDir
		isFontconfigDirectory := filepath.Clean(path) == fontconfigDir
		if isCacheDirectory && !info.IsDir() {
			return fmt.Errorf("private XDG cache %q is not a directory", path)
		}
		if isFontconfigDirectory && !info.IsDir() {
			return fmt.Errorf("private fontconfig cache %q is not a directory", path)
		}
		relative, err := filepath.Rel(rootAbs, path)
		if err != nil {
			return err
		}
		snapshot := desktopPaletteFixtureEntry{Mode: info.Mode().Perm(), Directory: info.IsDir()}
		if !info.IsDir() {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("sandbox entry %q is not a regular file: %s", path, info.Mode())
			}
			contents, err := readFile(path)
			if err != nil {
				return fmt.Errorf("read sandbox file %q: %w", path, err)
			}
			snapshot.Contents = string(contents)
		}
		if !isCacheDirectory && !isFontconfigDirectory {
			entries[relative] = snapshot
		}
		if isFontconfigDirectory {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("snapshot disposable sandbox tree %q: %w", root, err)
	}
	return entries, nil
}

func requireDesktopPaletteRealDirectory(label, path string) error {
	exists, err := desktopPaletteOptionalRealDirectory(label, path)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%s %q does not exist", label, path)
	}
	return nil
}

func desktopPaletteOptionalRealDirectory(label, path string) (bool, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lstat %s %q without following symlinks: %w", label, path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("%s %q is a symlink", label, path)
	}
	if !info.IsDir() {
		return false, fmt.Errorf("%s %q is not a directory", label, path)
	}
	return true, nil
}

func TestDesktopPaletteSandboxSnapshotSkipsOnlyFontconfigContents(t *testing.T) {
	root, fontconfig := newDesktopPaletteSandboxSnapshotFixture(t)
	fixtureFile := filepath.Join(root, "fixture", "config.toml")
	taskStateFile := filepath.Join(root, "task-state", "tasks.json")
	sentinelFile := filepath.Join(root, "parent-sentinel.txt")
	cacheSiblingFile := filepath.Join(root, "cache", "other-cache-data")
	fontconfigFile := filepath.Join(fontconfig, "fonts.conf")
	externalSentinel := filepath.Join(t.TempDir(), "external-sentinel.txt")
	for path, contents := range map[string]string{
		fixtureFile:      "fixture config",
		taskStateFile:    "task state",
		sentinelFile:     "parent sentinel",
		cacheSiblingFile: "cache sibling",
		fontconfigFile:   "runtime fontconfig cache",
		externalSentinel: "external sentinel contents",
	} {
		writeDesktopPaletteSnapshotFile(t, path, contents)
	}
	if err := os.Symlink(externalSentinel, filepath.Join(fontconfig, "external-sentinel-link")); err != nil {
		t.Fatalf("create external sentinel symlink inside private fontconfig cache: %v", err)
	}

	before, readPaths := snapshotDesktopPaletteSandboxWithoutFontconfigReads(t, root, fontconfig, externalSentinel)
	expectedReads := map[string]bool{
		fixtureFile: true, taskStateFile: true, sentinelFile: true, cacheSiblingFile: true,
	}
	for _, path := range readPaths {
		if !expectedReads[path] {
			t.Errorf("snapshot read an unexpected path %q", path)
		}
		delete(expectedReads, path)
	}
	if len(expectedReads) != 0 {
		t.Fatalf("snapshot did not use the injected reader for ordinary files: remaining=%v reads=%v", expectedReads, readPaths)
	}
	for _, path := range []string{
		filepath.Join("fixture", "config.toml"),
		filepath.Join("task-state", "tasks.json"),
		"parent-sentinel.txt",
		filepath.Join("cache", "other-cache-data"),
	} {
		if _, ok := before[path]; !ok {
			t.Errorf("snapshot omitted non-fontconfig path %q", path)
		}
	}
	for _, path := range []string{"cache", filepath.Join("cache", "fontconfig")} {
		if _, exists := before[path]; exists {
			t.Fatalf("snapshot recorded volatile runtime directory %q: %+v", path, before)
		}
	}
	fontconfigContents := filepath.Join("cache", "fontconfig") + string(os.PathSeparator)
	for path := range before {
		if strings.HasPrefix(path, fontconfigContents) {
			t.Fatalf("snapshot unexpectedly included skipped fontconfig content %q", path)
		}
	}
	if before[filepath.Join("fixture", "config.toml")].Contents != "fixture config" ||
		before[filepath.Join("task-state", "tasks.json")].Contents != "task state" ||
		before["parent-sentinel.txt"].Contents != "parent sentinel" ||
		before[filepath.Join("cache", "other-cache-data")].Contents != "cache sibling" {
		t.Fatalf("snapshot did not retain non-fontconfig file contents: %+v", before)
	}

	writeDesktopPaletteSnapshotFile(t, fontconfigFile, "changed fontconfig contents")
	writeDesktopPaletteSnapshotFile(t, filepath.Join(fontconfig, "new-runtime-entry"), "new fontconfig contents")
	writeDesktopPaletteSnapshotFile(t, externalSentinel, "changed external sentinel contents")
	afterFontconfigChanges, err := snapshotDesktopPaletteSandbox(root)
	if err != nil {
		t.Fatalf("snapshot after private fontconfig cache changes: %v", err)
	}
	if !reflect.DeepEqual(before, afterFontconfigChanges) {
		t.Fatalf("fontconfig contents or its external symlink target changed the snapshot: before=%v after=%v", before, afterFontconfigChanges)
	}

	writeDesktopPaletteSnapshotFile(t, cacheSiblingFile, "changed cache sibling")
	afterOtherCacheChange, err := snapshotDesktopPaletteSandbox(root)
	if err != nil {
		t.Fatalf("snapshot after non-fontconfig cache change: %v", err)
	}
	if reflect.DeepEqual(before, afterOtherCacheChange) {
		t.Fatal("snapshot ignored a cache path outside the exact fontconfig directory")
	}
}

func TestDesktopPaletteSandboxSnapshotIgnoresRuntimeDirectoryPresenceTransitions(t *testing.T) {
	t.Run("cache created with fontconfig", func(t *testing.T) {
		root := t.TempDir()
		fixtureFile := filepath.Join(root, "fixture", "config.toml")
		writeDesktopPaletteSnapshotFile(t, fixtureFile, "fixture config")
		externalSentinel := filepath.Join(t.TempDir(), "external-sentinel.txt")
		writeDesktopPaletteSnapshotFile(t, externalSentinel, "external sentinel")
		fontconfig := filepath.Join(root, "cache", "fontconfig")
		before, beforeReads := snapshotDesktopPaletteSandboxWithoutFontconfigReads(t, root, fontconfig, externalSentinel)
		if len(beforeReads) != 1 || beforeReads[0] != fixtureFile {
			t.Fatalf("ordinary-file reads before cache creation = %v; want only %q", beforeReads, fixtureFile)
		}

		writeDesktopPaletteSnapshotFile(t, filepath.Join(fontconfig, "runtime-entry"), "runtime fontconfig data")
		if err := os.Symlink(externalSentinel, filepath.Join(fontconfig, "external-sentinel-link")); err != nil {
			t.Fatalf("create external sentinel symlink in newly created fontconfig directory: %v", err)
		}
		after, afterReads := snapshotDesktopPaletteSandboxWithoutFontconfigReads(t, root, fontconfig, externalSentinel)
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("creating cache/fontconfig runtime directories changed the snapshot: before=%v after=%v", before, after)
		}
		if !reflect.DeepEqual(beforeReads, afterReads) {
			t.Fatalf("fontconfig creation changed ordinary-file reads: before=%v after=%v", beforeReads, afterReads)
		}
	})

	t.Run("fontconfig created under existing cache", func(t *testing.T) {
		root := t.TempDir()
		cache := filepath.Join(root, "cache")
		if err := os.Mkdir(cache, 0700); err != nil {
			t.Fatalf("create private cache directory: %v", err)
		}
		cacheSibling := filepath.Join(cache, "other-cache-data")
		writeDesktopPaletteSnapshotFile(t, cacheSibling, "cache sibling")
		externalSentinel := filepath.Join(t.TempDir(), "external-sentinel.txt")
		writeDesktopPaletteSnapshotFile(t, externalSentinel, "external sentinel")
		fontconfig := filepath.Join(cache, "fontconfig")
		before, beforeReads := snapshotDesktopPaletteSandboxWithoutFontconfigReads(t, root, fontconfig, externalSentinel)
		if len(beforeReads) != 1 || beforeReads[0] != cacheSibling {
			t.Fatalf("ordinary-file reads before fontconfig creation = %v; want only %q", beforeReads, cacheSibling)
		}
		if before[filepath.Join("cache", "other-cache-data")].Contents != "cache sibling" {
			t.Fatalf("snapshot omitted cache sibling data before fontconfig creation: %+v", before)
		}

		writeDesktopPaletteSnapshotFile(t, filepath.Join(fontconfig, "runtime-entry"), "runtime fontconfig data")
		if err := os.Symlink(externalSentinel, filepath.Join(fontconfig, "external-sentinel-link")); err != nil {
			t.Fatalf("create external sentinel symlink in new fontconfig directory: %v", err)
		}
		after, afterReads := snapshotDesktopPaletteSandboxWithoutFontconfigReads(t, root, fontconfig, externalSentinel)
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("creating fontconfig under existing cache changed the snapshot: before=%v after=%v", before, after)
		}
		if !reflect.DeepEqual(beforeReads, afterReads) {
			t.Fatalf("fontconfig creation changed ordinary-file reads: before=%v after=%v", beforeReads, afterReads)
		}
	})
}

func TestDesktopPaletteSandboxSnapshotRejectsSymlinksOutsideFontconfig(t *testing.T) {
	externalSentinel := filepath.Join(t.TempDir(), "external-sentinel.txt")
	writeDesktopPaletteSnapshotFile(t, externalSentinel, "do not follow")
	for _, location := range []string{"fixture", "task-state", "root", "cache-sibling"} {
		t.Run(location, func(t *testing.T) {
			root, _ := newDesktopPaletteSandboxSnapshotFixture(t)
			link := filepath.Join(root, "outside-link")
			switch location {
			case "fixture":
				link = filepath.Join(root, "fixture", "outside-link")
			case "task-state":
				link = filepath.Join(root, "task-state", "outside-link")
			case "cache-sibling":
				link = filepath.Join(root, "cache", "outside-link")
			}
			if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
				t.Fatalf("create symlink parent %q: %v", filepath.Dir(link), err)
			}
			if err := os.Symlink(externalSentinel, link); err != nil {
				t.Fatalf("create external symlink at %q: %v", link, err)
			}
			if _, err := snapshotDesktopPaletteSandbox(root); err == nil || !strings.Contains(strings.ToLower(err.Error()), "symlink") {
				t.Fatalf("snapshot error for symlink at %s = %v; want symlink rejection", location, err)
			}
		})
	}
}

func TestDesktopPaletteSandboxSnapshotRejectsCacheOrFontconfigSymlinks(t *testing.T) {
	t.Run("cache parent", func(t *testing.T) {
		root := t.TempDir()
		externalCache := t.TempDir()
		if err := os.Mkdir(filepath.Join(externalCache, "fontconfig"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(externalCache, filepath.Join(root, "cache")); err != nil {
			t.Fatalf("create cache-parent symlink: %v", err)
		}
		if _, err := snapshotDesktopPaletteSandbox(root); err == nil || !strings.Contains(strings.ToLower(err.Error()), "symlink") {
			t.Fatalf("snapshot error for cache-parent symlink = %v; want symlink rejection", err)
		}
	})

	t.Run("fontconfig directory", func(t *testing.T) {
		root := t.TempDir()
		cache := filepath.Join(root, "cache")
		if err := os.Mkdir(cache, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(t.TempDir(), filepath.Join(cache, "fontconfig")); err != nil {
			t.Fatalf("create fontconfig-directory symlink: %v", err)
		}
		if _, err := snapshotDesktopPaletteSandbox(root); err == nil || !strings.Contains(strings.ToLower(err.Error()), "symlink") {
			t.Fatalf("snapshot error for fontconfig-directory symlink = %v; want symlink rejection", err)
		}
	})
}

func TestDesktopPaletteSandboxSnapshotRejectsRootSymlink(t *testing.T) {
	target, _ := newDesktopPaletteSandboxSnapshotFixture(t)
	link := filepath.Join(t.TempDir(), "sandbox-link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("create sandbox-root symlink: %v", err)
	}
	if _, err := snapshotDesktopPaletteSandbox(link); err == nil || !strings.Contains(strings.ToLower(err.Error()), "symlink") {
		t.Fatalf("snapshot error for sandbox-root symlink = %v; want symlink rejection", err)
	}
}

func TestDesktopPaletteSandboxSnapshotRejectsNonDirectoryCachePaths(t *testing.T) {
	t.Run("cache file", func(t *testing.T) {
		root := t.TempDir()
		writeDesktopPaletteSnapshotFile(t, filepath.Join(root, "cache"), "not a directory")
		if _, err := snapshotDesktopPaletteSandbox(root); err == nil || !strings.Contains(strings.ToLower(err.Error()), "not a directory") {
			t.Fatalf("snapshot error for cache file = %v; want non-directory rejection", err)
		}
	})

	t.Run("fontconfig file", func(t *testing.T) {
		root := t.TempDir()
		cache := filepath.Join(root, "cache")
		if err := os.Mkdir(cache, 0700); err != nil {
			t.Fatalf("create private cache directory: %v", err)
		}
		writeDesktopPaletteSnapshotFile(t, filepath.Join(cache, "fontconfig"), "not a directory")
		if _, err := snapshotDesktopPaletteSandbox(root); err == nil || !strings.Contains(strings.ToLower(err.Error()), "not a directory") {
			t.Fatalf("snapshot error for fontconfig file = %v; want non-directory rejection", err)
		}
	})
}

func TestDesktopPaletteExactFocusDoesNotInheritAncestorFocus(t *testing.T) {
	nodes := []ui.AccessInfo{
		{Name: "mod.target", Focused: false},
		{Name: "library.list", Focused: true},
	}
	if desktopPaletteExactFocus(nodes, "mod.target") {
		t.Fatal("a focused ancestor incorrectly counted as exact focus on the Library row")
	}
	nodes[0].Focused = true
	if !desktopPaletteExactFocus(nodes, "mod.target") {
		t.Fatal("the exact focused Library row was not recognized")
	}
}

func newDesktopPaletteSandboxSnapshotFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	fontconfig := filepath.Join(root, "cache", "fontconfig")
	if err := os.MkdirAll(fontconfig, 0700); err != nil {
		t.Fatalf("create private cache/fontconfig directories: %v", err)
	}
	return root, fontconfig
}

func writeDesktopPaletteSnapshotFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatalf("create sandbox snapshot fixture parent %q: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatalf("write sandbox snapshot fixture %q: %v", path, err)
	}
}

func snapshotDesktopPaletteSandboxWithoutFontconfigReads(t *testing.T, root, fontconfig, externalSentinel string) (map[string]desktopPaletteFixtureEntry, []string) {
	t.Helper()
	var readPaths []string
	fontconfigReadPrefix := filepath.Clean(fontconfig) + string(os.PathSeparator)
	entries, err := snapshotDesktopPaletteSandboxWithReadFile(root, func(path string) ([]byte, error) {
		readPaths = append(readPaths, path)
		if path == externalSentinel || strings.HasPrefix(filepath.Clean(path), fontconfigReadPrefix) {
			return nil, fmt.Errorf("snapshot attempted to read skipped fontconfig path %q", path)
		}
		return os.ReadFile(path)
	})
	if err != nil {
		t.Fatalf("snapshot sandbox without reading fontconfig contents: %v", err)
	}
	return entries, readPaths
}
