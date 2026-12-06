package screens

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestLibraryLocateFocusesExactModRow(t *testing.T) {
	id := "lib"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, ModsByLibraryID: map[string][]models.ModSummary{id: {{ID: "mod", LibraryID: id, Name: "Example Mod", Type: models.ModTypeClient}}}}}
	state := NewLibraryState()
	state.View = "list"
	state.LocateModID = "mod"
	tester := ui.NewTester(func(c *ui.Context) { LibraryViewWithState(c, b, uiapp.Light(), state, nil, nil) }, 1200, 800)
	if state.LocateModID != "" {
		t.Fatal("locate request was not consumed")
	}
	tester.Frame()
	rowMatches := 0
	rowFocused := false
	nodes := tester.AccessAll()
	for _, node := range nodes {
		if node.Name == "mod.mod" {
			rowMatches++
			rowFocused = node.Focused
		}
	}
	if rowMatches != 1 || !rowFocused {
		t.Fatalf("exact located mod row focus = %t for %d matching nodes; tree=%+v", rowFocused, rowMatches, nodes)
	}
}

func TestLibraryLocateScrollsFocusedOffscreenRowIntoView(t *testing.T) {
	libraryID := "lib"
	mods := make([]models.ModSummary, 0, 20)
	for i := 1; i <= 19; i++ {
		mods = append(mods, models.ModSummary{ID: fmt.Sprintf("offscreen-%02d-id", i), LibraryID: libraryID, Name: fmt.Sprintf("offscreen-%02d", i), Type: models.ModTypeClient})
	}
	const targetName = "offscreen-zz-target"
	targetID := "offscreen-target-id"
	mods = append(mods, models.ModSummary{ID: targetID, LibraryID: libraryID, Name: targetName, Type: models.ModTypeClient})
	b := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &libraryID, ModsByLibraryID: map[string][]models.ModSummary{libraryID: mods}}}
	state := NewLibraryState()
	state.View = "list"
	tester := ui.NewTester(func(c *ui.Context) { LibraryViewWithState(c, b, uiapp.Light(), state, nil, nil) }, 1200, 800)
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	nodes := tester.AccessAll()
	list, listCount := libraryFocusUniqueNode(nodes, ui.RoleScroll, "Mod list")
	target, targetCount := libraryFocusUniqueNode(nodes, ui.RoleGroup, "mod."+targetID)
	first, firstCount := libraryFocusUniqueNode(nodes, ui.RoleGroup, "mod.offscreen-01-id")
	if listCount != 1 || targetCount != 1 || firstCount != 1 || first.Offscreen || !libraryFocusRectInside(list.Bounds, viewport) || !libraryFocusRectInside(first.Bounds, list.Bounds) {
		t.Fatalf("offscreen locate starting rows are not uniquely associated with a visible first row: list=%+v target=%+v first=%+v counts=%d/%d/%d", list, target, first, listCount, targetCount, firstCount)
	}
	if !libraryFocusValidRect(target.Bounds) || libraryFocusRectsIntersect(target.Bounds, list.Bounds) || libraryFocusRectsIntersect(target.Bounds, viewport) {
		t.Fatalf("target row must start with positive bounds fully outside the list and viewport: target=%+v list=%+v viewport=%+v", target, list.Bounds, viewport)
	}
	firstBefore := first.Bounds
	state.LocateModID = targetID
	for range 5 {
		tester.Frame()
	}
	nodes = tester.AccessAll()
	list, listCount = libraryFocusUniqueNode(nodes, ui.RoleScroll, "Mod list")
	target, targetCount = libraryFocusUniqueNode(nodes, ui.RoleGroup, "mod."+targetID)
	first, firstCount = libraryFocusUniqueNode(nodes, ui.RoleGroup, "mod.offscreen-01-id")
	if state.LocateModID != "" || listCount != 1 || targetCount != 1 || firstCount != 1 {
		t.Fatalf("offscreen locate did not settle to one exact target and first row: locate=%q counts=%d/%d/%d; nodes=%+v", state.LocateModID, listCount, targetCount, firstCount, nodes)
	}
	if target.Offscreen || !target.Focused || !libraryFocusRectInside(target.Bounds, list.Bounds) || !libraryFocusRectInside(target.Bounds, viewport) {
		t.Fatalf("located target did not own exact focus inside list and viewport: target=%+v list=%+v viewport=%+v", target, list.Bounds, viewport)
	}
	firstMoved := first.Bounds.Y != firstBefore.Y
	firstClipped := first.Offscreen || !libraryFocusRectInside(first.Bounds, list.Bounds) || !libraryFocusRectInside(first.Bounds, viewport)
	if !firstMoved && !firstClipped {
		t.Fatalf("first row neither moved nor became clipped after locating target: before=%+v after=%+v list=%+v", firstBefore, first, list.Bounds)
	}
}

func libraryFocusUniqueNode(nodes []ui.AccessInfo, role ui.Role, name string) (ui.AccessInfo, int) {
	var found ui.AccessInfo
	count := 0
	for _, node := range nodes {
		if node.Role == role && node.Name == name {
			found = node
			count++
		}
	}
	return found, count
}

func libraryFocusValidRect(rect ui.Rect) bool {
	return rect.W > 0 && rect.H > 0
}

func libraryFocusRectInside(bounds, parent ui.Rect) bool {
	return libraryFocusValidRect(bounds) && libraryFocusValidRect(parent) &&
		bounds.X >= parent.X && bounds.Y >= parent.Y &&
		bounds.X+bounds.W <= parent.X+parent.W && bounds.Y+bounds.H <= parent.Y+parent.H
}

func libraryFocusRectsIntersect(left, right ui.Rect) bool {
	return libraryFocusValidRect(left) && libraryFocusValidRect(right) &&
	left.X < right.X+right.W && right.X < left.X+left.W &&
	left.Y < right.Y+right.H && right.Y < left.Y+left.H
}
