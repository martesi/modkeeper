package backend

import (
	"bytes"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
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

func TestHostImportReadDiagnosticKeepsErrnoButNotPath(t *testing.T) {
	var logged bytes.Buffer
	prior := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(prior) })
	const private = "/private/testing/secret"
	for _, cause := range []error{fs.ErrNotExist, fs.ErrPermission, syscall.ENOTDIR} {
		_ = hostImportReadError("list test host folder", "cannot read directory", &fs.PathError{Op: "open", Path: private, Err: cause})
	}
	if strings.Contains(logged.String(), "list test host folder") {
		t.Fatalf("expected folder error reached diagnostics: %q", logged.String())
	}
	clientErr := hostImportReadError("list test host folder", "cannot read directory", &fs.PathError{Op: "open", Path: private, Err: syscall.EIO})
	if got := logged.String(); !strings.Contains(got, "list test host folder") || !strings.Contains(got, "errno=") || strings.Contains(got, private) {
		t.Fatalf("unexpected folder error lost its cause or leaked the path: %q", got)
	}
	if strings.Contains(clientErr.Error(), private) {
		t.Fatalf("client error leaked the path: %q", clientErr)
	}
}
