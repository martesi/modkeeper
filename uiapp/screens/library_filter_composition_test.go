package screens

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestLibraryComposesFiltersAndClearsThemIndependently(t *testing.T) {
	b, state := populatedBackend(), NewLibraryState()
	b.workspace.ModsByLibraryID["lib"] = []models.ModSummary{
		{ID: "target", LibraryID: "lib", Name: "Beacon Server", Type: models.ModTypeServer, IsEnabled: true},
		{ID: "other-name", LibraryID: "lib", Name: "Atlas Server", Type: models.ModTypeServer, IsEnabled: true},
		{ID: "other-type", LibraryID: "lib", Name: "Beacon Client", Type: models.ModTypeClient, IsEnabled: true},
		{ID: "other-status", LibraryID: "lib", Name: "Beacon Offline", Type: models.ModTypeServer},
	}
	state.LibraryID = "lib"
	state.Selection["other-name"] = true
	tester := ui.NewTester(func() { LibraryViewWithState(b, uiapp.Light(), state, nil, nil) }, 900, 700)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	filter := func(label string) {
		t.Helper()
		click("Filter")
		click(label)
	}
	assertVisible := func(name string, want bool) {
		t.Helper()
		if got := tester.HasText(name); got != want {
			t.Fatalf("%s visible = %t, want %t; texts=%q", name, got, want, tester.Texts())
		}
	}
	click("Search mods")
	tester.Type("beacon")
	tester.Frame()
	filter("Enabled only")
	filter("Server mods")
	assertVisible("Beacon Server", true)
	assertVisible("Atlas Server", false)
	assertVisible("Beacon Client", false)
	assertVisible("Beacon Offline", false)

	click("Search mods")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Key(0, ui.KeyBackspace)
	tester.Frame()
	assertVisible("Atlas Server", true)
	assertVisible("Beacon Client", false)
	assertVisible("Beacon Offline", false)
	if !state.Selection["other-name"] {
		t.Fatal("clearing search lost the hidden selection")
	}

	click("Search mods")
	tester.Type("beacon")
	tester.Frame()
	filter("All statuses")
	filter("All types")
	assertVisible("Beacon Server", true)
	assertVisible("Atlas Server", false)
	assertVisible("Beacon Client", true)
	assertVisible("Beacon Offline", true)
	if !state.Selection["other-name"] {
		t.Fatal("clearing filters lost the hidden selection")
	}
}
