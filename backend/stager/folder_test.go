package stager

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveHostFolderUsesArchiveLayoutAndLeavesSourceUntouched(t *testing.T) {
	importRoot := t.TempDir()
	staging := t.TempDir()
	source := filepath.Join(importRoot, "fixture")
	mod := filepath.Join(source, "SPT", "user", "mods", "fixture")
	if err := os.MkdirAll(mod, 0700); err != nil {
		t.Fatal(err)
	}
	sourceFile := filepath.Join(mod, "index.js")
	if err := os.WriteFile(sourceFile, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	staged, err := ResolveHostPath(importRoot, "fixture", staging, "SPT/user/mods", "BepInEx/plugins")
	if err != nil {
		t.Fatal(err)
	}
	if len(staged) != 1 || staged[0].FS.ID == "" || staged[0].FS.ModType != "server" || !staged[0].IsStaging {
		t.Fatalf("unexpected staged mod: %+v", staged)
	}
	if err := CleanUp(staged[0].IsStaging, staged[0].Root); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(sourceFile); err != nil || string(got) != "fixture" {
		t.Fatalf("source changed: %q, %v", got, err)
	}
	if _, err := ResolveHostPath(importRoot, "../fixture", staging, "SPT/user/mods", "BepInEx/plugins"); err == nil {
		t.Fatal("relative path escaped the import root")
	}
}
