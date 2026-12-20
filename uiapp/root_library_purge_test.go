//go:build !js

package uiapp_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestRootLibraryPurgeDirectlyUndeploysAndRefreshes(t *testing.T) {
	fixture := testkit.NewFixture(t)
	fixture.InstallArchives(fixture.WriteArchive("Fixture", "payload.dll"))
	w := fixture.Workspace()
	id := *w.ActiveLibraryID
	mods := w.ModsByLibraryID[id]
	if len(mods) != 1 {
		t.Fatalf("fixture mods = %v, want exactly one", mods)
	}
	if _, err := fixture.App.BulkUpdateMods(models.BulkUpdateModsInput{LibraryID: id, ModIDs: []string{mods[0].ID}, Action: models.BulkActionEnable}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.App.SyncMods(models.SyncModsInput{LibraryID: id, TaskID: "prepare-deployment"}); err != nil {
		t.Fatal(err)
	}
	fixture.App.Library.Wait()
	game := fixture.Env.GameRoot
	deployed := filepath.Join(game, "SPT", "user", "mods", "Fixture", "payload.dll")
	untracked := filepath.Join(game, "BepInEx", "plugins", "untracked.ini")
	if err := os.WriteFile(untracked, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(deployed); err != nil {
		t.Fatalf("initial deployment: %v", err)
	}
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1000, 665)
	waitForRoot(t, tester)
	if _, shown := tester.AccessByRole(ui.RoleMenuItem, "Purge"); shown {
		t.Fatal("Purge is visible before activating the secondary actions")
	}
	focusRootControl(t, tester, "More sync actions")
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	if !tester.Focused("Purge") {
		t.Fatal("Down did not focus Purge")
	}
	tester.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(4 * time.Second)
	for !tester.HasText("Deployed files removed · Sync redeploys") {
		if time.Now().After(deadline) {
			t.Fatalf("Purge did not complete directly: %v", tester.Texts())
		}
		tester.Frame()
		time.Sleep(time.Millisecond)
	}
	if _, err := os.Lstat(deployed); !os.IsNotExist(err) {
		t.Fatalf("managed game payload after Purge: %v", err)
	}
	if got, err := os.ReadFile(untracked); err != nil || string(got) != "keep" {
		t.Fatalf("untracked game file changed after Purge: %q, %v", got, err)
	}
	after := fixture.Workspace()
	if after.ActiveLibraryID == nil || *after.ActiveLibraryID != id || len(after.ModsByLibraryID[id]) != 1 || !after.Libraries[0].Summary.DeployStale {
		t.Fatalf("Purge did not retain the active mod library and mark deployment stale: %+v", after)
	}
}
