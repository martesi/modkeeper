package stager

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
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
	staged, err := ResolveHostPath(context.Background(), importRoot, "fixture", staging, "SPT/user/mods", "BepInEx/plugins")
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
	if _, err := ResolveHostPath(context.Background(), importRoot, "../fixture", staging, "SPT/user/mods", "BepInEx/plugins"); err == nil {
		t.Fatal("relative path escaped the import root")
	}
}

func TestFolderPreflightRejectsUnknownLayoutBeforeCopy(t *testing.T) {
	parent := t.TempDir()
	source := filepath.Join(parent, "not-a-mod")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "data"), []byte("not a mod"), 0600); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "stage")
	if err := stagePath(context.Background(), nil, source, destination, "SPT/user/mods", "BepInEx/plugins"); err == nil {
		t.Fatal("unsupported folder was accepted")
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("unsupported folder reached the copy phase: %v", err)
	}
}

func TestFolderCopyReaderStopsAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	folder := contextFS{ctx: ctx, root: fstest.MapFS{"data": {Data: []byte("fixture")}}}
	file, err := folder.Open("data")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if n, err := file.Read(make([]byte, 1)); n != 1 || err != nil {
		t.Fatalf("uncancelled read = %d, %v", n, err)
	}
	cancel()
	if n, err := file.Read(make([]byte, 1)); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("read after cancellation = %d, %v", n, err)
	}
	if _, err := folder.ReadDir("."); !errors.Is(err, context.Canceled) {
		t.Fatalf("directory read after cancellation = %v", err)
	}
}
