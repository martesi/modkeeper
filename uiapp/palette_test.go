package uiapp

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPaletteStateAndKeyboard(t *testing.T) {
	p := NewPalette()
	if p.IsOpen() {
		t.Fatal("palette is initially open")
	}
	if !p.HandleKey(ui.Ctrl, ui.KeyK) || !p.IsOpen() {
		t.Fatal("Ctrl+K did not open palette")
	}
	p.SetItems([]PaletteItem{{ID: "library", Label: "Library"}, {ID: "registry", Label: "Registry"}})
	p.SetQuery("reg")
	if p.Query() != "reg" {
		t.Fatal("query was not retained")
	}
	if !p.HandleKey(0, ui.KeyDown) || p.selection != 0 {
		t.Fatalf("Down selection = %d", p.selection)
	}
	p.HandleKey(0, ui.KeyEnter)
	if p.IsOpen() {
		t.Fatal("activation did not close palette")
	}
	if !p.HandleKey(ui.Ctrl, ui.KeyF) || !p.IsOpen() {
		t.Fatal("Ctrl+F did not open palette")
	}
	if !p.HandleKey(0, ui.KeyEscape) || p.IsOpen() {
		t.Fatal("Escape did not close palette")
	}
}

func TestPaletteContextualDefaultsAndCommands(t *testing.T) {
	p := NewPalette()
	p.contextual = true
	p.SetItems([]PaletteItem{
		{ID: "mod", Label: "Example Mod", Group: "Mods", Hint: "Locate"},
		{ID: "settings", Label: "Settings", Group: "Navigation"},
	})
	p.Open()
	tester := ui.NewTester(func(c *ui.Context) { p.View(c, MKLight()) }, 640, 480)
	if !tester.HasText("Example Mod") || !tester.HasText("Locate") || tester.HasText("Navigation") || tester.HasText("Mods") {
		t.Fatalf("Library default is not contextual: %q", tester.Texts())
	}
	p.SetQuery("Settings")
	tester.Frame()
	if !tester.HasText("Settings") || tester.HasText("Example Mod") {
		t.Fatalf("explicit command search failed: %q", tester.Texts())
	}
	p.SetQuery("")
	p.registry = true
	p.SetSearchContext("Registry query", "Search Forge mods & addons…")
	tester.Frame()
	if tester.HasText("Example Mod") || tester.HasText("Navigation") || !tester.HasText("Search Forge mods & addons…") {
		t.Fatalf("Registry default has suggestions: %q", tester.Texts())
	}
}

func TestPaletteModSearchIgnoresLocateHint(t *testing.T) {
	p := NewPalette()
	p.contextual = true
	chosen := ""
	p.SetItems([]PaletteItem{
		{ID: "orbit", Label: "Orbit Mod", Group: "Mods", Hint: "Locate", OnPick: func() { chosen = "orbit" }},
		{ID: "seismic", Label: "Seismic Mod", Group: "Mods", Hint: "Locate"},
	})
	p.Open()
	tester := ui.NewTester(func(c *ui.Context) { p.View(c, MKLight()) }, 640, 480)
	p.SetQuery("locate")
	tester.Frame()
	if !tester.HasText("No matching mods") || tester.HasText("Orbit Mod") || tester.HasText("Seismic Mod") {
		t.Fatalf("a search for only the Locate hint must show no mods: %q", tester.Texts())
	}

	p.SetQuery("  OrBiT  ")
	tester.Frame()
	if !tester.HasText("Orbit Mod") || !tester.HasText("Locate") || tester.HasText("Seismic Mod") {
		t.Fatalf("trimmed name search must show the matching mod and its Locate affordance: %q", tester.Texts())
	}
	p.HandleKey(0, ui.KeyEnter)
	if chosen != "orbit" || p.IsOpen() {
		t.Fatalf("Enter chose %q, open=%t; want the named mod and closed palette", chosen, p.IsOpen())
	}
}

func TestPaletteCompactResultPointerGeometry(t *testing.T) {
	for _, size := range []struct{ width, height int }{{1200, 800}, {350, 800}} {
		for _, theme := range []Theme{MKLight(), MKDark()} {
			t.Run(fmt.Sprintf("%dx%d-%x", size.width, size.height, theme.Background), func(t *testing.T) {
				p := NewPalette()
				p.contextual = true
				chosen := false
				p.SetItems([]PaletteItem{{ID: "mod", Label: "fixture-mod", Group: "Mods", Hint: "Locate", OnPick: func() { chosen = true }}})
				p.Open()
				tester := ui.NewTester(func(c *ui.Context) { p.View(c, theme) }, size.width, size.height)
				tester.ClickAt(float32(size.width)/2, float32(size.height)/2+28)
				if !chosen || p.IsOpen() {
					t.Fatalf("click at compact row center: chosen=%v open=%v", chosen, p.IsOpen())
				}
			})
		}
	}
}

func TestPaletteSelectionSurvivesItemRefresh(t *testing.T) {
	p := NewPalette()
	items := []PaletteItem{{ID: "library", Label: "Library"}, {ID: "registry", Label: "Registry"}}
	p.SetItems(items)
	p.Open()
	p.HandleKey(0, ui.KeyDown)
	p.SetItems(items)
	if p.selection != 1 {
		t.Fatalf("selection after refresh = %d, want 1", p.selection)
	}
}

func TestPaletteSelectionTracksItemAcrossRefresh(t *testing.T) {
	p := NewPalette()
	chosen := ""
	library := PaletteItem{ID: "library", Label: "Library"}
	registry := PaletteItem{ID: "registry", Label: "Registry", OnPick: func() { chosen = "registry" }}
	p.SetItems([]PaletteItem{library, registry})
	p.Open()
	p.HandleKey(0, ui.KeyDown)
	p.SetItems([]PaletteItem{registry, library})
	p.HandleKey(0, ui.KeyEnter)
	if chosen != "registry" {
		t.Fatalf("refresh changed the selected command: chose %q", chosen)
	}
}

func TestPaletteSelectionResetsWhenSelectedItemDisappears(t *testing.T) {
	p := NewPalette()
	p.SetItems([]PaletteItem{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}, {ID: "c", Label: "C"}})
	p.Open()
	p.HandleKey(0, ui.KeyDown)
	p.SetItems([]PaletteItem{{ID: "a", Label: "A"}, {ID: "c", Label: "C"}})
	if p.selection != 0 {
		t.Fatalf("selection after removal = %d, want first result", p.selection)
	}
}

func TestPaletteShowsGroupsAndNoResults(t *testing.T) {
	p := NewPalette()
	p.SetItems([]PaletteItem{
		{ID: "mod", Label: "Example Mod", Group: "Mods", Hint: "Locate"},
		{ID: "settings", Label: "Settings", Group: "Navigation"},
	})
	p.Open()
	tester := ui.NewTester(func(c *ui.Context) { p.View(c, MKLight()) }, 640, 480)
	if !tester.HasText("Mods") || !tester.HasText("Navigation") {
		t.Fatalf("missing grouped rows: %q", tester.Texts())
	}
	p.SetQuery("not found")
	tester.Frame()
	if !tester.HasText("No results") || tester.HasText("Mods") {
		t.Fatalf("missing empty result state: %q", tester.Texts())
	}
}

func TestPaletteEscapeHintHasKeycapBounds(t *testing.T) {
	for _, theme := range []Theme{MKLight(), MKDark()} {
		p := NewPalette()
		p.Open()
		tester := ui.NewTester(func(c *ui.Context) { p.View(c, theme) }, 640, 480)
		bounds, ok := tester.Find("Esc")
		if !ok {
			t.Fatal("Escape hint is not visible")
		}
		if bounds.W < 20 || bounds.H < 14 {
			t.Fatalf("Escape hint bounds = %.1fx%.1f, want a padded keycap", bounds.W, bounds.H)
		}
	}
}

func TestPaletteDismissalReturnsFocus(t *testing.T) {
	for _, dismiss := range []string{"escape", "outside", "close"} {
		t.Run(dismiss, func(t *testing.T) {
			p := NewPalette()
			tester := ui.NewTester(func(c *ui.Context) {
				button := ui.ButtonBase(c).Label("Open search").Size(100, 40)
				if button.Clicked() {
					p.Open()
				}
				p.View(c, MKLight())
			}, 640, 480)
			if err := tester.Click("Open search"); err != nil {
				t.Fatal(err)
			}
			if !paletteHasExactFocus(tester, "Search destinations") {
				t.Fatalf("search input did not receive exact keyboard focus: %+v", tester.AccessAll())
			}
			switch dismiss {
			case "escape":
				tester.Key(0, ui.KeyEscape)
			case "outside":
				tester.ClickAt(5, 450)
			case "close":
				if err := tester.Click("Close search"); err != nil {
					t.Fatal(err)
				}
			}
			tester.Frame()
			_, dialogOpen := tester.AccessByRole(ui.RoleDialog, "")
			openerFocused := paletteHasExactFocus(tester, "Open search")
			if p.IsOpen() || dialogOpen || !openerFocused {
				t.Fatalf("dismissal left palette open=%v dialog present=%v exact opener focus=%v tree=%+v", p.IsOpen(), dialogOpen, openerFocused, tester.AccessAll())
			}
		})
	}
}

func paletteHasExactFocus(tester *ui.Tester, name string) bool {
	matches := 0
	focused := false
	for _, node := range tester.AccessAll() {
		if node.Name != name {
			continue
		}
		matches++
		focused = node.Focused
	}
	return matches == 1 && focused
}

func TestPalettePointerChoosesResult(t *testing.T) {
	p := NewPalette()
	chosen := ""
	p.SetItems([]PaletteItem{{ID: "mod", Label: "Example Mod", Group: "Mods", Hint: "Locate", OnPick: func() { chosen = "mod" }}})
	p.Open()
	tester := ui.NewTester(func(c *ui.Context) { p.View(c, MKLight()) }, 640, 480)
	if err := tester.Click("Example Mod"); err != nil {
		t.Fatal(err)
	}
	if p.IsOpen() || chosen != "mod" {
		t.Fatalf("pointer selection = %q, open = %v", chosen, p.IsOpen())
	}
}

func TestPaletteHiddenInTester(t *testing.T) {
	p := NewPalette()
	tester := ui.NewTester(func(c *ui.Context) { p.View(c, MKLight()) }, 640, 480)
	if tester.HasText("Search destinations") {
		t.Fatal("closed palette is visible")
	}
}

func TestPaletteUsesScreenSpecificSearchCopyAndResults(t *testing.T) {
	p := NewPalette()
	p.SetSearchContext("Library mods", "Search mods…")
	p.SetItems([]PaletteItem{{ID: "mod:1", Label: "Example Mod", Hint: "Library mod"}})
	p.Open()
	tester := ui.NewTester(func(c *ui.Context) { p.View(c, MKLight()) }, 640, 480)
	if !tester.HasText("Library mods") || !tester.HasText("Example Mod") || !tester.HasText("Library mod") {
		t.Fatalf("Library palette omitted contextual results: %q", tester.Texts())
	}
	p.SetSearchContext("Registry query", "Search Forge mods & addons…")
	tester.Frame()
	if !tester.HasText("Registry query") {
		t.Fatalf("Registry query context missing: %q", tester.Texts())
	}
}

func TestPaletteBackdropDimsPage(t *testing.T) {
	p := NewPalette()
	p.Open()
	theme := MKLight()
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).FillWidth().FillHeight().Background(color(theme.Background))
		p.View(c, theme)
	}, 640, 480)

	got := tester.Image().RGBAAt(10, 10)
	wantPage := color(theme.Background)
	if got.R == wantPage.R && got.G == wantPage.G && got.B == wantPage.B {
		t.Fatalf("palette backdrop did not dim page: rendered color = %#v, page color = %#v", got, wantPage)
	}
	if got.R >= wantPage.R || got.G >= wantPage.G || got.B >= wantPage.B {
		t.Fatalf("palette backdrop did not darken page: rendered color = %#v, page color = %#v", got, wantPage)
	}
}

func TestPaletteSearchShortcutSelectsQuery(t *testing.T) {
	p := NewPalette()
	p.SetSearchContext("Library mods", "Search mods…")
	p.OpenForSearch("alpha")
	tester := ui.NewTester(func(c *ui.Context) { p.View(c, MKLight()) }, 640, 480)
	if !p.IsOpen() || p.Query() != "alpha" {
		t.Fatalf("search shortcut state = open %v query %q", p.IsOpen(), p.Query())
	}
	if !tester.Focused("Library mods") {
		t.Fatalf("palette search field did not take focus: %q", tester.Texts())
	}
	tester.Type("new")
	if p.Query() != "new" {
		t.Fatalf("typing did not replace the selected query: %q", p.Query())
	}
	p.HandleKey(0, ui.KeyEscape)
	if p.IsOpen() {
		t.Fatal("Escape did not close palette")
	}
}

func TestPaletteLiveQueryCallback(t *testing.T) {
	p := NewPalette()
	var got string
	p.OnQueryChange = func(q string) { got = q }
	p.SetItems([]PaletteItem{{ID: "m", Label: "Example Mod"}})
	p.Open()
	tester := ui.NewTester(func(c *ui.Context) { p.View(c, MKLight()) }, 640, 480)
	tester.ClickAt(100, 100)
	_ = tester
	if got != "" {
		t.Fatalf("query callback fired without input change: %q", got)
	}
}
