package screens

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
)

func TestLibraryToolbarStatusSort(t *testing.T) {
	backend := populatedBackend()
	state := NewLibraryState()
	state.TitlebarSearch = true
	state.View = "list"
	tester := ui.NewTester(func(c *ui.Context) {
		LibraryViewWithState(c, backend, uiapp.Light(), state, nil, nil)
	}, 350, 800)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	assertOrder := func(first, second string) {
		t.Helper()
		a, foundA := tester.AccessByRole(ui.RoleGroup, "Mod row: "+first)
		b, foundB := tester.AccessByRole(ui.RoleGroup, "Mod row: "+second)
		if !foundA || !foundB || a.Bounds.Y >= b.Bounds.Y {
			t.Fatalf("want %s before %s; got %+v, %+v", first, second, a, b)
		}
	}
	assertPopup := func(label string, open bool) {
		t.Helper()
		button, ok := tester.AccessByRole(ui.RoleButton, label)
		if !ok || button.HasPopup != ui.PopupMenu || button.Expanded != open {
			t.Fatalf("incorrect %s popup state (open=%t): %+v", label, open, button)
		}
	}
	assertPopup("Sort", false)
	click("Sort")
	assertPopup("Sort", true)
	if !tester.HasText("Name") || !tester.HasText("Status") {
		t.Fatalf("sort labels do not match the design: %q", tester.Texts())
	}
	click("Status")
	assertOrder("Mod 2", "Mod 10")
	click("Sort")
	click("Status (enabled first)")
	assertOrder("Mod 10", "Mod 2")
	click("Sort")
	if desc, ok := tester.AccessByRole(ui.RoleRadio, "Status (disabled first)"); !ok || !desc.Checked {
		t.Fatalf("reselect did not expose the descending status sort: %+v", desc)
	}
	click("Name")
	assertPopup("Sort", false)
	assertPopup("Filter", false)
	click("Filter")
	assertPopup("Filter", true)
	assertOrder("Mod 2", "Mod 10")
}
