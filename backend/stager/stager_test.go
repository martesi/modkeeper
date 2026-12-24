package stager

import (
	"os"
	"path/filepath"
	"testing"
)

type running struct{ yes bool }

func (r running) IsRunning([]string) bool { return r.yes }

func TestCleanUpIdempotentAndNeverDeletesArchive(t *testing.T) {
	root := t.TempDir()
	archive := filepath.Join(root, "source.zip")
	if err := os.WriteFile(archive, []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := CleanUp(true, archive); err == nil {
		t.Fatal("accepted archive as staging directory")
	}
	if _, err := os.Stat(archive); err != nil {
		t.Fatal("source archive removed")
	}
	stage := filepath.Join(root, "staging")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	if err := CleanUp(true, stage); err != nil {
		t.Fatal(err)
	}
	if err := CleanUp(true, stage); err != nil {
		t.Fatal(err)
	}
}

// These packages store empty backslash-terminated directory entries with no
// directory attribute; zip.FileInfo alone reports them as regular files.
func TestResolveZipWithBackslashEntries(t *testing.T) {
	t.Setenv("GODEBUG", "zipinsecurepath=0")
	for _, ext := range []string{".zip", ".7z"} {
		t.Run(ext, func(t *testing.T) {
			staging := t.TempDir()
			input := filepath.Join(t.TempDir(), "example"+ext)
			writeZip(t, input, map[string]string{
				`BepInEx\plugins\`:                           "",
				`BepInEx\plugins\example.dll`:                "plugin",
				`SPT_Runtime\user\mods\`:                     "",
				`SPT_Runtime\user\mods\example\package.json`: `{"name":"example","version":"1.0.0"}`,
			})
			staged, err := Resolve([]string{input}, staging, "SPT_Runtime/user/mods", "BepInEx/plugins", nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(staged) != 1 || staged[0].Name != "example" {
				t.Fatalf("unexpected staged mods: %+v", staged)
			}
			if got, err := os.ReadFile(filepath.Join(staged[0].Root, "BepInEx", "plugins", "example.dll")); err != nil || string(got) != "plugin" {
				t.Fatalf("got %q, %v", got, err)
			}
			if got, err := os.ReadFile(filepath.Join(staged[0].Root, "SPT_Runtime", "user", "mods", "example", "package.json")); err != nil || len(got) == 0 {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}
