//go:build e2e && !server

package main

import (
	"fmt"
	"math"
	"reflect"
	"sort"
	"testing"

	"github.com/egoist/mygo/ui"
)

func responsiveAbsFloat32(value float32) float32 {
	return float32(math.Abs(float64(value)))
}

type libraryResponsiveMod struct {
	ID, Name, Type string
}

func assertLibraryResponsiveToolbarSettled(t *testing.T, tester *ui.Tester, width, height int, wantSelectedView string) {
	t.Helper()
	viewport := ui.Rect{W: float32(width), H: float32(height)}
	stability := responsiveGeometryStability{}
	var lastErr error
	for frame := 0; frame < 10; frame++ {
		tester.Frame()
		toolbar, found := tester.Find("library.toolbar.panel")
		if !found {
			lastErr = fmt.Errorf("actual Library toolbar panel geometry is not available")
			stability.Observe(false, responsiveGeometrySnapshot{})
			continue
		}
		nodes := tester.AccessAll()
		lastErr = validateLibraryResponsiveToolbar(nodes, toolbar, viewport, wantSelectedView)
		if stability.Observe(lastErr == nil, makeResponsiveGeometrySnapshot(nodes, toolbar, viewport)) {
			return
		}
	}
	t.Fatalf("%dx%d production-root toolbar geometry did not settle: %v; nodes=%+v", width, height, lastErr, tester.AccessAll())
}

func assertLibraryResponsiveListSettled(t *testing.T, tester *ui.Tester, width, height int, mods []libraryResponsiveMod) {
	t.Helper()
	viewport := ui.Rect{W: float32(width), H: float32(height)}
	stability := responsiveGeometryStability{}
	var lastErr error
	for frame := 0; frame < 10; frame++ {
		tester.Frame()
		toolbar, found := tester.Find("library.toolbar.panel")
		if !found {
			lastErr = fmt.Errorf("actual Library toolbar panel geometry is not available")
			stability.Observe(false, responsiveGeometrySnapshot{})
			continue
		}
		nodes := tester.AccessAll()
		lastErr = validateLibraryResponsiveToolbar(nodes, toolbar, viewport, "List view")
		if lastErr == nil {
			lastErr = validateLibraryResponsiveList(nodes, mods, viewport)
		}
		if stability.Observe(lastErr == nil, makeResponsiveGeometrySnapshot(nodes, toolbar, viewport)) {
			return
		}
	}
	t.Fatalf("%dx%d production-root List geometry did not settle: %v; UI=%q nodes=%+v", width, height, lastErr, tester.Texts(), tester.AccessAll())
}

func validateLibraryResponsiveToolbar(nodes []ui.AccessInfo, toolbar, viewport ui.Rect, wantSelectedView string) error {
	if wantSelectedView != "List view" && wantSelectedView != "Grid view" && wantSelectedView != "Icons view" {
		return fmt.Errorf("unknown expected selected Library view %q", wantSelectedView)
	}
	if !settingsInstallValidAccessRect(toolbar) || !settingsInstallValidAccessRect(viewport) {
		return fmt.Errorf("toolbar or viewport has invalid positive DIP bounds: toolbar=%+v viewport=%+v", toolbar, viewport)
	}
	if !rectInsideTolerance(toolbar, viewport, 1) {
		return fmt.Errorf("actual Library toolbar is outside viewport: toolbar=%+v viewport=%+v", toolbar, viewport)
	}
	selectedCount := 0
	for _, label := range []string{"List view", "Grid view", "Icons view"} {
		button, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleButton, label)
		if err != nil {
			return err
		}
		if button.Disabled || !settingsInstallValidAccessRect(button.Bounds) || button.Offscreen {
			return fmt.Errorf("view button %q is disabled, offscreen, or has invalid DIP bounds: %+v", label, button)
		}
		if !rectInsideTolerance(button.Bounds, toolbar, 1) || !rectInsideTolerance(button.Bounds, viewport, 1) {
			return fmt.Errorf("view button %q is not inside actual toolbar and viewport within 1 DIP: button=%+v toolbar=%+v viewport=%+v", label, button.Bounds, toolbar, viewport)
		}
		if button.Checked {
			selectedCount++
		}
		wantChecked := label == wantSelectedView
		if button.Checked != wantChecked || button.Mixed {
			return fmt.Errorf("view button %q checked/mixed=%t/%t, want %t/false: %+v", label, button.Checked, button.Mixed, wantChecked, button)
		}
	}
	if selectedCount != 1 {
		return fmt.Errorf("selected Library view count=%d, want exactly one (%q)", selectedCount, wantSelectedView)
	}
	return nil
}

type responsiveGeometryObservation struct {
	Role                ui.Role
	Name                string
	Bounds              ui.Rect
	Checked, Mixed      bool
	Disabled, Offscreen bool
}

type responsiveGeometrySnapshot struct {
	Viewport ui.Rect
	Toolbar  ui.Rect
	Nodes    []responsiveGeometryObservation
}

type responsiveGeometryStability struct {
	previous    *responsiveGeometrySnapshot
	consecutive int
}

func (s *responsiveGeometryStability) Observe(valid bool, snapshot responsiveGeometrySnapshot) bool {
	if !valid {
		s.previous = nil
		s.consecutive = 0
		return false
	}
	if s.previous != nil && reflect.DeepEqual(*s.previous, snapshot) {
		s.consecutive++
	} else {
		copy := snapshot
		copy.Nodes = append([]responsiveGeometryObservation(nil), snapshot.Nodes...)
		s.previous = &copy
		s.consecutive = 1
	}
	return s.consecutive >= 2
}

func makeResponsiveGeometrySnapshot(nodes []ui.AccessInfo, toolbar, viewport ui.Rect) responsiveGeometrySnapshot {
	snapshot := responsiveGeometrySnapshot{
		Viewport: viewport,
		Toolbar:  toolbar,
		Nodes:    make([]responsiveGeometryObservation, 0, len(nodes)),
	}
	for _, node := range nodes {
		snapshot.Nodes = append(snapshot.Nodes, responsiveGeometryObservation{
			Role: node.Role, Name: node.Name, Bounds: node.Bounds,
			Checked: node.Checked, Mixed: node.Mixed, Disabled: node.Disabled, Offscreen: node.Offscreen,
		})
	}
	sort.Slice(snapshot.Nodes, func(i, j int) bool {
		a, b := snapshot.Nodes[i], snapshot.Nodes[j]
		if fmt.Sprint(a.Role) != fmt.Sprint(b.Role) {
			return fmt.Sprint(a.Role) < fmt.Sprint(b.Role)
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.Bounds.X != b.Bounds.X {
			return a.Bounds.X < b.Bounds.X
		}
		if a.Bounds.Y != b.Bounds.Y {
			return a.Bounds.Y < b.Bounds.Y
		}
		if a.Bounds.W != b.Bounds.W {
			return a.Bounds.W < b.Bounds.W
		}
		if a.Bounds.H != b.Bounds.H {
			return a.Bounds.H < b.Bounds.H
		}
		if a.Checked != b.Checked {
			return !a.Checked
		}
		if a.Mixed != b.Mixed {
			return !a.Mixed
		}
		if a.Disabled != b.Disabled {
			return !a.Disabled
		}
		return !a.Offscreen && b.Offscreen
	})
	return snapshot
}

func validateLibraryResponsiveList(nodes []ui.AccessInfo, mods []libraryResponsiveMod, viewport ui.Rect) error {
	list, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleScroll, "Mod list")
	if err != nil {
		return err
	}
	if !settingsInstallAccessRectInside(list, list.Bounds, viewport) {
		return fmt.Errorf("actual Mod list scroll is offscreen or outside viewport: list=%+v viewport=%+v", list, viewport)
	}
	header, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleGroup, "mod-list-header")
	if err != nil {
		return err
	}
	if !settingsInstallAccessRectInside(header, header.Bounds, viewport) {
		return fmt.Errorf("List header is offscreen or outside viewport: header=%+v viewport=%+v", header, viewport)
	}
	nameHeader, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleText, "Name")
	if err != nil {
		return err
	}
	typeHeader, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleText, "Type")
	if err != nil {
		return err
	}
	statusHeader, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleText, "Enabled")
	if err != nil {
		return err
	}
	for label, node := range map[string]ui.AccessInfo{"Name header": nameHeader, "Type header": typeHeader, "Enabled header": statusHeader} {
		if !settingsInstallAccessRectInside(node, node.Bounds, header.Bounds) || !settingsInstallAccessRectInside(node, node.Bounds, viewport) {
			return fmt.Errorf("%s is not positively visible inside List header and viewport: node=%+v header=%+v viewport=%+v", label, node, header.Bounds, viewport)
		}
	}
	for _, mod := range mods {
		row, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleGroup, "mod."+mod.ID)
		if err != nil {
			return err
		}
		if !settingsInstallAccessRectInside(row, row.Bounds, list.Bounds) || !settingsInstallAccessRectInside(row, row.Bounds, viewport) {
			return fmt.Errorf("actual row for ID %q is clipped by Mod list or viewport: row=%+v list=%+v viewport=%+v", mod.ID, row, list.Bounds, viewport)
		}
		nameCell, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleText, mod.Name)
		if err != nil {
			return fmt.Errorf("row %q name cell: %w", mod.ID, err)
		}
		if err := requireResponsiveCellVisible(nameCell, row, list, viewport); err != nil {
			return fmt.Errorf("row %q name cell: %w", mod.ID, err)
		}
		if delta := responsiveAbsFloat32(nameHeader.Bounds.X - nameCell.Bounds.X); delta > 1 {
			return fmt.Errorf("name header/cell x differs by %g DIP for row %q: header=%+v cell=%+v", delta, mod.ID, nameHeader, nameCell)
		}
		typeCell, err := uniqueResponsiveTextWithinRow(nodes, mod.Type, row)
		if err != nil {
			return fmt.Errorf("row %q type cell: %w", mod.ID, err)
		}
		if err := requireResponsiveCellVisible(typeCell, row, list, viewport); err != nil {
			return fmt.Errorf("row %q type cell: %w", mod.ID, err)
		}
		if delta := responsiveAbsFloat32(typeHeader.Bounds.X - typeCell.Bounds.X); delta > 1 {
			return fmt.Errorf("type header/cell x differs by %g DIP for row %q: header=%+v cell=%+v", delta, mod.ID, typeHeader, typeCell)
		}
		checkbox, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleCheckBox, "Select "+mod.Name)
		if err != nil {
			return fmt.Errorf("row %q checkbox: %w", mod.ID, err)
		}
		if !settingsInstallAccessRectInside(checkbox, checkbox.Bounds, row.Bounds) || !settingsInstallAccessRectInside(checkbox, checkbox.Bounds, list.Bounds) || !settingsInstallAccessRectInside(checkbox, checkbox.Bounds, viewport) {
			return fmt.Errorf("checkbox for %q is not positively visible inside exact ID row, Mod list, and viewport: checkbox=%+v row=%+v list=%+v viewport=%+v", mod.ID, checkbox, row.Bounds, list.Bounds, viewport)
		}
		switchNode, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleSwitch, "Enabled: "+mod.Name)
		if err != nil {
			return fmt.Errorf("row %q enabled switch: %w", mod.ID, err)
		}
		if !settingsInstallAccessRectInside(switchNode, switchNode.Bounds, row.Bounds) || !settingsInstallAccessRectInside(switchNode, switchNode.Bounds, list.Bounds) || !settingsInstallAccessRectInside(switchNode, switchNode.Bounds, viewport) {
			return fmt.Errorf("switch for %q is not positively visible inside exact ID row, Mod list, and viewport: switch=%+v row=%+v list=%+v viewport=%+v", mod.ID, switchNode, row.Bounds, list.Bounds, viewport)
		}
		if delta := responsiveAbsFloat32(switchNode.Bounds.X - statusHeader.Bounds.X - 8); delta > 1 {
			return fmt.Errorf("enabled switch inset differs from production 8 DIP relation by %g for row %q: header=%+v switch=%+v", delta, mod.ID, statusHeader, switchNode)
		}
	}
	return nil
}

func requireResponsiveCellVisible(cell, row, list ui.AccessInfo, viewport ui.Rect) error {
	for label, parent := range map[string]ui.Rect{"exact ID row": row.Bounds, "Mod list scroll": list.Bounds, "viewport": viewport} {
		if cell.Offscreen || !settingsInstallValidAccessRect(cell.Bounds) || !hasPositiveRectIntersection(cell.Bounds, parent) {
			return fmt.Errorf("cell has no positive visible intersection with %s: cell=%+v parent=%+v", label, cell.Bounds, parent)
		}
	}
	return nil
}

func uniqueResponsiveTextWithinRow(nodes []ui.AccessInfo, text string, row ui.AccessInfo) (ui.AccessInfo, error) {
	var found ui.AccessInfo
	count := 0
	for _, node := range nodes {
		if node.Role == ui.RoleText && node.Name == text && hasPositiveRectIntersection(node.Bounds, row.Bounds) {
			found = node
			count++
		}
	}
	if count != 1 {
		return ui.AccessInfo{}, fmt.Errorf("text cell %q intersects exact row %q %d times; want exactly one", text, row.Name, count)
	}
	return found, nil
}

func hasPositiveRectIntersection(a, b ui.Rect) bool {
	if !settingsInstallValidAccessRect(a) || !settingsInstallValidAccessRect(b) {
		return false
	}
	return min(a.X+a.W, b.X+b.W) > max(a.X, b.X) && min(a.Y+a.H, b.Y+b.H) > max(a.Y, b.Y)
}

func rectInsideTolerance(inner, outer ui.Rect, tolerance float32) bool {
	return settingsInstallValidAccessRect(inner) && settingsInstallValidAccessRect(outer) &&
		inner.X >= outer.X-tolerance && inner.Y >= outer.Y-tolerance &&
		inner.X+inner.W <= outer.X+outer.W+tolerance && inner.Y+inner.H <= outer.Y+outer.H+tolerance
}

func TestLibraryResponsiveGeometryPredicates(t *testing.T) {
	viewport := ui.Rect{W: 350, H: 800}
	toolbar := ui.Rect{X: 64, Y: 60, W: 270, H: 56}
	viewButtons := []ui.AccessInfo{
		{Role: ui.RoleButton, Name: "List view", Bounds: ui.Rect{X: 230, Y: 72, W: 30, H: 32}},
		{Role: ui.RoleButton, Name: "Grid view", Bounds: ui.Rect{X: 264, Y: 72, W: 30, H: 32}, Checked: true},
		{Role: ui.RoleButton, Name: "Icons view", Bounds: ui.Rect{X: 298, Y: 72, W: 30, H: 32}},
	}
	if err := validateLibraryResponsiveToolbar(viewButtons, toolbar, viewport, "Grid view"); err != nil {
		t.Fatalf("valid initial Grid selection rejected: %v", err)
	}
	listSelectedButtons := append([]ui.AccessInfo(nil), viewButtons...)
	listSelectedButtons[0].Checked = true
	listSelectedButtons[1].Checked = false
	if err := validateLibraryResponsiveToolbar(listSelectedButtons, toolbar, viewport, "List view"); err != nil {
		t.Fatalf("valid List selection after click rejected: %v", err)
	}
	for _, tc := range []struct {
		name   string
		mutate func([]ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "no view selected", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[1].Checked = false
			return nodes
		}},
		{name: "multiple views selected", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[0].Checked = true
			return nodes
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]ui.AccessInfo(nil), viewButtons...)
			nodes = tc.mutate(nodes)
			if err := validateLibraryResponsiveToolbar(nodes, toolbar, viewport, "Grid view"); err == nil {
				t.Fatal("invalid selected-view evidence passed validation")
			}
		})
	}

	mods := []libraryResponsiveMod{{ID: "geometry-id", Name: "geometry-name", Type: "server"}}
	base := []ui.AccessInfo{
		{Role: ui.RoleScroll, Name: "Mod list", Bounds: ui.Rect{X: 64, Y: 200, W: 270, H: 500}},
		{Role: ui.RoleGroup, Name: "mod-list-header", Bounds: ui.Rect{X: 64, Y: 160, W: 270, H: 32}},
		{Role: ui.RoleText, Name: "Name", Bounds: ui.Rect{X: 112, Y: 164, W: 40, H: 20}},
		{Role: ui.RoleText, Name: "Type", Bounds: ui.Rect{X: 160, Y: 164, W: 40, H: 20}},
		{Role: ui.RoleText, Name: "Enabled", Bounds: ui.Rect{X: 264, Y: 164, W: 60, H: 20}},
		{Role: ui.RoleGroup, Name: "mod.geometry-id", Bounds: ui.Rect{X: 64, Y: 200, W: 270, H: 48}},
		{Role: ui.RoleCheckBox, Name: "Select geometry-name", Bounds: ui.Rect{X: 64, Y: 210, W: 16, H: 16}},
		{Role: ui.RoleText, Name: "geometry-name", Bounds: ui.Rect{X: 112, Y: 210, W: 48, H: 20}},
		{Role: ui.RoleText, Name: "server", Bounds: ui.Rect{X: 160, Y: 210, W: 80, H: 20}},
		{Role: ui.RoleSwitch, Name: "Enabled: geometry-name", Bounds: ui.Rect{X: 272, Y: 208, W: 52, H: 28}},
	}
	if err := validateLibraryResponsiveList(base, mods, viewport); err != nil {
		t.Fatalf("valid production-column relationship predicate rejected: %v", err)
	}
	for _, tc := range []struct {
		name   string
		mutate func([]ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "view button escapes toolbar", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[0].Bounds.X = 332
			return nodes
		}},
		{name: "duplicate List view button", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { return append(nodes, nodes[0]) }},
		{name: "disabled List view button", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[0].Disabled = true; return nodes }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]ui.AccessInfo(nil), viewButtons...)
			nodes = tc.mutate(nodes)
			if err := validateLibraryResponsiveToolbar(nodes, toolbar, viewport, "Grid view"); err == nil {
				t.Fatal("invalid responsive toolbar evidence passed validation")
			}
		})
	}
	for _, tc := range []struct {
		name   string
		mutate func([]ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "checkbox escapes exact row", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[6].Bounds.X = 30
			return nodes
		}},
		{name: "row clipped by Mod list scroll", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[5].Bounds.Y = 680
			return nodes
		}},
		{name: "offscreen name cell", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[7].Offscreen = true
			return nodes
		}},
		{name: "duplicate exact ID row", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { return append(nodes, nodes[5]) }},
		{name: "name column x mismatch", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[7].Bounds.X += 2
			return nodes
		}},
		{name: "type column x mismatch", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[8].Bounds.X += 2
			return nodes
		}},
		{name: "enabled switch inset mismatch", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[9].Bounds.X += 2
			return nodes
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]ui.AccessInfo(nil), base...)
			nodes = tc.mutate(nodes)
			if err := validateLibraryResponsiveList(nodes, mods, viewport); err == nil {
				t.Fatal("invalid responsive row/header/cell evidence passed validation")
			}
		})
	}
}

func TestResponsiveGeometryStabilityRequiresConsecutiveMatchingFrames(t *testing.T) {
	snapshot := responsiveGeometrySnapshot{
		Viewport: ui.Rect{W: 350, H: 800},
		Toolbar:  ui.Rect{X: 64, Y: 60, W: 270, H: 56},
		Nodes: []responsiveGeometryObservation{
			{Role: ui.RoleScroll, Name: "Mod list", Bounds: ui.Rect{X: 64, Y: 200, W: 270, H: 500}},
			{Role: ui.RoleGroup, Name: "mod.fixture-id", Bounds: ui.Rect{X: 64, Y: 200, W: 270, H: 48}},
			{Role: ui.RoleButton, Name: "List view", Bounds: ui.Rect{X: 230, Y: 72, W: 30, H: 32}, Checked: true},
		},
	}
	var stability responsiveGeometryStability
	if stability.Observe(true, snapshot) {
		t.Fatal("one valid frame passed the consecutive-frame requirement")
	}
	if !stability.Observe(true, snapshot) {
		t.Fatal("two consecutive matching valid frames did not settle")
	}

	changed := snapshot
	changed.Nodes = append([]responsiveGeometryObservation(nil), snapshot.Nodes...)
	changed.Nodes[1].Bounds.Y++
	if stability.Observe(true, changed) {
		t.Fatal("changed row geometry did not reset stable-frame count")
	}
	if !stability.Observe(true, changed) {
		t.Fatal("matching frames after row geometry change did not settle")
	}

	if stability.Observe(false, changed) {
		t.Fatal("invalid geometry passed the stable-frame requirement")
	}
	if stability.Observe(true, changed) {
		t.Fatal("valid frame immediately after invalid evidence did not restart stability")
	}
}
