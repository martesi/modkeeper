//go:build !js

package uiapp_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestRootSearchKeepsSeparatePageQueriesAndSubmitsRegistry(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	var library, registry, submitted string
	uiapp.RegisterRootScreens(func(_ uiapp.Backend, _ *uiapp.EventBus, _ func()) uiapp.RootScreens {
		return uiapp.RootScreens{
			Library:                func(c *ui.Context, _ uiapp.Theme) { ui.Text(c, "Library") },
			SetSearchQuery:         func(query string) { library = query },
			LibrarySearchQuery:     func() string { return library },
			SetRegistrySearchQuery: func(query string) { registry = query },
			SubmitRegistrySearch:   func(_ *ui.Context, query string) { submitted = query },
		}
	})
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyF)
	if !tester.Focused("Search mods") {
		t.Fatal("Ctrl+F did not focus Library search")
	}
	tester.Type("library query")
	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Search Forge"); err != nil {
		t.Fatal(err)
	}
	tester.Type("forge query")
	tester.Key(0, ui.KeyEnter)
	if library != "library query" || registry != "forge query" || submitted != registry {
		t.Fatalf("library=%q, registry=%q, submitted=%q", library, registry, submitted)
	}
}
