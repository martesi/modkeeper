package screens

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestLibraryAddFolderHoverKeepsArchiveAction(t *testing.T) {
	for _, tc := range []struct {
		name   string
		width  int
		native bool
	}{
		{"wide-desktop", 900, true},
		{"narrow-desktop", 350, true},
		{"web", 900, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			archives, folders := 0, 0
			b, state := populatedBackend(), NewLibraryState()
			if tc.native {
				state.PickModFolder = func() { folders++ }
			}
			tester := ui.NewTester(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					LibraryViewWithState(b, uiapp.Light(), state, func() { archives++ }, nil)
				})
			}, float32(tc.width), 700)
			if _, visible := tester.AccessByRole(ui.RoleButton, "Add Folder"); visible {
				t.Fatal("folder action visible before hovering")
			}
			add, ok := tester.AccessByRole(ui.RoleButton, "Add Mod")
			if !ok {
				t.Fatal("Add Mod not visible")
			}
			tester.MoveTo(ui.Point{X: add.Bounds.X + add.Bounds.W/2, Y: add.Bounds.Y + add.Bounds.H/2})
			folder, visible := tester.AccessByRole(ui.RoleButton, "Add Folder")
			if visible != tc.native {
				t.Fatalf("hover shows folder action=%t; want %t", visible, tc.native)
			}
			if tc.native {
				if folder.Bounds.X < 0 || folder.Bounds.X+folder.Bounds.W > float32(tc.width) {
					t.Fatalf("folder action outside viewport: %+v", folder.Bounds)
				}
				fromX, fromY := add.Bounds.X+add.Bounds.W/2, add.Bounds.Y+add.Bounds.H/2
				toX, toY := folder.Bounds.X+folder.Bounds.W/2, folder.Bounds.Y+folder.Bounds.H/2
				for step := 1; step <= 8; step++ {
					fraction := float32(step) / 8
					tester.MoveTo(ui.Point{X: fromX + (toX-fromX)*fraction, Y: fromY + (toY-fromY)*fraction})
					tester.Advance(10 * time.Millisecond)
					if _, visible := tester.AccessByRole(ui.RoleButton, "Add Folder"); !visible {
						t.Fatalf("folder action hid during pointer transit at step %d", step)
					}
				}
				tester.MoveTo(ui.Point{X: 8, Y: 600})
				tester.Advance(200 * time.Millisecond)
				if _, visible := tester.AccessByRole(ui.RoleButton, "Add Folder"); visible {
					t.Fatal("folder action remains after pointer leaves")
				}
				tester.MoveTo(ui.Point{X: fromX, Y: fromY})
				tester.MoveTo(ui.Point{X: toX, Y: toY})
				clickLibraryActions(t, tester, "Add Folder")
				if folders != 1 || archives != 0 {
					t.Fatalf("folder click: folders=%d archives=%d", folders, archives)
				}
			}
			clickLibraryActions(t, tester, "Add Mod")
			if archives != 1 {
				t.Fatalf("archive click count = %d", archives)
			}
		})
	}
}

func TestLibraryAddFolderKeyboard(t *testing.T) {
	folders := 0
	tester := ui.NewTester(func() {
		ui.Row().Children(func() { libraryAddActions(func() {}, func() { folders++ }) })
	}, 400, 300)
	tester.Key(0, ui.KeyTab)
	if !tester.Focused("Add Mod") {
		t.Fatal("Tab did not focus Add Mod")
	}
	tester.Key(0, ui.KeyTab)
	if !tester.Focused("Add Folder") {
		t.Fatal("Tab from Add Mod did not focus Add Folder")
	}
	tester.Key(0, ui.KeyEnter)
	if folders != 1 {
		t.Fatalf("folder callback count = %d", folders)
	}
}

func TestLibraryRowDeleteOnlyTargetsItsMod(t *testing.T) {
	for _, view := range []string{"grid", "list"} {
		t.Run(view, func(t *testing.T) {
			b, state := populatedBackend(), NewLibraryState()
			state.View = view
			tester := ui.NewTester(func() {
				LibraryViewWithState(b, uiapp.Light(), state, nil, nil)
			}, 400, 700)
			if _, visible := tester.AccessByRole(ui.RoleButton, "Delete mod"); visible {
				t.Fatal("Delete mod has a standalone button")
			}
			clickLibraryActions(t, tester, "Select Mod 10", "More options for Mod 2")
			if _, visible := tester.AccessByRole(ui.RoleMenuItem, "Delete mod"); !visible {
				t.Fatal("Delete mod is missing from the row menu")
			}
			clickLibraryActions(t, tester, "Delete mod")
			if _, ok := tester.AccessByRole(ui.RoleDialog, "Remove Mod 2?"); !ok || !tester.Focused("Cancel") {
				t.Fatalf("missing named confirmation: %q", tester.Texts())
			}
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			if !tester.Focused("More options for Mod 2") {
				t.Fatal("Escape lost the mod menu trigger")
			}
			clickLibraryActions(t, tester, "More options for Mod 2", "Delete mod", "Cancel", "More options for Mod 2", "Delete mod", "Remove mod")
			waitForLibrary(t, func() bool { b.mu.Lock(); defer b.mu.Unlock(); return len(b.actions) == 1 })
			b.mu.Lock()
			defer b.mu.Unlock()
			got := b.actions[0]
			if got.Action != models.BulkActionDelete || len(got.ModIDs) != 1 || got.ModIDs[0] != "m1" || !state.Selection["m2"] {
				t.Fatalf("per-row delete sent %+v; selection=%v", got, state.Selection)
			}
		})
	}
}

func TestLibraryBulkActionsFollowSelection(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width int
	}{{"narrow", 360}, {"wide", 900}} {
		t.Run(tc.name, func(t *testing.T) {
			b, state := populatedBackend(), NewLibraryState()
			tester := ui.NewTester(func() {
				LibraryViewWithState(b, uiapp.Light(), state, nil, nil)
			}, float32(tc.width), 700)
			if _, visible := tester.AccessByRole(ui.RoleButton, "Bulk actions"); visible {
				t.Fatal("bulk action visible without selection")
			}
			clickLibraryActions(t, tester, "Select Mod 10", "Bulk actions")
			if !tester.HasText("Delete selected") {
				t.Fatal("bulk action menu did not open")
			}
			clickLibraryActions(t, tester, "Select Mod 10")
			tester.Frame()
			if _, visible := tester.AccessByRole(ui.RoleButton, "Bulk actions"); visible || tester.HasText("Delete selected") {
				t.Fatal("bulk control or menu visible after selection cleared")
			}
		})
	}
}

func TestLibraryBadgeAndRowActionsFitLongNames(t *testing.T) {
	for _, view := range []string{"grid", "list"} {
		for _, tc := range []struct {
			label, version string
			kind           models.ModType
			short          bool
		}{
			{"Server", "123.456.789-very-long-test-version", models.ModTypeServer, false},
			{"Client + Server", "1.3.1", models.ModTypeBoth, true},
			{"Client + Server", "123.456.789-very-long-test-version", models.ModTypeBoth, false},
		} {
			t.Run(view+"/"+tc.label+"/"+tc.version, func(t *testing.T) {
				const name = "Long mod name that should be shortened to fit next to both tags"
				id := "lib"
				b := &libraryBackend{workspace: &models.LibraryWorkspace{
					ActiveLibraryID: &id,
					ModsByLibraryID: map[string][]models.ModSummary{id: {
						{ID: "mod", LibraryID: id, Name: name, Type: tc.kind, Version: &tc.version},
					}},
				}}
				state := NewLibraryState()
				state.View = view
				tester := ui.NewTester(func() { LibraryViewWithState(b, uiapp.Light(), state, nil, nil) }, 350, 700)
				title, titleFound := tester.Find(name)
				kind, kindFound := tester.Find(tc.label)
				tag, tagFound := tester.Find(tc.version)
				enable, enableFound := tester.AccessByRole(ui.RoleSwitch, "Enabled: "+name)
				more, moreFound := tester.AccessByRole(ui.RoleMenuButton, "More options for "+name)
				if !titleFound || !kindFound || !tagFound || !enableFound || !moreFound {
					t.Fatalf("missing card details: %q", tester.Texts())
				}
				if title.W < 22 || kind.W == 0 || tag.W == 0 || title.X+title.W > kind.X || kind.X+kind.W > tag.X ||
					tag.X+tag.W > enable.Bounds.X || enable.Bounds.X+enable.Bounds.W > more.Bounds.X ||
					more.Bounds.X+more.Bounds.W > 350 {
					t.Fatalf("overlapping or clipped row: title=%+v type=%+v version=%+v switch=%+v more=%+v",
						title, kind, tag, enable.Bounds, more.Bounds)
				}
				if tc.short && tag.W < 25 {
					t.Fatalf("short version should fit rather than become an ellipsis: %+v", tag)
				}
			})
		}
	}
}

func clickLibraryActions(t *testing.T, tester *ui.Tester, actions ...string) {
	t.Helper()
	for _, action := range actions {
		if err := tester.Click(action); err != nil {
			t.Fatal(err)
		}
	}
}
