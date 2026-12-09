//go:build e2e && !server

package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/martes/modkeeper/backend/spt"
)

func activationSelectionRecoveryClean(root string) error {
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is not a real recovery root: %v", root, err)
	}
	for _, name := range []string{"staging", "backups"} {
		path := filepath.Join(root, name)
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is not a real recovery directory: %v", path, err)
		}
		entries, err := os.ReadDir(path)
		if err != nil || len(entries) != 0 {
			return fmt.Errorf("%s entries=%v err=%v; want empty", path, entries, err)
		}
	}
	path := filepath.Join(root, "deployment-v2.toml")
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return fmt.Errorf("recovery file %s exists or is unreadable: %v", path, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return fmt.Errorf("read recovery root %q: %w", root, err)
	}
	// Match syncIntentJournalPaths and checkRetiredSyncIntents. Purge recovery
	// uses one fixed journal name and a prefix-only library-root quarantine scan.
	for _, entry := range entries {
		name := entry.Name()
		if name == "sync-intent.toml" || name == ".modkeeper-purge-recovery.toml" || strings.HasPrefix(name, ".mkp-") ||
			(strings.HasPrefix(name, ".sync-intent-op-") && strings.HasSuffix(name, ".toml")) ||
			(strings.HasPrefix(name, ".sync-intent-retired-") && strings.HasSuffix(name, ".toml")) {
			return fmt.Errorf("recovery root %q contains a Sync or purge recovery record %q recognized by deployment recovery", root, name)
		}
	}
	return nil
}

func activationSelectionProtectedPurgeQuarantineClean(fixtureRoot, gameRoot, expectedServerRoot, expectedClientRoot string) error {
	rules, err := spt.Discover(gameRoot)
	if err != nil {
		return fmt.Errorf("discover purge roots for game %q: %w", gameRoot, err)
	}
	serverRoot := filepath.Join(gameRoot, rules.ServerMods)
	clientRoot := filepath.Join(gameRoot, rules.ClientPlugins)
	if filepath.Clean(serverRoot) != filepath.Clean(expectedServerRoot) || filepath.Clean(clientRoot) != filepath.Clean(expectedClientRoot) {
		return fmt.Errorf("discovered purge roots %q/%q differ from preflighted fixture roots %q/%q", serverRoot, clientRoot, expectedServerRoot, expectedClientRoot)
	}
	protectedRoots := []string{serverRoot, clientRoot}
	if filepath.ToSlash(filepath.Clean(rules.ServerMods)) != "SPT/user/mods" {
		protectedRoots = append(protectedRoots, filepath.Join(gameRoot, "SPT", "user", "mods"))
	}
	for _, root := range protectedRoots {
		if err := requireHiddenSelectionPathWithin(fixtureRoot, root); err != nil {
			return fmt.Errorf("protected purge root containment: %w", err)
		}
		info, err := os.Lstat(root)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect protected purge root %q: %w", root, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("protected purge root %q is a symlink", root)
		}
		if !info.IsDir() {
			return fmt.Errorf("protected purge root %q is not a directory", root)
		}
		err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.Type()&os.ModeSymlink != 0 && strings.HasPrefix(entry.Name(), ".mkp-") {
				return fmt.Errorf("protected purge root %q contains orphaned quarantine %q", root, path)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("scan protected purge root %q: %w", root, err)
		}
	}
	return nil
}
