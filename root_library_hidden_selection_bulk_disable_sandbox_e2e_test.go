//go:build e2e && !server

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHiddenBulkEnvironmentSetupContract(t *testing.T) {
	t.Run("accept parent-created private empty directories", func(t *testing.T) {
		root := newPrivateE2ERoot(t, "library-hidden-bulk-contract-")
		if err := createHiddenBulkEnvironment(root); err != nil {
			t.Fatalf("create valid parent-owned child environment: %v", err)
		}
		if err := validateHiddenBulkEnvironment(root); err != nil {
			t.Fatalf("child rejected valid parent-created environment: %v", err)
		}
	})

	t.Run("reject nonempty parent-created directory", func(t *testing.T) {
		root := newPrivateE2ERoot(t, "library-hidden-bulk-contract-")
		if err := createHiddenBulkEnvironment(root); err != nil {
			t.Fatalf("create valid parent-owned child environment: %v", err)
		}
		unexpected := filepath.Join(hiddenBulkEnvironmentPaths(root)["cache home"], "unexpected.txt")
		if err := os.WriteFile(unexpected, []byte("unexpected child state"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := validateHiddenBulkEnvironment(root); err == nil || !strings.Contains(err.Error(), "must be empty") {
			t.Fatalf("nonempty child environment validation error=%v; want empty-directory rejection", err)
		}
	})

	t.Run("reject symlinked parent-created directory without touching target", func(t *testing.T) {
		root := newPrivateE2ERoot(t, "library-hidden-bulk-contract-")
		if err := createHiddenBulkEnvironment(root); err != nil {
			t.Fatalf("create valid parent-owned child environment: %v", err)
		}
		outside := t.TempDir()
		const sentinel = "environment symlink target must remain unchanged"
		sentinelPath := filepath.Join(outside, "sentinel.txt")
		if err := os.WriteFile(sentinelPath, []byte(sentinel), 0600); err != nil {
			t.Fatal(err)
		}
		linkPath := hiddenBulkEnvironmentPaths(root)["cache home"]
		if err := os.Remove(linkPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, linkPath); err != nil {
			t.Fatal(err)
		}
		if err := validateHiddenBulkEnvironment(root); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("symlinked child environment validation error=%v; want symlink rejection", err)
		}
		if contents, err := os.ReadFile(sentinelPath); err != nil || string(contents) != sentinel {
			t.Fatalf("external environment sentinel after rejected preflight=%q err=%v; want unchanged", contents, err)
		}
	})
}
