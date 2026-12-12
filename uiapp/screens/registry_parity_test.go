package screens

import (
	"errors"
	"fmt"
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
			tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, width, 800)
			waitForText(t, tester, "Forge search failed")
			if _, ok := tester.Access("Search error"); !ok {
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
			sort, _ := tester.Access("Sort Registry results")
			list, _ := tester.Access("List view")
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
			tester := ui.NewTester(func(c *ui.Context) {
				uiapp.MKShellView(c, uiapp.MKShellOptions{
					Theme: uiapp.MKLight(), Selected: uiapp.MKRegistry, ContentFullWidth: true,
					Content: func(c *ui.Context) { RegistryView(c, state) },
				})
			}, width, 800)
			button, ok := tester.Find("Retry Search")
			if !ok || button.W <= 0 || button.H <= 0 {
				t.Fatalf("retry button missing: %+v", button)
			}
			accessible, ok := tester.AccessByRole(ui.RoleButton, "Retry Search")
			if !ok {
				t.Fatal("retry button is not accessible")
			}
			bounds := accessible.Bounds
			tester.ClickAt(bounds.X+bounds.W/2, bounds.Y+bounds.H/2)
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
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 900, 700)
	waitForText(t, tester, "First mod")
	waitForText(t, tester, "First add-on")
	if _, found := tester.Access("Registry result type"); found {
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
