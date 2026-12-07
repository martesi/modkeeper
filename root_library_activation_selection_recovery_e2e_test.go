//go:build e2e && !server

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	// Match syncIntentJournalPaths and checkRetiredSyncIntents:
	// the canonical journal is always scanned; operation and retired records
	// are scanned by their exact prefix/suffix pairs, without token validation.
	for _, entry := range entries {
		name := entry.Name()
		if name == "sync-intent.toml" ||
			(strings.HasPrefix(name, ".sync-intent-op-") && strings.HasSuffix(name, ".toml")) ||
			(strings.HasPrefix(name, ".sync-intent-retired-") && strings.HasSuffix(name, ".toml")) {
			return fmt.Errorf("recovery root %q contains a Sync intent record %q recognized by deployment recovery", root, name)
		}
	}
	return nil
}
