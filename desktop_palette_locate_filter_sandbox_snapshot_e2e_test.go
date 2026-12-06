//go:build e2e && !server

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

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

	before, err := snapshotDesktopPaletteSandbox(root)
	if err != nil {
		t.Fatalf("snapshot private sandbox with fontconfig runtime symlink: %v", err)
	}
	for _, path := range []string{
		"cache",
		filepath.Join("cache", "fontconfig"),
		filepath.Join("fixture", "config.toml"),
		filepath.Join("task-state", "tasks.json"),
		"parent-sentinel.txt",
		filepath.Join("cache", "other-cache-data"),
	} {
		if _, ok := before[path]; !ok {
			t.Errorf("snapshot omitted non-fontconfig path %q", path)
		}
	}
	if !before["cache"].Directory || !before[filepath.Join("cache", "fontconfig")].Directory {
		t.Fatal("snapshot must retain the real cache and fontconfig directories")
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
