//go:build !js

package screens

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestLibraryBackendFixtureInstallAndBulkUpdate(t *testing.T) {
	f := testkit.NewFixture(t)
	settings, err := f.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.EnableModsOnInstall = false
	if _, err := f.App.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	f.InstallArchives(f.WriteArchive("sample", "index.js"))
	w := f.Workspace()
	if w.ActiveLibraryID == nil {
		t.Fatal("missing active library")
	}
	mods := w.ModsByLibraryID[*w.ActiveLibraryID]
	if len(mods) == 0 {
		t.Fatal("archive install produced no mods")
	}
	ids := make([]string, 0, len(mods))
	for _, m := range mods {
		ids = append(ids, m.ID)
		if m.IsEnabled {
			t.Fatalf("newly installed mod %s should start disabled for transition assertion", m.ID)
		}
	}
	if _, err := f.App.BulkUpdateMods(models.BulkUpdateModsInput{LibraryID: *w.ActiveLibraryID, ModIDs: ids, Action: models.BulkActionEnable}); err != nil {
		t.Fatal(err)
	}
	f.Reload()
	w = f.Workspace()
	for _, m := range w.ModsByLibraryID[*w.ActiveLibraryID] {
		if !m.IsEnabled {
			t.Fatalf("mod %s did not persist enabled", m.ID)
		}
	}
	paths := map[string]string{}
	for _, m := range w.ModsByLibraryID[*w.ActiveLibraryID] {
		if m.InstalledPath != nil {
			paths[m.ID] = *m.InstalledPath
		}
	}
	for _, id := range ids {
		data, err := os.ReadFile(filepath.Join(paths[id], "manifest.toml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "isActive = true") {
			t.Fatalf("enable not persisted to disk manifest: %s", data)
		}
	}
	if _, err := f.App.BulkUpdateMods(models.BulkUpdateModsInput{LibraryID: *w.ActiveLibraryID, ModIDs: ids, Action: models.BulkActionDisable}); err != nil {
		t.Fatal(err)
	}
	f.Reload()
	w = f.Workspace()
	for _, m := range w.ModsByLibraryID[*w.ActiveLibraryID] {
		if m.IsEnabled {
			t.Fatalf("mod %s remained enabled", m.ID)
		}
	}
	for _, id := range ids {
		data, err := os.ReadFile(filepath.Join(paths[id], "manifest.toml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "isActive = false") {
			t.Fatalf("disable not persisted to disk manifest: %s", data)
		}
	}
}
