package screens

import (
	"errors"
	"fmt"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistrySearchFailureRetryAndToolbarSpacing(t *testing.T) {
	for _, width := range []int{600, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			calls := 0
			backend := &registryBackend{search: func(string, uint32, uint32, uint32) (*models.ForgeSearchResponse, error) {
				calls++
				if calls == 1 {
					return nil, errors.New("Forge returned HTTP 503")
				}
				return responseWithMod("Recovered result"), nil
			}}
			state := registryState(backend)
			tester := ui.NewTester(func() { registryPageForTest(state) }, float32(width), 800)
			waitForText(t, tester, "Forge search failed")
			if _, ok := tester.AccessNamed("Search error"); !ok {
				t.Fatal("search error status icon is missing")
			}
			if !tester.HasText("Forge returned HTTP 503. Retry the search in a moment.") {
				t.Fatalf("error must provide recovery guidance and status: %v", tester.Texts())
			}
			if tester.HasText("Search the Registry") {
				t.Fatal("failed search must not show an unrelated empty state")
			}
			if err := tester.Click("Retry Search"); err != nil {
				t.Fatal(err)
			}
			waitForText(t, tester, "Recovered result")
			if tester.HasText("Forge search failed") {
				t.Fatal("search failure remained after retry succeeded")
			}
			if _, ok := tester.Find("Registry result type"); ok {
				t.Fatal("separate kind control is visible")
			}
			toolbar, ok := tester.Find(locales.RegistryA11yControls())
			if !ok {
				t.Fatal("Registry toolbar is missing")
			}
			for _, label := range []string{"Mod SPT version", "Sort Registry results", "List view", "Grid view", "Previous page", "Next page"} {
				node, found := tester.Find(label)
				if !found || node.X < toolbar.X || node.X+node.W > toolbar.X+toolbar.W+1 ||
					node.Y < toolbar.Y || node.Y+node.H > toolbar.Y+toolbar.H+1 {
					t.Fatalf("%s escapes the Registry toolbar: control=%+v toolbar=%+v", label, node, toolbar)
				}
			}
			sort, _ := tester.AccessNamed("Sort Registry results")
			list, _ := tester.AccessNamed("List view")
			if gap := list.Bounds.X - (sort.Bounds.X + sort.Bounds.W); gap > 16 {
				t.Fatalf("blank toolbar slot: sort=%+v list=%+v gap=%g", sort.Bounds, list.Bounds, gap)
			}
		})
	}
}

func TestRegistryRetryBoundsInShell(t *testing.T) {
	for _, width := range []int{600, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			state := registryState(&registryBackend{})
			state.ShellLayout = true
			state.Error = "Forge returned HTTP 503"
			tester := ui.NewTester(func() {
				uiapp.MKShellView(uiapp.MKShellOptions{
					Theme: uiapp.MKLight(), Selected: uiapp.MKRegistry, ContentFullWidth: true,
					Content: func() { registryPageForTest(state) },
				})
			}, float32(width), 800)
			button, ok := tester.Find("Retry Search")
			if !ok || button.W <= 0 || button.H <= 0 {
				t.Fatalf("retry button missing: %+v", button)
			}
			accessible, ok := tester.AccessByRole(ui.RoleButton, "Retry Search")
			if !ok {
				t.Fatal("retry button is not accessible")
			}
			bounds := accessible.Bounds
			tester.ClickAt(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2})
			waitForText(t, tester, "No Registry results")
			if !tester.HasText("No results found.") || tester.HasText("No results for “”") {
				t.Fatalf("blank search displayed query-specific empty-state copy: %q", tester.Texts())
			}
		})
	}
}

func TestRegistrySearchErrorDescriptionKeepsActionableDetails(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"Forge returned HTTP 503", "Forge returned HTTP 503. Retry the search in a moment."},
		{"connection refused", "Forge search failed: connection refused"},
	} {
		if got := registrySearchErrorDescription(tc.input); got != tc.want {
			t.Errorf("registrySearchErrorDescription(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestRegistrySharedCatalogReturnsToFirstPage(t *testing.T) {
	requested := make(chan [2]uint32, 4)
	backend := &registryBackend{search: func(_ string, mods, addons, _ uint32) (*models.ForgeSearchResponse, error) {
		requested <- [2]uint32{mods, addons}
		name := "First mod"
		if mods == 2 {
			name = "Second page mod"
		}
		return &models.ForgeSearchResponse{
			Mods: models.ForgeSearchPage{
				Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindMod, mods, name)},
				Pagination: models.ForgePageInfo{CurrentPage: &mods, LastPage: uint32Pointer(2)},
			},
			Addons: models.ForgeSearchPage{
				Items:      []models.ForgeSearchItem{searchItem(models.ForgeKindAddon, 1, "First add-on")},
				Pagination: models.ForgePageInfo{CurrentPage: &addons, LastPage: uint32Pointer(1)},
			},
		}, nil
	}}
	state := registryState(backend)
	tester := ui.NewTester(func() { registryPageForTest(state) }, 900, 700)
	waitForText(t, tester, "First mod")
	waitForText(t, tester, "First add-on")
	if _, found := tester.AccessNamed("Registry result type"); found {
		t.Fatal("Registry exposed a separate kind selector")
	}
	if err := tester.Click("Next page"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, tester, "Second page mod")
	if tester.HasText("First add-on") {
		t.Fatal("the exhausted add-on page appeared again on page two")
	}
	if err := tester.Click("Previous page"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, tester, "First add-on")
	if !tester.HasText("Page 1 of 2") || !tester.HasText("First mod") || tester.HasText("Second page mod") {
		t.Fatalf("previous page did not restore the combined catalog: %q", tester.Texts())
	}
	for _, want := range [][2]uint32{{1, 1}, {2, 1}, {1, 1}} {
		select {
		case got := <-requested:
			if got != want {
				t.Fatalf("category pages = %v, want %v", got, want)
			}
		default:
			t.Fatalf("missing category request %v", want)
		}
	}
}

func TestRegistrySelectedViewUsesSurfaceAndAccent(t *testing.T) {
	for _, theme := range []*ui.Theme{uiapp.MKMyGoTheme(uiapp.MKLight()), uiapp.MKMyGoTheme(uiapp.MKDark())} {
		state := registryState(&registryBackend{})
		state.View = "list"
		tester := ui.NewTester(func() {
			ui.Current().SetTheme(theme)
			registryPageForTest(state)
		}, 1000, 700)
		waitForText(t, tester, locales.RegistryEmptyResultsTitle())
		label := locales.RegistryToolbarListView()
		list, ok := tester.AccessByRole(ui.RoleButton, label)
		if !ok || !list.Checked {
			t.Fatalf("list view selection is not accessible: %+v", list)
		}
		img := tester.Image()
		x, y := int(list.Bounds.X), int(list.Bounds.Y)
		w, h := int(list.Bounds.W), int(list.Bounds.H)
		near := func(a, b color.RGBA) bool {
			delta := func(x, y uint8) int { return int(max(x, y)) - int(min(x, y)) }
			return delta(a.R, b.R) <= 4 && delta(a.G, b.G) <= 4 && delta(a.B, b.B) <= 4 && a.A == b.A
		}
		surface := color.RGBA{R: theme.Surface.R, G: theme.Surface.G, B: theme.Surface.B, A: 255}
		if got := img.RGBAAt(x+4, y+h/2); !near(got, surface) {
			t.Fatalf("selected surface: got=%v want=%v", got, surface)
		}
		accent := color.RGBA{R: theme.Accent.R, G: theme.Accent.G, B: theme.Accent.B, A: 255}
		var accentPixels int
		for yy := y + 4; yy < y+h-4; yy++ {
			for xx := x + 4; xx < x+w-4; xx++ {
				if near(img.RGBAAt(xx, yy), accent) {
					accentPixels++
				}
			}
		}
		if accentPixels == 0 {
			t.Fatal("selected list icon has no visible accent-colored pixels")
		}
	}
}
