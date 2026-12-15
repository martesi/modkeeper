package screens

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryToolbarStaysMountedAcrossViewSwitches(t *testing.T) {
	for _, width := range []float32{440, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			backend := &registryBackend{search: func(string, uint32, uint32, uint32) (*models.ForgeSearchResponse, error) {
				if width == 440 {
					return emptyResponse(""), nil
				}
				return responseWithMod("Fixture"), nil
			}}
			state := registryState(backend)
			state.ShellLayout = true
			state.View = "grid"
			tester := ui.NewTester(func() { registryPageForTest(state) }, width, 620)
			defer tester.Close()
			if width == 440 {
				waitForText(t, tester, locales.RegistryEmptyResultsTitle())
			} else {
				waitForText(t, tester, "Fixture")
			}
			list := locales.RegistryToolbarListView()
			grid := locales.RegistryToolbarGridView()
			focused := func(name string) bool {
				n, ok := tester.AccessByRole(ui.RoleButton, name)
				return ok && n.Focused && !n.Offscreen
			}
			for i := 0; i < 12 && !focused(list); i++ {
				tester.Key(0, ui.KeyTab)
			}
			if !focused(list) {
				t.Fatal("could not reach List view with Tab")
			}
			nodeID := func(label string) uint64 {
				t.Helper()
				for _, node := range tester.Access().Nodes {
					if node.Label == label {
						return node.ID
					}
				}
				t.Fatalf("missing mounted control %q", label)
				return 0
			}
			sort := locales.RegistryToolbarSortLabel()
			ids := func() [3]uint64 { return [3]uint64{nodeID(list), nodeID(grid), nodeID(sort)} }
			before := ids()
			checkView := func(name, expected string) {
				t.Helper()
				tester.Frame()
				if after := ids(); after != before {
					t.Errorf("view switch remounted List/Grid/Sort: %v → %v", before, after)
				}
				if state.View != expected || !tester.Checked(name) {
					t.Errorf("%s checked=%v with view=%q", name, tester.Checked(name), state.View)
				}
			}
			tester.Key(0, ui.KeySpace)
			checkView(list, "list")
			if !focused(list) {
				t.Error("List view lost keyboard focus after Space")
			}
			tester.Key(0, ui.KeyTab)
			if !focused(grid) {
				t.Fatal("Tab did not move from List view to Grid view")
			}
			tester.Key(0, ui.KeyEnter)
			checkView(grid, "grid")
			if !focused(grid) {
				t.Error("Grid view lost keyboard focus after Enter")
			}
			if err := tester.Click(list); err != nil {
				t.Fatal(err)
			}
			checkView(list, "list")
			if calls := backend.searchCalls.Load(); calls != 1 {
				t.Fatalf("local view toggles sent Forge requests: %d", calls)
			}
		})
	}
}
