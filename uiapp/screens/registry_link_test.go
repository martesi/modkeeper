package screens

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestRegistryMenuShowsOnlySafeForgeLinks(t *testing.T) {
	for _, tc := range []struct {
		url  string
		want bool
	}{
		{"https://sp-mod.com/mod/2565/spt-item-creator", true},
		{"http://localhost:8421/mod/1", true},
		{"https://user:secret@sp-mod.com/mod/1", false},
		{"//sp-mod.com/mod/1", false},
		{"file:///mod.txt", false},
		{"javascript:alert(1)", false},
	} {
		item := models.ForgeSearchItem{ID: 1, Kind: models.ForgeKindMod, Name: "Mod", DetailURL: &tc.url}
		screen := &RegistryState{Theme: uiapp.Light()}
		item.SPTConstraints = []string{"^4.0.0"}
		tester := ui.NewTester(func() {
			renderRegistryCard(screen, item, "")
			detail := &models.ForgeDetail{Name: item.Name, DetailURL: item.DetailURL}
			renderRegistryInspectorHeader(screen, ui.NewSignal(registryPresentation{registryDialogKey: registryDialogKey{detail: detail}}))
		}, 800, 500)
		if tester.HasText("Open in Forge") || tester.HasText("SPT Compatible") {
			t.Fatal("redundant card metadata")
		}
		const more = "More options for Mod"
		if _, ok := tester.Find(more); ok != tc.want {
			t.Fatalf("Forge menu present=%v for %s", ok, tc.url)
		}
		if tc.want {
			if err := tester.Click(more); err != nil {
				t.Fatal(err)
			}
			if err := tester.Click("Open in Forge"); err != nil {
				t.Fatal(err)
			}
			if opened := tester.OpenedURLs(); len(opened) != 1 || opened[0] != tc.url {
				t.Fatalf("opened %v, want %q", opened, tc.url)
			}
		}
	}
}
