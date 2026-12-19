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
	tester := ui.NewTester(func() {
		LibraryViewWithState(backend, uiapp.Light(), state, nil, nil)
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
		role := ui.RoleButton
		if label == "Sort" {
			role = ui.RoleMenuButton
		}
		button, ok := tester.AccessByRole(role, label)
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
	if desc, ok := tester.AccessByRole(ui.RoleMenuItemRadio, "Status (disabled first)"); !ok || !desc.Checked {
		t.Fatalf("reselect did not expose the descending status sort: %+v", desc)
	}
	click("Name")
	assertPopup("Sort", false)
	assertPopup("Filter", false)
	click("Filter")
	assertPopup("Filter", true)
	assertOrder("Mod 2", "Mod 10")
}

func TestLibrarySortKeyboardAndPointer(t *testing.T) {
	for _, view := range []string{"list", "grid"} {
		t.Run(view, func(t *testing.T) {
			backend := populatedBackend()
			state := NewLibraryState()
			state.TitlebarSearch, state.View = true, view
			tester := ui.NewTester(func() {
				LibraryViewWithState(backend, uiapp.Light(), state, nil, nil)
			}, 350, 800)
			click := func(name string) {
				t.Helper()
				if err := tester.Click(name); err != nil {
					t.Fatal(err)
				}
			}
			check := func(focus, mode, first string) {
				t.Helper()
				tester.Frame()
				trigger, ok := tester.AccessByRole(ui.RoleMenuButton, "Sort")
				if !ok || trigger.Expanded != (focus != "Sort") || !tester.Focused(focus) || state.Sort != mode {
					t.Fatalf("want focus %q, mode %q; got mode %q, trigger %+v, nodes %+v", focus, mode, state.Sort, trigger, tester.AccessAll())
				}
				if focus != "Sort" {
					row, ok := tester.AccessByRole(ui.RoleMenuItemRadio, focus)
					if !ok || !row.Focused || row.Bounds.X < 0 || row.Bounds.X+row.Bounds.W > 350 || row.Bounds.Y < trigger.Bounds.Y+trigger.Bounds.H {
						t.Fatalf("focused sort option missing or out of bounds: %+v", row)
					}
				}
				a, foundA := tester.Find("Mod 2")
				b, foundB := tester.Find("Mod 10")
				if !foundA || !foundB || a.Y == b.Y || (a.Y < b.Y) != (first == "Mod 2") {
					t.Fatalf("want %q first, Mod 2=%+v, Mod 10=%+v", first, a, b)
				}
			}

			if err := tester.Focus("Sort"); err != nil {
				t.Fatal(err)
			}
			tester.Key(0, ui.KeyEnter)
			check("Name (A–Z)", "name-asc", "Mod 2")
			tester.Key(0, ui.KeyDown)
			check("Status", "name-asc", "Mod 2")
			tester.Key(0, ui.KeyUp)
			check("Name (A–Z)", "name-asc", "Mod 2")
			tester.Key(0, ui.KeyEscape)
			check("Sort", "name-asc", "Mod 2")
			tester.Key(0, ui.KeyEnter)
			tester.Key(0, ui.KeySpace)
			check("Sort", "name-desc", "Mod 10")
			tester.Key(0, ui.KeyUp)
			check("Status", "name-desc", "Mod 10")
			tester.Key(0, ui.KeyEnter)
			check("Sort", "status-asc", "Mod 2")
			tester.Key(0, ui.KeySpace)
			tester.Key(0, ui.KeyDown)
			check("Status (enabled first)", "status-asc", "Mod 2")
			tester.Key(0, ui.KeyEnter)
			check("Sort", "status-desc", "Mod 10")

			click("Sort")
			tester.Key(0, ui.KeyEscape)
			check("Sort", "status-desc", "Mod 10")
			click("Sort")
			click("Status (disabled first)")
			check("Sort", "status-asc", "Mod 2")
			click("Sort")
			click("Name")
			check("Sort", "name-asc", "Mod 2")
			click("Sort")
			click("Name (A–Z)")
			check("Sort", "name-desc", "Mod 10")
			click("Sort")
			tester.ClickAt(ui.Point{X: 5, Y: 790})
			if trigger, ok := tester.AccessByRole(ui.RoleMenuButton, "Sort"); !ok || trigger.Expanded || state.Sort != "name-desc" {
				t.Fatalf("outside press changed sort or left popup open: %+v, %q", trigger, state.Sort)
			}
			if backend.activateCalls != 0 || len(backend.actions) != 0 || len(state.Selection) != 0 {
				t.Fatal("sorting changed library, mods or selection")
			}
		})
	}
}
