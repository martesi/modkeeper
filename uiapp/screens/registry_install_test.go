//go:build !js

package screens

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestRegistryActiveLibraryAndArchiveInstallUseRealBackend(t *testing.T) {
	f := testkit.NewFixture(t)
	backend := uiapp.NewDesktopBackend(f.App, nil)
	workspace, err := backend.GetLibraryWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	archive := f.WriteArchive("registry-real-install", "package.json")
	accepted, err := backend.InstallModArchives(models.InstallModArchivesInput{TaskID: "registry-test", LibraryID: *workspace.ActiveLibraryID, ArchivePaths: []string{archive}})
	if err != nil {
		t.Fatal(err)
	}
	if !accepted.Accepted {
		t.Fatal("backend rejected archive install")
	}
	f.App.Library.Wait()
	workspace, err = backend.GetLibraryWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	mods := workspace.ModsByLibraryID[*workspace.ActiveLibraryID]
	if len(mods) != 1 {
		t.Fatalf("workspace mods=%d", len(mods))
	}
	if mods[0].InstalledPath == nil {
		t.Fatal("installed path missing from workspace")
	}
	if _, err := os.Stat(filepath.Join(*mods[0].InstalledPath, "SPT", "user", "mods", "registry-real-install", "package.json")); err != nil {
		t.Fatalf("installed file missing on disk: %v", err)
	}
}
