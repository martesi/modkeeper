package screens

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestLibraryRouteScrollClampsAndResetsForAnotherLibrary(t *testing.T) {
	mods := func(library string, count int) []models.ModSummary {
		var rows []models.ModSummary
		for i := range count {
			name := fmt.Sprintf("Pilot %02d", i)
			rows = append(rows, models.ModSummary{ID: name, Name: name, LibraryID: library, Type: models.ModTypeClient})
		}
		return rows
	}
	w := &models.LibraryWorkspace{ActiveLibraryID: stringPointer("one"), ModsByLibraryID: map[string][]models.ModSummary{"one": mods("one", 32), "two": mods("two", 32)}}
	b := &libraryBackend{workspace: w}
	state := NewLibraryState()
	state.View = "list"
	shown := ui.NewSignal(true)
	tester := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Show(shown.Get, func() { LibraryViewWithState(b, uiapp.Light(), state, nil, nil) })
		})
	}, 900, 650)
	show := func(v bool) { shown.Set(v); tester.Frame() }
	tester.Scroll(ui.Point{X: 400, Y: 420}, 0, 10000)
	tester.Frame()
	end := state.scroll.Y()
	show(false)
	w.ModsByLibraryID["one"] = w.ModsByLibraryID["one"][:8]
	show(true)
	if y := state.scroll.Y(); y <= 0 || y >= end || y != state.scroll.MaxY() {
		t.Fatalf("shortened Library offset: %g -> %g, max %g", end, y, state.scroll.MaxY())
	}
	if a, ok := tester.AccessByRole(ui.RoleCheckBox, "Select Pilot 07"); !ok || a.Offscreen {
		t.Fatalf("last retained row is not visible: %+v", a)
	}
	show(false)
	w.ActiveLibraryID = stringPointer("two")
	show(true)
	if y := state.scroll.Y(); y != 0 {
		t.Fatalf("new Library inherited scroll %g", y)
	}
}

func TestRegistryRouteScrollClampsAndResetsOnPageAndProviderChange(t *testing.T) {
	backend := &registryBackend{search: func(_ string, page, addon, _ uint32) (*models.ForgeSearchResponse, error) {
		r := emptyResponse("4.0.11")
		r.Mods.Pagination = models.ForgePageInfo{CurrentPage: &page, LastPage: uint32Pointer(2)}
		for i := range 24 {
			id := 100*page + uint32(i)
			r.Mods.Items = append(r.Mods.Items, searchItem(models.ForgeKindMod, id, fmt.Sprintf("Flight %d", id)))
		}
		return r, nil
	}}
	state := registryState(backend)
	shown := ui.NewSignal(true)
	tester := ui.NewTester(func() { ui.Show(shown.Get, func() { registryPageForTest(state) }) }, 1000, 650)
	scroll := func() {
		t.Helper()
		a, ok := tester.AccessByRole(ui.RoleScroll, locales.RegistryA11yResults())
		if !ok || a.Offscreen {
			t.Fatal("Registry results not mounted")
		}
		tester.Scroll(ui.Point{X: a.Bounds.X + 30, Y: a.Bounds.Y + 30}, 0, 420)
		tester.Frame()
		if state.scroll.results.Y() <= 0 {
			t.Fatal("fixture did not scroll")
		}
	}
	waitForText(t, tester, "Flight 100")
	scroll()
	if err := tester.Click("Next page"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, tester, "Flight 200")
	if y := state.scroll.results.Y(); y != 0 {
		t.Fatalf("new page inherited scroll %g", y)
	}
	if err := tester.Click("Previous page"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, tester, "Flight 100")
	waitForRegistryAsync(t, state)
	scroll()
	// The same search can have fewer results when the route returns.
	tester.Scroll(ui.Point{X: 300, Y: 360}, 0, 10000)
	tester.Frame()
	end := state.scroll.results.Y()
	shown.Set(false)
	tester.Frame()
	state.Results.Mods.Items = state.Results.Mods.Items[:18]
	shown.Set(true)
	tester.Frame()
	if y := state.scroll.results.Y(); y <= 0 || y >= end || y != state.scroll.results.MaxY() {
		t.Fatalf("shortened results offset: %g -> %g, max %g", end, y, state.scroll.results.MaxY())
	}
	if a, ok := tester.AccessByRole(ui.RoleButton, "Flight 117"); !ok || a.Offscreen {
		t.Fatalf("last retained result is not visible: %+v", a)
	}
	shown.Set(false)
	tester.Frame()
	backend.workspace.Settings.ForgeEndpoint = "http://127.0.0.1:12345"
	shown.Set(true)
	tester.Frame()
	waitForRegistryAsync(t, state)
	waitForText(t, tester, "Flight 100")
	if y := state.scroll.results.Y(); y != 0 {
		t.Fatalf("new provider with identical IDs inherited scroll %g", y)
	}
}
