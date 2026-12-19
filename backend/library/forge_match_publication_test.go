package library

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/backend/models"
)

func TestForgeMatchDirectorySyncFailureDistinguishesPublication(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		fail      int
		published bool
	}{
		{name: "cache sync before manifest publication", fail: 1},
		{name: "manifest sync after publication", fail: 2, published: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s, env := newServiceFixture(t)
			lib := createFixtureLibrary(t, s, env)
			installTestArchive(t, s, "publication-fixture", writeInstallTestArchive(t, "PublicationMod", "original bytes"))
			var prior models.Mod
			if len(lib.manifest.Mods) != 1 {
				t.Fatal("fixture must contain exactly one installed mod")
			}
			for _, mod := range lib.manifest.Mods {
				prior = mod
			}
			lib.manifest.IsDirty = false
			if err := lib.Persist(); err != nil {
				t.Fatal(err)
			}
			manifestPath := filepath.Join(lib.Root, "manifest.toml")
			original, err := os.ReadFile(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			input := forge.ForgeMatchInstalledModInput{
				LibraryID: lib.manifest.ID, InstalledModID: prior.ID, Kind: models.ForgeKindMod, ItemID: 151, VersionID: 152,
			}
			metadata := forge.InstallMetadata{Kind: "mod", ForgeID: 151, VersionID: 152, ForgeGUID: "synthetic-publication-guid", Version: "1.5.2", CachedAt: "2026-01-01T00:00:00Z"}
			fault := errors.New("synthetic directory fsync failure")
			calls := 0
			err = s.applyForgeMatchWithDirSync(input, metadata, nil, func(dir string) error {
				calls++
				if calls != scenario.fail {
					return syncLibraryDir(dir)
				}
				visible, readErr := os.ReadFile(manifestPath)
				if readErr != nil || bytes.Equal(visible, original) == scenario.published {
					t.Errorf("wrong manifest bytes at the directory fsync boundary: %v", readErr)
				}
				return fault
			})
			if err == nil || calls != scenario.fail {
				t.Fatalf("expected fault on sync %d; calls=%d err=%v", scenario.fail, calls, err)
			}
			var coded *models.Error
			unconfirmed := errors.As(err, &coded) && coded.Code == models.ForgeMatchDurabilityUnconfirmed
			if unconfirmed != scenario.published || !scenario.published && !errors.Is(err, fault) {
				t.Fatalf("incorrect publication outcome: %v", err)
			}
			got := lib.manifest.Mods[prior.ID]
			if scenario.published {
				if got.ForgeGUID == nil || *got.ForgeGUID != metadata.ForgeGUID || got.ForgeVersionID == nil ||
					*got.ForgeVersionID != metadata.VersionID || got.Source != models.ModSourceForge || !lib.manifest.IsDirty {
					t.Fatalf("published Match was reverted live: %+v", got)
				}
			} else if !reflect.DeepEqual(got, prior) || lib.manifest.IsDirty {
				t.Fatalf("pre-publication error leaked live state: %+v", got)
			}
			assertVisible := func() {
				t.Helper()
				reopen, err := Load(lib.Root)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(reopen.manifest.Mods[prior.ID], got) || reopen.manifest.IsDirty != lib.manifest.IsDirty {
					t.Fatalf("live and on-disk row/dirty flag diverged (published=%t)", scenario.published)
				}
			}
			assertVisible()
			if err := s.RenameLibrary(lib.manifest.ID, "Unrelated successful save"); err != nil {
				t.Fatal(err)
			}
			assertVisible()
			payload := filepath.Join(lib.ModsDir, prior.ID, "SPT", "user", "mods", "PublicationMod", "version")
			assertFileContents(t, payload, "original bytes")
		})
	}
}
