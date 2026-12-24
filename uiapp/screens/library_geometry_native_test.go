//go:build !js

package screens

import (
	"fmt"
	"math"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestNativeHeadlessLibraryListGeometryAtResponsiveWidths(t *testing.T) {
	f := testkit.NewFixture(t)
	archive := f.WriteArchive("geometry-fixture-with-a-long-name-that-must-not-overlap-the-type", "entry.dll")
	f.InstallArchives(archive)
	workspace := f.Workspace()
	libraryID := *workspace.ActiveLibraryID
	mods := workspace.ModsByLibraryID[libraryID]
	if len(mods) != 1 {
		t.Fatalf("installed fixture mods = %d, want 1: %+v", len(mods), mods)
	}
	mod := mods[0]
	backend := uiapp.NewDesktopBackend(f.App, nil)
	state := NewLibraryState()
	state.View = "list"
	state.TitlebarSearch = true

	for _, size := range []struct{ width, height, left int }{{350, 800, 64}, {800, 800, 200}, {1664, 1105, 200}} {
		for _, theme := range []uiapp.Theme{uiapp.Light(), uiapp.Dark()} {
			t.Run(fmt.Sprintf("%dx%d/dark=%t", size.width, size.height, theme.Dark), func(t *testing.T) {
				tester := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(uiapp.MKMyGoTheme(theme))
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 16, 0, float32(size.left))).Children(func() {
						LibraryViewWithActions(backend, theme, state, nil, nil, nil)
					})
				}, float32(size.width), float32(size.height))
				labels := []string{
					"Mod row: " + mod.Name, "Select " + mod.Name,
					"Enabled: " + mod.Name, "Library toolbar", "List view", "Grid view",
					libraryModTypeLabel(mod.Type), mod.Name,
				}
				var previous []ui.Rect
				stableFrames := 0
				for frame := 0; frame < 10 && stableFrames < 2; frame++ {
					current := make([]ui.Rect, len(labels))
					for i, label := range labels {
						var found bool
						current[i], found = tester.Find(label)
						if !found {
							t.Fatalf("frame %d: missing geometry target %q; rendered text: %q", frame, label, tester.Texts())
						}
						if current[i].W <= 0 || current[i].H <= 0 {
							t.Fatalf("frame %d: target %q has zero bounds: %+v", frame, label, current[i])
						}
					}
					if equalLibraryRects(previous, current) {
						stableFrames++
					} else {
						stableFrames = 0
					}
					previous = current
					tester.Frame()
					tester.Advance(16 * time.Millisecond)
				}
				if stableFrames < 2 {
					t.Fatalf("geometry did not settle after repeated frames: %+v", previous)
				}

				bounds := make(map[string]ui.Rect, len(labels))
				for i, label := range labels {
					bounds[label] = previous[i]
				}
				assertLibraryListGeometry(t, size.width, size.height, mod, bounds)
			})
		}
	}
}

func TestNativeHeadlessLibraryCardDensity(t *testing.T) {
	id := "library"
	mods := []models.ModSummary{{ID: "a", Name: "A"}, {ID: "b", Name: "B"}, {ID: "c", Name: "C"}}
	b := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, ModsByLibraryID: map[string][]models.ModSummary{id: mods}}}
	for _, tc := range []struct {
		width   int
		view    string
		columns int
	}{
		{1280, "grid", 2},
		{700, "grid", 1},
		{1280, "list", 1},
		{700, "list", 1},
		{1280, "icons", 2},
	} {
		t.Run(fmt.Sprintf("%s/%d", tc.view, tc.width), func(t *testing.T) {
			state := NewLibraryState()
			state.View = tc.view
			state.TitlebarSearch = true
			tester := ui.NewTester(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { LibraryViewWithState(b, uiapp.Light(), state, nil, nil) })
			}, float32(tc.width), 1024)
			prefix := "Mod details: "
			if tc.view == "list" {
				prefix = "Mod row: "
			}
			rects := make([]ui.Rect, len(mods))
			for i, mod := range mods {
				box, found := tester.Find(prefix + mod.Name)
				if !found || box.W <= 0 || box.H <= 0 {
					t.Fatalf("card %q missing or empty: %+v", mod.ID, box)
				}
				rects[i] = box
			}
			a, b, c := rects[0], rects[1], rects[2]
			if tc.columns == 2 {
				if a.Y != b.Y || b.X-(a.X+a.W) != 12 || c.X != a.X || c.Y-(a.Y+a.H) != 12 {
					t.Fatalf("want two columns with 12 DIP gaps; got %+v", rects)
				}
			} else if a.X != b.X || b.X != c.X || b.Y-(a.Y+a.H) != 12 || c.Y-(b.Y+b.H) != 12 {
				t.Fatalf("want stacked cards with 12 DIP gaps; got %+v", rects)
			}
		})
	}
}

func TestNativeHeadlessActiveEmptyLibraryFitsResponsiveWidths(t *testing.T) {
	id := "empty-library"
	backend := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id}}
	for _, size := range []struct{ width, height, left int }{{350, 800, 64}, {800, 800, 200}, {1664, 1105, 200}} {
		for _, theme := range []uiapp.Theme{uiapp.Light(), uiapp.Dark()} {
			t.Run(fmt.Sprintf("%dx%d/dark=%t", size.width, size.height, theme.Dark), func(t *testing.T) {
				tester := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(uiapp.MKMyGoTheme(theme))
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 16, 0, float32(size.left))).Children(func() {
						LibraryViewWithActions(backend, theme, NewLibraryState(), nil, func() {}, func() {})
					})
				}, float32(size.width), float32(size.height))
				for _, label := range []string{"No mods installed", "Add an archive or mod folder to get started.", "Manage Library", "Sync", "Add Mod"} {
					box, found := tester.Find(label)
					if !found || box.W <= 0 || box.H <= 0 || box.X < float32(size.left) || box.X+box.W > float32(size.width-16)+1 {
						t.Errorf("%q does not fit the Library pane: found=%v bounds=%+v", label, found, box)
					}
				}
				title, _ := tester.Find("No mods installed")
				helper, _ := tester.Find("Add an archive or mod folder to get started.")
				headerBottom := float32(0)
				for _, label := range []string{"Manage Library", "Sync", "Add Mod"} {
					box, _ := tester.Find(label)
					headerBottom = max(headerBottom, box.Y+box.H)
				}
				wantX := float32(size.left+size.width-16) / 2
				wantY := (headerBottom + 16 + float32(size.height)) / 2
				if math.Abs(float64(title.X+title.W/2-wantX)) > 1 || math.Abs(float64(helper.X+helper.W/2-wantX)) > 1 || math.Abs(float64((title.Y+helper.Y+helper.H)/2-wantY)) > 8 {
					t.Fatalf("empty text not centered in Library: title=%+v helper=%+v center=(%.1f, %.1f)", title, helper, wantX, wantY)
				}
				frame := tester.Image()
				// Sample the text group's clear side and the surrounding app below it.
				if near, surrounding := frame.RGBAAt(size.left+8, int(title.Y+title.H/2)), frame.RGBAAt(size.left+8, size.height-8); near != surrounding {
					t.Fatalf("empty placeholder paints a different background: %v vs %v", near, surrounding)
				}
				if _, found := tester.Find("mod-list-header"); found {
					t.Error("empty Library rendered a row header")
				}
			})
		}
	}
}

func equalLibraryRects(a, b []ui.Rect) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func assertLibraryListGeometry(t *testing.T, width, height int, mod models.ModSummary, bounds map[string]ui.Rect) {
	t.Helper()
	nameCell, typeCell := bounds[mod.Name], bounds[libraryModTypeLabel(mod.Type)]
	enabled, checkbox := bounds["Enabled: "+mod.Name], bounds["Select "+mod.Name]
	row := bounds["Mod row: "+mod.Name]
	if row.H < 90 || nameCell.W <= 0 || nameCell.X+nameCell.W > typeCell.X+1 || typeCell.X+typeCell.W > enabled.X+1 {
		t.Errorf("%dx%d card contents overlap or break the design height: card=%+v name=%+v type=%+v switch=%+v", width, height, row, nameCell, typeCell, enabled)
	}
	for _, cell := range []ui.Rect{checkbox, enabled, typeCell, nameCell} {
		if cell.X < row.X || cell.X+cell.W > row.X+row.W+1 || cell.Y < row.Y || cell.Y+cell.H > row.Y+row.H+1 {
			t.Errorf("%dx%d contents escape card: card=%+v cell=%+v", width, height, row, cell)
		}
	}
	toolbar := bounds["Library toolbar"]
	for _, label := range []string{"List view", "Grid view"} {
		button := bounds[label]
		if button.X < toolbar.X || button.X+button.W > toolbar.X+toolbar.W+1 || button.Y < toolbar.Y || button.Y+button.H > toolbar.Y+toolbar.H+1 {
			t.Errorf("%dx%d %q escapes toolbar: toolbar=%+v button=%+v", width, height, label, toolbar, button)
		}
		if button.X < 0 || button.Y < 0 || button.X+button.W > float32(width) || button.Y+button.H > float32(height) {
			t.Errorf("%dx%d %q escapes viewport: button=%+v", width, height, label, button)
		}
	}
}
