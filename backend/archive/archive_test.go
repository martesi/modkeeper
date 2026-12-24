package archive

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/backend/models"
)

func TestExtractNestedAndRejectTraversalTransactionally(t *testing.T) {
	root := t.TempDir()
	good := filepath.Join(root, "good.zip")
	writeZipEntry(t, good, zip.FileHeader{Name: "nested/mod.dll"}, "ok")
	dest := filepath.Join(root, "out")
	if err := Extract(good, dest); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "nested/mod.dll"))
	if err != nil || string(got) != "ok" {
		t.Fatalf("got %q, %v", got, err)
	}
	bad := filepath.Join(root, "bad.zip")
	writeZipEntry(t, bad, zip.FileHeader{Name: "../escape"}, "no")
	failedDest := filepath.Join(root, "failed")
	if err := Extract(bad, failedDest); err == nil {
		t.Fatal("expected traversal rejection")
	}
	if _, err := os.Stat(failedDest); !os.IsNotExist(err) {
		t.Fatalf("destination changed: %v", err)
	}
}

func TestExtractMalformedAndUnsupportedLeaveDestinationUntouched(t *testing.T) {
	root := t.TempDir()
	bad := filepath.Join(root, "bad.zip")
	if err := os.WriteFile(bad, []byte("not zip"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{bad, filepath.Join(root, "archive.rar")} {
		dest := filepath.Join(root, filepath.Base(path)+"-out")
		err := Extract(path, dest)
		if err == nil {
			t.Fatalf("Extract(%q) succeeded", path)
		}
		var be *models.Error
		if !errors.As(err, &be) {
			t.Fatalf("expected backend error, got %T", err)
		}
		if _, statErr := os.Lstat(dest); !os.IsNotExist(statErr) {
			t.Fatalf("destination changed: %v", statErr)
		}
	}
}

func TestExtractSevenZipFixture(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "out")
	if err := Extract(filepath.Join("testdata", "fixture.7z"), dest); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dest)
	if err != nil || len(entries) == 0 {
		t.Fatalf("fixture extracted no entries: %v", err)
	}
}

func TestExtractArchiveSignature(t *testing.T) {
	root := t.TempDir()
	zipPath := filepath.Join(root, "zip.7z")
	writeZipEntry(t, zipPath, zip.FileHeader{Name: "nested/mod.dll"}, "zip")
	dest := filepath.Join(root, "zip-out")
	if err := Extract(zipPath, dest); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dest, "nested/mod.dll")); err != nil || string(got) != "zip" {
		t.Fatalf("got %q, %v", got, err)
	}

	sevenzipBytes, err := os.ReadFile(filepath.Join("testdata", "fixture.7z"))
	if err != nil {
		t.Fatal(err)
	}
	sevenzipPath := filepath.Join(root, "seven.zip")
	if err := os.WriteFile(sevenzipPath, sevenzipBytes, 0600); err != nil {
		t.Fatal(err)
	}
	dest = filepath.Join(root, "seven-out")
	if err := Extract(sevenzipPath, dest); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dest); err != nil || len(entries) == 0 {
		t.Fatalf("fixture extracted no entries: %v", err)
	}

	unsupported := filepath.Join(root, "seven.rar")
	if err := os.WriteFile(unsupported, sevenzipBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Extract(unsupported, filepath.Join(root, "rar-out")); err == nil {
		t.Fatal("accepted an unsupported archive extension")
	}
}

func TestExtractNormalizedZipPathsRemainContained(t *testing.T) {
	t.Setenv("GODEBUG", "zipinsecurepath=0")
	cases := []struct {
		name string
		mode os.FileMode
	}{
		{name: `..\escape`},
		{name: `nested\..\..\escape`},
		{name: `\escape`},
		{name: `\\host\share\file`},
		{name: `C:\escape`},
		{name: `C:escape`},
		{name: `nested\link`, mode: os.ModeSymlink | 0777},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			input := filepath.Join(root, "bad.zip")
			header := zip.FileHeader{Name: tc.name}
			header.SetMode(tc.mode | 0600)
			writeZipEntry(t, input, header, "escape")
			dest := filepath.Join(root, "out")
			if err := Extract(input, dest); err == nil {
				t.Fatal("accepted unsafe archive entry")
			}
			if _, err := os.Lstat(dest); !os.IsNotExist(err) {
				t.Fatalf("destination changed: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(root, "escape")); !os.IsNotExist(err) {
				t.Fatalf("escaped to parent directory: %v", err)
			}
		})
	}
}

func writeZipEntry(t *testing.T, path string, header zip.FileHeader, body string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	entry, err := w.CreateHeader(&header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
