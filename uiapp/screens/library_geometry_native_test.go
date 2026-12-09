//go:build !js

package screens

import (
	"fmt"
	"testing"
	"time"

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
				tester := ui.NewTester(func(c *ui.Context) {
					c.SetTheme(uiapp.MKMyGoTheme(theme))
					ui.Column(c).FillWidth().FillHeight().Padding(0, 16, 0, float32(size.left)).Children(func() {
						LibraryViewWithActions(c, backend, theme, state, nil, nil, nil)
					})
				}, size.width, size.height)
				labels := []string{
					"Name", "Type", "Enabled", "mod-list-header", "mod." + mod.ID, "Select " + mod.Name,
					"Enabled: " + mod.Name, "library.toolbar.panel", "List view", "Grid view", "Icons view",
					string(mod.Type), mod.Name,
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

func TestNativeHeadlessActiveEmptyLibraryFitsResponsiveWidths(t *testing.T) {
	id := "empty-library"
	backend := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id}}
	for _, size := range []struct{ width, height, left int }{{350, 800, 64}, {800, 800, 200}, {1664, 1105, 200}} {
		for _, theme := range []uiapp.Theme{uiapp.Light(), uiapp.Dark()} {
			t.Run(fmt.Sprintf("%dx%d/dark=%t", size.width, size.height, theme.Dark), func(t *testing.T) {
				tester := ui.NewTester(func(c *ui.Context) {
					c.SetTheme(uiapp.MKMyGoTheme(theme))
					ui.Column(c).FillWidth().FillHeight().Padding(0, 16, 0, float32(size.left)).Children(func() {
						LibraryViewWithActions(c, backend, theme, NewLibraryState(), nil, func() {}, func() {})
					})
				}, size.width, size.height)
				for _, label := range []string{"No mods installed", "Import mod archives or Sync to discover mods.", "Select archives", "Manage Library", "Sync", "Import archives"} {
					box, found := tester.Find(label)
					if !found || box.W <= 0 || box.H <= 0 || box.X < float32(size.left) || box.X+box.W > float32(size.width-16)+1 {
						t.Errorf("%q does not fit the Library pane: found=%v bounds=%+v", label, found, box)
					}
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
	nameHeader, nameCell := bounds["Name"], bounds[mod.Name]
	typeHeader, typeCell := bounds["Type"], bounds[string(mod.Type)]
	if delta := absFloat32(nameHeader.X - nameCell.X); delta > 1 {
		t.Errorf("%dx%d name header/cell x differs by %g: header=%+v cell=%+v", width, height, delta, nameHeader, nameCell)
	}
	if delta := absFloat32(typeHeader.X - typeCell.X); delta > 1 {
		t.Errorf("%dx%d type header/cell x differs by %g: header=%+v cell=%+v", width, height, delta, typeHeader, typeCell)
	}
	// This 8 px offset is a MyGo layout relation, not a Wails parity measurement.
	statusHeader, enabled := bounds["Enabled"], bounds["Enabled: "+mod.Name]
	if delta := absFloat32(enabled.X - statusHeader.X - 8); delta > 1 {
		t.Errorf("%dx%d MyGo enabled-switch inset differs by %g: header=%+v switch=%+v", width, height, delta, statusHeader, enabled)
	}
	row, checkbox := bounds["mod."+mod.ID], bounds["Select "+mod.Name]
	header := bounds["mod-list-header"]
	// The Wails first row starts about 31 px below the top of the list.
	if delta := row.Y - header.Y; absFloat32(delta-31) > 1 || absFloat32(row.H-36) > 1 {
		t.Errorf("%dx%d want a 31 px header band and 36 px row: header=%+v row=%+v", width, height, header, row)
	}
	// Wails pads the selection cell by 8 px before its checkbox.
	if delta := absFloat32(checkbox.X - header.X - 8); delta > 1 {
		t.Errorf("%dx%d checkbox lacks the 8 px selection inset: header=%+v checkbox=%+v", width, height, header, checkbox)
	}
	if nameCell.W < 56 || nameCell.X+nameCell.W > typeCell.X {
		t.Errorf("%dx%d the long name has no readable, separate column: name=%+v type=%+v", width, height, nameCell, typeCell)
	}
	for _, cell := range []ui.Rect{checkbox, enabled, typeCell, nameCell} {
		if absFloat32(cell.Y+cell.H/2-row.Y-row.H/2) > 1 || cell.X < row.X || cell.X+cell.W > row.X+row.W+1 {
			t.Errorf("%dx%d row contents do not fit or center: row=%+v cell=%+v", width, height, row, cell)
		}
	}
	if checkbox.X < row.X || checkbox.X+checkbox.W > row.X+row.W {
		t.Errorf("%dx%d selection checkbox escapes row: row=%+v checkbox=%+v", width, height, row, checkbox)
	}
	toolbar := bounds["library.toolbar.panel"]
	for _, label := range []string{"List view", "Grid view", "Icons view"} {
		button := bounds[label]
		if button.X < toolbar.X || button.X+button.W > toolbar.X+toolbar.W+1 || button.Y < toolbar.Y || button.Y+button.H > toolbar.Y+toolbar.H+1 {
			t.Errorf("%dx%d %q escapes toolbar: toolbar=%+v button=%+v", width, height, label, toolbar, button)
		}
		if button.X < 0 || button.Y < 0 || button.X+button.W > float32(width) || button.Y+button.H > float32(height) {
			t.Errorf("%dx%d %q escapes viewport: button=%+v", width, height, label, button)
		}
	}
}

func absFloat32(value float32) float32 {
	if value < 0 {
		return -value
	}
	return value
}
