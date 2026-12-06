//go:build e2e && !server

package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type settingsInstallTreeSnapshot struct {
	directories map[string]struct{}
	files       map[string][]byte
}

func settingsInstallSymlinkCasePaths(f settingsInstallSafetyFixture, fixtureRoot, sourceKind string) (source, root, linkPath, rejectionPath string) {
	switch sourceKind {
	case "config":
		source = filepath.Join(fixtureRoot, "config")
		return source, fixtureRoot, source, filepath.Join(source, "config.toml")
	case "mods":
		source = filepath.Join(f.libraryRoot, "mods")
		return source, f.libraryRoot, source, source
	case "payload":
		installed := filepath.Join(f.libraryRoot, "mods", settingsInstallModID)
		source = filepath.Join(installed, "SPT", "user", "mods", settingsInstallModID)
		return source, installed, source, source
	default:
		return "", "", "", ""
	}
}

func copySettingsInstallTree(t *testing.T, source, destination string) settingsInstallTreeSnapshot {
	t.Helper()
	snapshot := readSettingsInstallTree(t, source)
	if len(snapshot.files) == 0 {
		t.Fatalf("source tree %q has no regular files", source)
	}
	if err := os.Mkdir(destination, 0700); err != nil {
		t.Fatalf("create outside copy %q: %v", destination, err)
	}
	directories := make([]string, 0, len(snapshot.directories))
	for rel := range snapshot.directories {
		directories = append(directories, rel)
	}
	sort.Strings(directories)
	for _, rel := range directories {
		if err := os.Mkdir(filepath.Join(destination, rel), 0700); err != nil {
			t.Fatalf("copy directory %q: %v", rel, err)
		}
	}
	for rel, contents := range snapshot.files {
		if err := os.WriteFile(filepath.Join(destination, rel), contents, 0600); err != nil {
			t.Fatalf("copy regular fixture file %q: %v", rel, err)
		}
	}
	assertSettingsInstallTreeUnchanged(t, destination, snapshot)
	return snapshot
}

func readSettingsInstallTree(t *testing.T, root string) settingsInstallTreeSnapshot {
	t.Helper()
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("tree root is not a real directory: %q: %v", root, err)
	}
	const maxEntries = 128
	const maxBytes int64 = 1 << 20
	snapshot := settingsInstallTreeSnapshot{
		directories: make(map[string]struct{}),
		files:       make(map[string][]byte),
	}
	entries := 0
	var totalBytes int64
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		entries++
		if entries > maxEntries {
			return fmt.Errorf("tree exceeds %d entries", maxEntries)
		}
		if path == root {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("tree contains symlink %q", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("tree path escapes root: %q", path)
		}
		if info.IsDir() {
			snapshot.directories[rel] = struct{}{}
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("tree contains non-regular file %q", path)
		}
		if info.Size() < 0 || info.Size() > maxBytes-totalBytes {
			return fmt.Errorf("tree exceeds %d regular-file bytes", maxBytes)
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		contents, readErr := io.ReadAll(io.LimitReader(file, int64(maxBytes-totalBytes)+1))
		closeErr := file.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		if int64(len(contents)) > maxBytes-totalBytes {
			return fmt.Errorf("tree exceeds %d regular-file bytes", maxBytes)
		}
		totalBytes += int64(len(contents))
		snapshot.files[rel] = contents
		return nil
	})
	if err != nil {
		t.Fatalf("read bounded regular-file tree %q: %v", root, err)
	}
	return snapshot
}

func assertSettingsInstallTreeUnchanged(t *testing.T, path string, expected settingsInstallTreeSnapshot) {
	t.Helper()
	actual := readSettingsInstallTree(t, path)
	if len(actual.files) != len(expected.files) || len(actual.directories) != len(expected.directories) {
		t.Fatalf("tree %q entry counts changed: files=%d/%d directories=%d/%d", path, len(actual.files), len(expected.files), len(actual.directories), len(expected.directories))
	}
	for rel := range expected.directories {
		if _, ok := actual.directories[rel]; !ok {
			t.Fatalf("tree %q directory %q changed", path, rel)
		}
	}
	for rel, want := range expected.files {
		got, ok := actual.files[rel]
		if !ok || !bytes.Equal(got, want) {
			t.Fatalf("tree %q file %q changed: got=%q exists=%t want=%q", path, rel, got, ok, want)
		}
	}
}

func assertSettingsInstallExternalSentinelUnchanged(t *testing.T, path string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "must remain unchanged" {
		t.Fatalf("external sentinel changed: %q, %v", got, err)
	}
}

func createSettingsInstallSymlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		var linkErr *os.LinkError
		if errors.As(err, &linkErr) && (errors.Is(err, fs.ErrPermission) || isSettingsInstallSymlinkUnsupported(err)) {
			t.Skipf("symlinks are unsupported in this environment: %v", err)
		}
		t.Fatalf("create symlink %q -> %q: %v", link, target, err)
	}
}

func isSettingsInstallSymlinkUnsupported(err error) bool {
	message := strings.ToLower(err.Error())
	for _, unsupported := range []string{"not supported", "operation not permitted", "privilege is not held", "function not implemented"} {
		if strings.Contains(message, unsupported) {
			return true
		}
	}
	return false
}
