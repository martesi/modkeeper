package backend

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"
)

func TestHostImportStartsHomeAndCanBrowseItsParent(t *testing.T) {
	parent := t.TempDir()
	home := filepath.Join(parent, "home")
	if err := os.MkdirAll(filepath.Join(home, "mods"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.WriteFile(filepath.Join(home, "sample.zip"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "private.txt"), []byte("not a mod"), 0600); err != nil {
		t.Fatal(err)
	}
	root, current, entries, err := (&App{}).ListHostImportDirectory("")
	if err != nil {
		t.Fatal(err)
	}
	if got := filepath.Clean(filepath.FromSlash(path.Join(root, current))); got != home {
		t.Fatalf("starts at %q, want %q", got, home)
	}
	if !slices.Equal(entries, []DirectoryEntry{{Name: "mods", IsDir: true}, {Name: "sample.zip"}}) {
		t.Fatalf("unexpected entries: %+v", entries)
	}
	_, _, entries, err = (&App{}).ListHostImportDirectory(path.Dir(current))
	if err != nil || !slices.Contains(entries, DirectoryEntry{Name: "home", IsDir: true}) {
		t.Fatalf("home absent from parent: %+v, err=%v", entries, err)
	}
}
