package screens

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryDetailScrollSurvivesCompatibilityFilter(t *testing.T) {
	testRegistryDetailCompatibilityScroll(t, 12, false)
}

func TestRegistryDetailScrollClampsForShortCompatibleList(t *testing.T) {
	// Three releases exceed the bounded sheet height.
	testRegistryDetailCompatibilityScroll(t, 3, true)
}

func TestRegistryDetailScrollResetsForFullyFittingCompatibleList(t *testing.T) {
	testRegistryDetailCompatibilityScroll(t, 1, true)
}

func TestRegistryDetailScrollResetsForNoCompatibleVersionsInDarkMode(t *testing.T) {
	testRegistryDetailCompatibilityScroll(t, 0, true)
}

func testRegistryDetailCompatibilityScroll(t *testing.T, compatible int, wantClamp bool) {
	t.Helper()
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
				if i > compatible {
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
	dark := compatible == 0
	if dark {
		state.Theme = uiapp.Dark()
	}
	tester := ui.NewTesterWith(func() { registryPageForTest(state) }, 1200, 560, ui.TesterOptions{Dark: dark})
	filter := locales.RegistryDetailCompatibleOnly()
	open := func(mod string) {
		t.Helper()
		if err := tester.Click(mod); err != nil {
			t.Fatal(err)
		}
		waitForRegistryAsync(t, state)
		tester.Frame()
		if err := tester.Click(locales.RegistryDetailChooseVersion()); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		if _, ok := tester.AccessByRole(ui.RoleSwitch, filter); !ok {
			t.Fatalf("version filter missing for %q", mod)
		}
	}
	check := func(want bool) ui.AccessInfo {
		t.Helper()
		filterNode, ok := tester.AccessByRole(ui.RoleSwitch, filter)
		if !ok || filterNode.Checked != want || filterNode.Offscreen {
			t.Fatalf("version filter: want checked=%v and visible; got %+v", want, filterNode)
		}
		return filterNode
	}

	open(first)
	atTop := check(false)
	scroller, ok := tester.AccessByRole(ui.RoleScroll, locales.RegistryDetailSelectRelease())
	if !ok {
		t.Fatal("missing Registry detail scroller")
	}
	delta := float32(92)
	if wantClamp {
		delta = 250
	}
	tester.Scroll(ui.Point{X: scroller.Bounds.X + 30, Y: scroller.Bounds.Y + 30}, 0, delta)
	tester.Frame()
	if check(false).Bounds.Y != atTop.Bounds.Y {
		t.Fatal("release filter must remain pinned")
	}
	scrolled := state.scroll.releases.Y()
	if scrolled <= 0 {
		t.Fatal("release list did not scroll")
	}
	lastCompatible := fmt.Sprintf("1.0.%d", compatible)
	firstIncompatible := fmt.Sprintf("v1.0.%d", compatible+1)
	if !tester.HasText("Install " + firstIncompatible[1:]) {
		t.Fatal("incompatible version missing before filtering")
	}
	if !tester.HasText(locales.RegistryDetailVersionCount(20)) {
		t.Fatal("unfiltered version count is incorrect")
	}
	made := tester.Stats().Made
	if err := tester.Click(filter); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	filtered := check(true)
	if !filtered.Focused || tester.Stats().Made != made || !tester.HasText(locales.RegistryDetailVersionCount(compatible)) {
		t.Fatal("filter lost focus, remounted content, or showed the wrong version count")
	}
	if tester.HasText("Install "+firstIncompatible[1:]) || compatible > 0 && !tester.HasText("Install "+lastCompatible) {
		t.Fatal("compatible filter did not hide only the incompatible versions")
	}
	if filtered.Bounds.Y != atTop.Bounds.Y {
		t.Fatal("filter moved")
	}
	offset := state.scroll.releases.Y()
	if wantClamp {
		if offset != state.scroll.releases.MaxY() || offset >= scrolled || (compatible <= 1) != (offset == 0) {
			t.Fatalf("invalid sheet clamp: %g -> %g, max=%g", scrolled, offset, state.scroll.releases.MaxY())
		}
		if compatible > 0 {
			last, ok := tester.AccessByRole(ui.RoleButton, locales.RegistryActionsInstallVersion(lastCompatible))
			if !ok || last.Offscreen || last.Bounds.Y+last.Bounds.H > scroller.Bounds.Y+scroller.Bounds.H+1 {
				t.Fatalf("last compatible release action is not visible at the clamped offset: release=%+v, scroll=%+v", last, scroller)
			}
		}
		tester.Scroll(ui.Point{X: scroller.Bounds.X + 30, Y: scroller.Bounds.Y + 30}, 0, 92)
		tester.Frame()
		if got := state.scroll.releases.Y(); got != offset {
			t.Fatalf("filtered list could still scroll at the supposedly clamped end: before %g, after %g", offset, got)
		}
	} else if offset != scrolled {
		t.Fatalf("changing filter reset the detail scroll: filter moved from %g to %g", scrolled, offset)
	}

	tester.Key(0, ui.KeySpace)
	tester.Frame()
	if !tester.Focused(filter) || tester.Stats().Made != made || !tester.HasText(locales.RegistryDetailVersionCount(20)) {
		t.Fatal("clearing filter lost focus, remounted content, or showed the wrong version count")
	}
	if got := state.scroll.releases.Y(); got != offset || !tester.HasText("Install "+firstIncompatible[1:]) {
		t.Fatalf("clearing filter did not restore versions at the current scroll position: want %g, got %g", offset, got)
	}

	if err := tester.Click(locales.RegistryDetailClose()); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	open(second)
	if got := state.scroll.releases.Y(); got != 0 {
		t.Fatalf("opening a different mod reused its previous scroll position: want %g, got %g", float32(0), got)
	}
}
