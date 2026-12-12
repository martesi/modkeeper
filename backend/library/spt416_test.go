package library

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/backend/deployment"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/testenv"
)

func TestSPTPackageLayoutsInstallSyncAndRemove(t *testing.T) {
	for _, tc := range []struct {
		name, game, version, pack, input string
		client                           bool
	}{
		{"4.0 legacy ZIP", "SPT", "4.0.13", "SPT", "zip", false},
		{"4.1 runtime ZIP", "SPT_Runtime", "4.1.6", "SPT_Runtime", "zip", true},
		{"5.0 legacy ZIP", "SPT_Runtime", "5.0.0", "SPT", "zip", true},
		{"5.0 combined runtime ZIP", "SPT_Runtime", "5.0.0", "SPT_Runtime", "zip", true},
		{"5.0 server-only runtime ZIP", "SPT_Runtime", "5.0.0", "SPT_Runtime", "zip", false},
		{"5.0 server-only runtime folder", "SPT_Runtime", "5.0.0", "SPT_Runtime", "folder", false},
		{"5.0 server-only runtime host folder", "SPT_Runtime", "5.0.0", "SPT_Runtime", "host", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := testenv.New(t)
			if tc.game != "SPT" {
				if err := os.RemoveAll(filepath.Join(env.GameRoot, "SPT")); err != nil {
					t.Fatal(err)
				}
				env.WriteServerExe(tc.game)
			}
			testenv.WriteTree(t, env.GameRoot, map[string]string{
				tc.game + "/SPT.Server.deps.json":        `{"runtimeTarget":{"name":"net10/win-x64"},"targets":{"net10/win-x64":{"SPT.Server/` + tc.version + `-RELEASE":{}}}}`,
				tc.game + "/user/mods/Unmanaged/mod.dll": "keep",
			})
			svc, err := New(filepath.Join(env.Root, "config.toml"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := deployment.CloseLiveDeploymentStates(); err != nil {
					t.Error(err)
				}
			})
			libRoot := filepath.Join(env.Root, "library")
			if err := svc.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &libRoot}); err != nil {
				t.Fatal(err)
			}
			if got := svc.active.manifest.SPTVersion; got != tc.version {
				t.Fatalf("library SPT version = %s, want %s", got, tc.version)
			}
			id := svc.active.manifest.ID
			const serverMod = "/user/mods/FixtureMod/server.dll"
			const clientMod = "BepInEx/plugins/FixtureMod/client.dll"
			files := map[string]string{tc.pack + serverMod: "server fixture"}
			targets := map[string]string{tc.game + serverMod: "server fixture"}
			wantType := models.ModTypeServer
			if tc.client {
				files[clientMod], targets[clientMod], wantType = "client fixture", "client fixture", models.ModTypeBoth
			}
			source := filepath.Join(env.Root, "fixture")
			if tc.input == "zip" {
				source += ".zip"
				writeSPTPackageZIP(t, source, files)
			} else {
				testenv.WriteTree(t, source, files)
			}
			input := models.InstallModArchivesInput{TaskID: "install", LibraryID: id, ArchivePaths: []string{source}}
			if tc.input == "host" {
				input.ArchivePaths = []string{filepath.Base(source)}
				_, err = svc.InstallHostModPaths(input, env.Root)
			} else {
				_, err = svc.InstallModArchives(input, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			svc.Wait()
			mods := svc.active.manifest.Mods
			if len(mods) != 1 {
				t.Fatalf("installed mods = %+v, want one %s mod", mods, wantType)
			}
			var modID string
			for key, mod := range mods {
				if mod.Type != wantType || !mod.Enabled {
					t.Fatalf("installed mod = %+v, want enabled %s", mod, wantType)
				}
				modID = key
			}
			sync := func(task string) {
				t.Helper()
				if _, err := svc.SyncMods(models.SyncModsInput{TaskID: task, LibraryID: id}, nil); err != nil {
					t.Fatal(err)
				}
				svc.Wait()
			}
			sync("sync")
			sync("resync")
			for path, expected := range targets {
				assertSPTPackageFile(t, filepath.Join(env.GameRoot, path), expected)
			}
			if tc.game != tc.pack {
				if _, err := os.Lstat(filepath.Join(env.GameRoot, tc.pack+serverMod)); !os.IsNotExist(err) {
					t.Fatalf("deployed under the package root: %v", err)
				}
			}
			if err := svc.BulkUpdateMods(models.BulkUpdateModsInput{LibraryID: id, ModIDs: []string{modID}, Action: models.BulkActionDelete}); err != nil {
				t.Fatal(err)
			}
			sync("remove")
			for path := range targets {
				if _, err := os.Lstat(filepath.Join(env.GameRoot, filepath.Dir(path))); !os.IsNotExist(err) {
					t.Fatalf("deployed folder remained after removal: %s (%v)", path, err)
				}
			}
			assertSPTPackageFile(t, filepath.Join(env.GameRoot, tc.game, "user", "mods", "Unmanaged", "mod.dll"), "keep")
			if _, err := os.Stat(source); err != nil {
				t.Fatalf("import removed the source: %v", err)
			}
			if tc.input != "zip" {
				assertSPTPackageFile(t, filepath.Join(source, tc.pack+serverMod), "server fixture")
			}
		})
	}
}

func assertSPTPackageFile(t *testing.T, path, expected string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != expected {
		t.Fatalf("%s: got %q (%v), want %q", path, got, err, expected)
	}
}

func writeSPTPackageZIP(t *testing.T, path string, files map[string]string) {
	t.Helper()
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for name, payload := range files {
		w, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(payload)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}
