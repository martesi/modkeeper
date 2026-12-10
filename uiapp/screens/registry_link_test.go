package screens

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestRegistryCardShowsOnlySafeForgeLinks(t *testing.T) {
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
		tester := ui.NewTester(func(c *ui.Context) {
			renderRegistryCard(c, screen, item, "", "4.0.11")
		}, 800, 500)
		if _, ok := tester.AccessByRole(ui.RoleLink, "Open in Forge"); ok != tc.want {
			t.Fatalf("Open in Forge link presence = %v, want %v for %q", ok, tc.want, tc.url)
		}
		if tc.want {
			if err := tester.Click("Open in Forge"); err != nil {
				t.Fatal(err)
			}
			if opened := tester.OpenedURLs(); len(opened) != 1 || opened[0] != tc.url {
				t.Fatalf("opened %v, want %q", opened, tc.url)
			}
		}
	}
}
