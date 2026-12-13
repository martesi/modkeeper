package library

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/backend/models"
)

func TestForgeMatchPersistenceFailureLeavesPriorRecordAndDirtyState(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		dirty bool
	}{
		{name: "clean local install"},
		{name: "dirty existing match", dirty: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s, env := newServiceFixture(t)
			lib := createFixtureLibrary(t, s, env)
			installTestArchive(t, s, "rollback-fixture", writeInstallTestArchive(t, "RollbackMod", "unchanged payload"))
			var modID string
			var prior models.Mod
			for id, installed := range lib.manifest.Mods {
				modID, prior = id, installed
			}
			if modID == "" || len(lib.manifest.Mods) != 1 {
				t.Fatal("fixture did not install one mod")
			}
			payload := filepath.Join(lib.ModsDir, modID, "SPT", "user", "mods", "RollbackMod", "version")
			assertFileContents(t, payload, "unchanged payload")

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/mod/181":
					fmt.Fprint(w, `{"data":{"id":181,"guid":"previous-guid","name":"Fixture previous match"}}`)
				case "/mod/181/versions":
					fmt.Fprint(w, `{"data":[{"id":182,"version":"1.0.0","link":"https://example.invalid/old.zip","content_length":23}]}`)
				case "/mod/191":
					fmt.Fprint(w, `{"data":{"id":191,"guid":"next-guid","name":"Fixture attempted match"}}`)
				case "/mod/191/versions":
					fmt.Fprint(w, `{"data":[{"id":192,"version":"2.0.0","link":"https://example.invalid/next.zip","content_length":42}]}`)
				default:
					t.Errorf("unexpected Forge request %q", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)
			forgeService := forge.NewService(nil, s.ActiveSPTVersion)
			forgeService.BaseURL, forgeService.Hooks = server.URL, s.ForgeInstallHooks()
			match := func(item, version uint64) error {
				t.Helper()
				_, err := forgeService.MatchInstalledMod(models.ForgeMatchInstalledModInput{
					LibraryID: lib.manifest.ID, InstalledModID: modID, Kind: models.ForgeKindMod,
					ItemID: item, VersionID: version,
				})
				return err
			}
			if scenario.dirty {
				if err := match(181, 182); err != nil {
					t.Fatal(err)
				}
				prior = lib.manifest.Mods[modID]
			}
			lib.manifest.IsDirty = scenario.dirty
			if err := lib.Persist(); err != nil {
				t.Fatal(err)
			}

			// A directory at the destination makes manifest replacement fail
			// even when tests run with privileges that bypass chmod.
			manifestPath := filepath.Join(lib.Root, "manifest.toml")
			backup := manifestPath + ".test-backup"
			if err := os.Rename(manifestPath, backup); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(manifestPath, 0700); err != nil {
				t.Fatal(err)
			}
			err := match(191, 192)
			if err := os.Remove(manifestPath); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(backup, manifestPath); err != nil {
				t.Fatal(err)
			}
			if err == nil || !strings.Contains(err.Error(), "save manifest.toml") {
				t.Fatalf("expected manifest replacement failure, got %v", err)
			}

			assertPrior := func(label string, state *Library) {
				t.Helper()
				got, ok := state.manifest.Mods[modID]
				if !ok || !reflect.DeepEqual(got, prior) {
					t.Errorf("%s changed previous Match record: source %q, Forge ID %v", label, got.Source, got.ForgeID)
				}
				if got := state.manifest.IsDirty; got != scenario.dirty {
					t.Errorf("%s dirty=%t; want %t", label, got, scenario.dirty)
				}
			}
			assertPrior("running service after failed Match", lib)
			reopened, err := Load(lib.Root)
			if err != nil {
				t.Fatal(err)
			}
			assertPrior("reopen before an unrelated save", reopened)

			if err := s.RenameLibrary(lib.manifest.ID, "Unrelated successful save"); err != nil {
				t.Fatal(err)
			}
			reopened, err = Load(lib.Root)
			if err != nil {
				t.Fatal(err)
			}
			if reopened.manifest.Name != "Unrelated successful save" {
				t.Fatal("unrelated save did not persist, so rollback was not proven")
			}
			assertPrior("reopen after an unrelated save", reopened)
			assertFileContents(t, payload, "unchanged payload")
		})
	}
}
