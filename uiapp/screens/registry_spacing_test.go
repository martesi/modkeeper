package screens

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
)

func TestRegistryShellKeepsResultSpacingAcrossViewSwitches(t *testing.T) {
	response := emptyResponse("")
	for i := range 6 {
		response.Mods.Items = append(response.Mods.Items,
			searchItem(models.ForgeKindMod, uint32(i+1), fmt.Sprintf("Spacing mod %d", i+1)))
	}
	for _, width := range []int{700, 1280} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			state := registryState(&registryBackend{search: func(string, uint32, uint32, uint32) (*models.ForgeSearchResponse, error) {
				return response, nil
			}})
			state.ShellLayout = true
			state.View = "grid"
			view := ui.NewTester(func() { registryPageForTest(state) }, float32(width), 940)
			waitForText(t, view, "Spacing mod 1")
			bounds := func(name string) ui.Rect {
				t.Helper()
				r, ok := view.Find(name)
				if !ok || r.W <= 0 || r.H <= 0 {
					t.Fatalf("missing %q: %+v", name, r)
				}
				return r
			}
			first := bounds("Spacing mod 1")
			gridSecond := bounds("Spacing mod 2")
			gridNextRow := gridSecond
			if width >= 768 {
				gridNextRow = bounds("Spacing mod 3")
			}
			// The fixture cards have the same height and title inset.
			if dy := gridNextRow.Y - first.Y; dy != 106 {
				t.Fatalf("grid title step = %g; want 94 DIP card + 12 DIP gap", dy)
			}
			if err := view.Click("List view"); err != nil {
				t.Fatal(err)
			}
			listFirst, listSecond := bounds("Spacing mod 1"), bounds("Spacing mod 2")
			if dy := listSecond.Y - listFirst.Y; dy != 106 || listFirst.X != first.X {
				t.Fatalf("list step = %g, origin = %g; want 106 at x=%g", dy, listFirst.X, first.X)
			}
			if err := view.Click("Grid view"); err != nil {
				t.Fatal(err)
			}
			if returned := bounds("Spacing mod 2"); returned != gridSecond {
				t.Fatalf("grid bounds after switch = %+v; want %+v", returned, gridSecond)
			}
		})
	}
}
