package screens

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryDetailScrollSurvivesCompatibilityFilter(t *testing.T) {
	const (
		first  = "Fixture Mod Alpha"
		second = "Fixture Mod Beta"
	)
	items := []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 1, first), searchItem(models.ForgeKindMod, 2, second)}
	base := &registryBackend{}
	state := registryState(base)
	state.ShellLayout = true
	base.workspace.Libraries[0].Summary.SPTVersion = stringPointer("4.0.11")
	state.Backend = &registryInspectorBackend{
		registryBackend: base,
		detail: func(kind string, id uint32) (*models.ForgeDetail, error) {
			return &models.ForgeDetail{
				Kind: models.ForgeKind(kind), ID: id, Name: items[id-1].Name,
				Description: stringPointer("Synthetic release notes for the Registry scroll fixture."),
			}, nil
		},
		versions: func(kind string, id, page uint32) (*models.ForgeVersionsPage, error) {
			response := &models.ForgeVersionsPage{Kind: models.ForgeKind(kind), ItemID: id}
			for i := 1; i <= 20; i++ {
				spt := "^4.0.0"
				if i > 12 {
					spt = "^3.0.0"
				}
				response.Versions = append(response.Versions, models.ForgeVersion{
					ID: uint32(i), ItemID: id, Kind: response.Kind,
					Version: fmt.Sprintf("1.0.%d", i), SPTVersionConstraint: stringPointer(spt),
					Description: stringPointer(fmt.Sprintf("Release %d fixture changes.", i)),
				})
			}
			return response, nil
		},
	}
	state.Results = emptyResponse("4.0.11")
	state.Results.Mods.Items = items
	bindRegistryTestResultsScope(state)
	tester := ui.NewTester(func() { RegistryView(state) }, 1200, 620)
	filter := locales.RegistryDetailCompatibleOnly()
	open := func(mod string) {
		t.Helper()
		if err := tester.Click(mod); err != nil {
			t.Fatal(err)
		}
		waitForRegistryAsync(t, state)
		tester.Frame()
		if _, ok := tester.AccessByRole(ui.RoleCheckBox, filter); !ok {
			t.Fatalf("version filter missing for %q", mod)
		}
	}
	check := func(want bool) ui.AccessInfo {
		t.Helper()
		filterNode, ok := tester.AccessByRole(ui.RoleCheckBox, filter)
		if !ok || filterNode.Checked != want || filterNode.Offscreen {
			t.Fatalf("version filter: want checked=%v and visible; got %+v", want, filterNode)
		}
		return filterNode
	}

	open(first)
	atTop := check(false)
	scroller, ok := tester.AccessByRole(ui.RoleScroll, locales.RegistryA11yDetailContent())
	if !ok {
		t.Fatal("missing Registry detail scroller")
	}
	tester.Scroll(ui.Point{X: scroller.Bounds.X + 30, Y: scroller.Bounds.Y + 30}, 0, 92)
	tester.Frame()
	scrolled := check(false)
	if scrolled.Bounds.Y >= atTop.Bounds.Y {
		t.Fatalf("pointer scroll did not move filter: before %g, after %g", atTop.Bounds.Y, scrolled.Bounds.Y)
	}
	if !tester.HasText("v1.0.13") {
		t.Fatal("incompatible version missing before filtering")
	}
	if err := tester.Click(filter); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	filtered := check(true)
	if tester.HasText("v1.0.13") || !tester.HasText("v1.0.12") {
		t.Fatal("compatible filter did not hide only the incompatible versions")
	}
	if filtered.Bounds.Y != scrolled.Bounds.Y {
		t.Fatalf("changing filter reset the detail scroll: filter moved from %g to %g", scrolled.Bounds.Y, filtered.Bounds.Y)
	}

	if err := tester.Click(filter); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if got := check(false).Bounds.Y; got != scrolled.Bounds.Y || !tester.HasText("v1.0.13") {
		t.Fatalf("clearing filter did not restore versions at the same scroll position: want %g, got %g", scrolled.Bounds.Y, got)
	}

	open(second)
	if got := check(false).Bounds.Y; got != atTop.Bounds.Y {
		t.Fatalf("opening a different mod reused its previous scroll position: want %g, got %g", atTop.Bounds.Y, got)
	}
}
