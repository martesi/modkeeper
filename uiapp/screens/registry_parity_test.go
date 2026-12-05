package screens

import (
	"errors"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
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
			track, ok := tester.Find("Registry result type")
			if !ok {
				t.Fatal("result type control is missing")
			}
			addon, ok := tester.Find("Add-ons")
			if !ok || track.X+track.W-(addon.X+addon.W) > 6 {
				t.Fatalf("blank segmented control slot: track=%+v add-ons=%+v", track, addon)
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
