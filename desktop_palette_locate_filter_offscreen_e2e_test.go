//go:build e2e && !server

package main

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
)

// At 540 DIP, fixed shell content leaves a 320-DIP Mod list; the Linux CI
// failure reported the sixteenth row at Y=568. The palette result scroll also
// remains at its 320-DIP cap at this height.
const (
	desktopPaletteOffscreenQuery    = "zz-offscreen-shared-"
	desktopPaletteOffscreenModCount = 16
	desktopPaletteFilterTestWidth   = 1200
	desktopPaletteFilterTestHeight  = 540
)

func desktopPaletteFilterTestViewport() ui.Rect {
	return ui.Rect{W: desktopPaletteFilterTestWidth, H: desktopPaletteFilterTestHeight}
}

type desktopPaletteOffscreenMod struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

type desktopPaletteOffscreenGeometry struct {
	List   ui.AccessInfo
	First  ui.AccessInfo
	Target ui.AccessInfo
}

func desktopPaletteOffscreenModNames() []string {
	names := make([]string, 0, desktopPaletteOffscreenModCount)
	for i := 1; i < desktopPaletteOffscreenModCount; i++ {
		names = append(names, fmt.Sprintf("%s%02d", desktopPaletteOffscreenQuery, i))
	}
	names = append(names, desktopPaletteOffscreenQuery+"zz-target")
	return names
}

func desktopPaletteOffscreenJourney(
	t *testing.T,
	tester *ui.Tester,
	state *screens.LibraryState,
	bus *uiapp.EventBus,
	mods []desktopPaletteOffscreenMod,
	serverModID string,
) {
	t.Helper()
	if len(mods) != len(desktopPaletteOffscreenModNames()) {
		t.Fatalf("offscreen fixture has %d archive-installed mods; want %d", len(mods), len(desktopPaletteOffscreenModNames()))
	}
	if state.Search != "" || state.Status != "all" || state.Type != "all" {
		t.Fatalf("offscreen locate starting Library filters = search/status/type %q/%q/%q; want empty/all/all", state.Search, state.Status, state.Type)
	}
	if state.Sort != "name-asc" {
		t.Fatalf("offscreen locate Library sort = %q; want name-asc", state.Sort)
	}

	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type(desktopPaletteOffscreenQuery)
	if !waitForDesktopPaletteOffscreenSearch(tester, state) {
		t.Fatalf("shared offscreen query did not reach Library search: search=%q; UI=%q", state.Search, tester.Texts())
	}
	if !tester.HasText("Locate") {
		t.Fatalf("shared query did not expose palette Locate results: %q", tester.Texts())
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()

	viewport := desktopPaletteFilterTestViewport()
	expectedRows := append([]desktopPaletteOffscreenMod(nil), mods...)
	geometry, err := validateDesktopPaletteOffscreenPrecondition(tester.AccessAll(), expectedRows, viewport)
	if err != nil {
		t.Fatalf("strict offscreen target precondition failed; do not weaken it: %v; nodes=%+v", err, tester.AccessAll())
	}
	if geometry.Target.Name != "mod."+mods[len(mods)-1].ID {
		t.Fatalf("offscreen target row=%q; expected last archive-installed ID %q", geometry.Target.Name, mods[len(mods)-1].ID)
	}

	// rootModel.paletteItems preserves the active workspace's mod slice order.
	// Use that live order, not the Library's name sort or an assumed ID ordering,
	// to determine how many keyboard moves select the exact target.
	workspace := bus.SessionState().Workspace()
	if workspace == nil || workspace.ActiveLibraryID == nil {
		t.Fatalf("production root has no active workspace while deriving palette order: %+v", workspace)
	}
	wantByID := make(map[string]string, len(mods))
	for _, mod := range mods {
		wantByID[mod.ID] = mod.Name
	}
	var paletteOrder []string
	workspaceTargetIndex := -1
	for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
		if !strings.Contains(strings.ToLower(mod.Name), desktopPaletteOffscreenQuery) {
			continue
		}
		if wantByID[mod.ID] != mod.Name {
			t.Fatalf("workspace palette candidate ID/name=%q/%q does not match captured archive identity %q", mod.ID, mod.Name, wantByID[mod.ID])
		}
		if mod.ID == mods[len(mods)-1].ID {
			workspaceTargetIndex = len(paletteOrder)
		}
		paletteOrder = append(paletteOrder, mod.ID)
	}
	if len(paletteOrder) != len(mods) || workspaceTargetIndex < 0 {
		t.Fatalf("live workspace palette order has %d shared-query mods and target index %d; want %d exact IDs: %v", len(paletteOrder), workspaceTargetIndex, len(mods), paletteOrder)
	}
	seen := make(map[string]bool, len(paletteOrder))
	for _, id := range paletteOrder {
		if seen[id] || wantByID[id] == "" {
			t.Fatalf("live workspace palette order contains duplicate or unexpected ID %q: %v", id, paletteOrder)
		}
		seen[id] = true
	}

	firstBefore := geometry.First.Bounds
	tester.Key(ui.Cmd, ui.KeyK)
	if !tester.HasText("Locate") {
		t.Fatalf("reopened palette did not retain shared Locate results: %q", tester.Texts())
	}
	nameToID := make(map[string]string, len(mods))
	for _, mod := range mods {
		nameToID[mod.Name] = mod.ID
	}
	var renderedPaletteOrder []string
	for _, node := range tester.AccessAll() {
		if node.Role == ui.RoleButton {
			if id := nameToID[node.Name]; id != "" {
				renderedPaletteOrder = append(renderedPaletteOrder, id)
			}
		}
	}
	if !reflect.DeepEqual(renderedPaletteOrder, paletteOrder) {
		t.Fatalf("rendered palette result order=%v; active workspace order=%v", renderedPaletteOrder, paletteOrder)
	}
	targetIndex := -1
	for i, id := range renderedPaletteOrder {
		if id == mods[len(mods)-1].ID {
			targetIndex = i
			break
		}
	}
	if targetIndex < 0 || targetIndex != workspaceTargetIndex {
		t.Fatalf("rendered target index=%d; workspace target index=%d; palette=%v", targetIndex, workspaceTargetIndex, renderedPaletteOrder)
	}
	for move := 0; move < targetIndex; move++ {
		tester.Key(0, ui.KeyDown)
	}
	tester.Key(0, ui.KeyEnter)
	waitForDesktopPaletteOffscreenLocate(t, tester, state, mods[len(mods)-1], mods[0], firstBefore, viewport)
	if state.Selection[serverModID] != true {
		t.Fatal("offscreen palette locate changed the existing server selection")
	}
}

func waitForDesktopPaletteOffscreenSearch(tester *ui.Tester, state *screens.LibraryState) bool {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if state.Search == desktopPaletteOffscreenQuery {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func validateDesktopPaletteOffscreenPrecondition(
	nodes []ui.AccessInfo,
	expected []desktopPaletteOffscreenMod,
	viewport ui.Rect,
) (desktopPaletteOffscreenGeometry, error) {
	list, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleScroll, "Mod list")
	if err != nil {
		return desktopPaletteOffscreenGeometry{}, err
	}
	if !settingsInstallAccessRectInside(list, list.Bounds, viewport) {
		return desktopPaletteOffscreenGeometry{}, fmt.Errorf("Mod list is not positively visible within viewport: list=%+v viewport=%+v", list, viewport)
	}
	wantByID := make(map[string]desktopPaletteOffscreenMod, len(expected))
	for _, mod := range expected {
		if mod.ID == "" || mod.Name == "" || wantByID[mod.ID].ID != "" {
			return desktopPaletteOffscreenGeometry{}, fmt.Errorf("expected fixture contains an empty or duplicate identity: %+v", mod)
		}
		wantByID[mod.ID] = mod
	}
	rows := make(map[string]ui.AccessInfo, len(expected))
	for _, node := range nodes {
		if node.Role != ui.RoleGroup || !strings.HasPrefix(node.Name, "mod.") {
			continue
		}
		id := strings.TrimPrefix(node.Name, "mod.")
		if _, ok := wantByID[id]; !ok {
			return desktopPaletteOffscreenGeometry{}, fmt.Errorf("unexpected ID-labelled row %q under shared Library query", node.Name)
		}
		if _, duplicate := rows[id]; duplicate {
			return desktopPaletteOffscreenGeometry{}, fmt.Errorf("duplicate ID-labelled Library row %q", node.Name)
		}
		rows[id] = node
	}
	if len(rows) != len(expected) {
		return desktopPaletteOffscreenGeometry{}, fmt.Errorf("shared-query ID rows=%d, want exactly %d: found=%v", len(rows), len(expected), desktopPaletteOffscreenRowIDs(rows))
	}
	firstID := expected[0].ID
	targetID := expected[len(expected)-1].ID
	first := rows[firstID]
	if !settingsInstallAccessRectInside(first, first.Bounds, list.Bounds) || !settingsInstallAccessRectInside(first, first.Bounds, viewport) {
		return desktopPaletteOffscreenGeometry{}, fmt.Errorf("first exact shared-query row %q is not fully inside Mod list and viewport: row=%+v list=%+v viewport=%+v", first.Name, first, list.Bounds, viewport)
	}
	previousY := first.Bounds.Y
	for i, mod := range expected {
		row := rows[mod.ID]
		if !desktopPaletteOffscreenValidRect(row.Bounds) {
			return desktopPaletteOffscreenGeometry{}, fmt.Errorf("ID-associated row %q has zero-size or invalid bounds: %+v", row.Name, row.Bounds)
		}
		if i > 0 && row.Bounds.Y <= previousY {
			return desktopPaletteOffscreenGeometry{}, fmt.Errorf("name-ascending Library row order is not strictly top-to-bottom at %q: previousY=%g row=%+v", row.Name, previousY, row)
		}
		previousY = row.Bounds.Y
		name, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleText, mod.Name)
		if err != nil {
			return desktopPaletteOffscreenGeometry{}, fmt.Errorf("row %q name association: %w", row.Name, err)
		}
		if !desktopPaletteOffscreenRectContains(row.Bounds, name.Bounds) {
			return desktopPaletteOffscreenGeometry{}, fmt.Errorf("name %q is not contained in exact ID row %q: name=%+v row=%+v", mod.Name, row.Name, name, row)
		}
		if i == 0 && (!settingsInstallAccessRectInside(name, name.Bounds, list.Bounds) || !settingsInstallAccessRectInside(name, name.Bounds, viewport)) {
			return desktopPaletteOffscreenGeometry{}, fmt.Errorf("first row name %q is not fully visible in Mod list and viewport: name=%+v row=%+v", mod.Name, name, row)
		}
	}
	target := rows[targetID]
	if !desktopPaletteOffscreenValidRect(target.Bounds) {
		return desktopPaletteOffscreenGeometry{}, fmt.Errorf("ID-associated target row %q has zero-size or invalid bounds: %+v", target.Name, target.Bounds)
	}
	if desktopPaletteOffscreenRectsIntersect(target.Bounds, list.Bounds) || desktopPaletteOffscreenRectsIntersect(target.Bounds, viewport) {
		return desktopPaletteOffscreenGeometry{}, fmt.Errorf("exact target row %q is not fully outside both positive list and screen viewports: row=%+v list=%+v viewport=%+v", target.Name, target, list.Bounds, viewport)
	}
	return desktopPaletteOffscreenGeometry{List: list, First: first, Target: target}, nil
}

func validateDesktopPaletteLocatedOffscreenRow(
	nodes []ui.AccessInfo,
	state *screens.LibraryState,
	target desktopPaletteOffscreenMod,
	firstID string,
	firstBefore ui.Rect,
	viewport ui.Rect,
) error {
	list, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleScroll, "Mod list")
	if err != nil {
		return err
	}
	if !settingsInstallAccessRectInside(list, list.Bounds, viewport) {
		return fmt.Errorf("Mod list is not positively visible within viewport after locate: list=%+v viewport=%+v", list, viewport)
	}
	row, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleGroup, "mod."+target.ID)
	if err != nil {
		return err
	}
	if !settingsInstallAccessRectInside(row, row.Bounds, list.Bounds) || !settingsInstallAccessRectInside(row, row.Bounds, viewport) {
		return fmt.Errorf("exact target row %q is not fully inside Mod list and viewport after locate: row=%+v list=%+v viewport=%+v", row.Name, row, list.Bounds, viewport)
	}
	if !row.Focused {
		return fmt.Errorf("exact ID row %q does not own focus: %+v", row.Name, row)
	}
	name, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleText, target.Name)
	if err != nil {
		return fmt.Errorf("target name association: %w", err)
	}
	if !desktopPaletteOffscreenRectContains(row.Bounds, name.Bounds) || !settingsInstallAccessRectInside(name, name.Bounds, list.Bounds) || !settingsInstallAccessRectInside(name, name.Bounds, viewport) {
		return fmt.Errorf("target name %q is not contained in exact visible ID row %q: name=%+v row=%+v", target.Name, row.Name, name, row)
	}
	first, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleGroup, "mod."+firstID)
	if err != nil {
		return err
	}
	if !desktopPaletteOffscreenValidRect(first.Bounds) {
		return fmt.Errorf("first row %q lost positive bounds after target locate: %+v", first.Name, first.Bounds)
	}
	moved := math.Abs(float64(first.Bounds.Y-firstBefore.Y)) > 1
	clipped := first.Offscreen || !desktopPaletteOffscreenRectContains(list.Bounds, first.Bounds) || !desktopPaletteOffscreenRectContains(viewport, first.Bounds)
	if !moved && !clipped {
		return fmt.Errorf("first row %q neither moved nor became clipped after locating the offscreen target: before=%+v after=%+v list=%+v", first.Name, firstBefore, first.Bounds, list.Bounds)
	}
	if state.Search != desktopPaletteOffscreenQuery || state.Status != "all" || state.Type != "all" || state.Sort != "name-asc" {
		return fmt.Errorf("Library filters/sort changed after offscreen locate: search/status/type/sort=%q/%q/%q/%q; want %q/all/all/name-asc", state.Search, state.Status, state.Type, state.Sort, desktopPaletteOffscreenQuery)
	}
	if _, dialogOpen := uniqueDesktopPaletteDialog(nodes); dialogOpen {
		return fmt.Errorf("palette dialog remains open after keyboard locate")
	}
	return nil
}

func waitForDesktopPaletteOffscreenLocate(
	t *testing.T,
	tester *ui.Tester,
	state *screens.LibraryState,
	target, first desktopPaletteOffscreenMod,
	firstBefore ui.Rect,
	viewport ui.Rect,
) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		tester.Frame()
		if state.LocateModID == "" {
			lastErr = validateDesktopPaletteLocatedOffscreenRow(tester.AccessAll(), state, target, first.ID, firstBefore, viewport)
			if lastErr == nil {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("keyboard palette locate failed to scroll/focus exact ID %q with search %q: state=%+v last=%v; nodes=%+v", target.ID, desktopPaletteOffscreenQuery, state, lastErr, tester.AccessAll())
}

func uniqueDesktopPaletteDialog(nodes []ui.AccessInfo) (ui.AccessInfo, bool) {
	for _, node := range nodes {
		if node.Role == ui.RoleDialog {
			return node, true
		}
	}
	return ui.AccessInfo{}, false
}

func desktopPaletteOffscreenRowIDs(rows map[string]ui.AccessInfo) []string {
	ids := make([]string, 0, len(rows))
	for id := range rows {
		ids = append(ids, id)
	}
	return ids
}

func desktopPaletteWithoutOffscreenRows(nodes []ui.AccessInfo, offscreenMods []desktopPaletteOffscreenMod) []ui.AccessInfo {
	ignored := make(map[string]bool, len(offscreenMods))
	for _, mod := range offscreenMods {
		ignored["mod."+mod.ID] = true
	}
	filtered := make([]ui.AccessInfo, 0, len(nodes))
	for _, node := range nodes {
		if node.Role == ui.RoleGroup && ignored[node.Name] {
			continue
		}
		filtered = append(filtered, node)
	}
	return filtered
}

func desktopPaletteOffscreenValidRect(rect ui.Rect) bool {
	values := []float32{rect.X, rect.Y, rect.W, rect.H}
	for _, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return false
		}
	}
	return rect.W > 0 && rect.H > 0
}

func desktopPaletteOffscreenRectContains(parent, child ui.Rect) bool {
	return desktopPaletteOffscreenValidRect(parent) && desktopPaletteOffscreenValidRect(child) &&
		child.X >= parent.X && child.Y >= parent.Y &&
		child.X+child.W <= parent.X+parent.W && child.Y+child.H <= parent.Y+parent.H
}

func desktopPaletteOffscreenRectsIntersect(left, right ui.Rect) bool {
	return desktopPaletteOffscreenValidRect(left) && desktopPaletteOffscreenValidRect(right) &&
		left.X < right.X+right.W && right.X < left.X+left.W &&
		left.Y < right.Y+right.H && right.Y < left.Y+left.H
}

func TestDesktopPaletteOffscreenGeometryRejectsInvalidEvidence(t *testing.T) {
	const (
		firstID  = "real-first-id"
		targetID = "real-target-id"
		first    = "zz-offscreen-shared-01"
		target   = "zz-offscreen-shared-zz-target"
	)
	viewport := desktopPaletteFilterTestViewport()
	base := []ui.AccessInfo{
		{Role: ui.RoleScroll, Name: "Mod list", Bounds: ui.Rect{X: 20, Y: 100, W: 1160, H: 400}},
		{Role: ui.RoleGroup, Name: "mod." + firstID, Bounds: ui.Rect{X: 24, Y: 120, W: 1152, H: 48}},
		{Role: ui.RoleText, Name: first, Bounds: ui.Rect{X: 60, Y: 132, W: 240, H: 24}},
		{Role: ui.RoleGroup, Name: "mod.real-middle-id", Bounds: ui.Rect{X: 24, Y: 180, W: 1152, H: 48}},
		{Role: ui.RoleText, Name: "zz-offscreen-shared-02", Bounds: ui.Rect{X: 60, Y: 192, W: 240, H: 24}},
		{Role: ui.RoleGroup, Name: "mod." + targetID, Bounds: ui.Rect{X: 24, Y: 560, W: 1152, H: 48}},
		{Role: ui.RoleText, Name: target, Bounds: ui.Rect{X: 60, Y: 572, W: 240, H: 24}},
	}
	expected := []desktopPaletteOffscreenMod{{ID: firstID, Name: first}, {ID: "real-middle-id", Name: "zz-offscreen-shared-02"}, {ID: targetID, Name: target}}
	if _, err := validateDesktopPaletteOffscreenPrecondition(base, expected, viewport); err != nil {
		t.Fatalf("valid exact offscreen precondition rejected: %v", err)
	}
	for _, tc := range []struct {
		name      string
		wantError string
		mutate    func([]ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "duplicate target row", wantError: "duplicate ID-labelled Library row", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { return append(nodes, nodes[5]) }},
		{name: "wrong target ID", wantError: "unexpected ID-labelled row", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[5].Name = "mod.wrong-target-id"; return nodes }},
		{name: "zero-size target bounds", wantError: "zero-size or invalid bounds", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[5].Bounds.W = 0; return nodes }},
		{name: "partially clipped target row", wantError: "not fully outside both positive list", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[5].Bounds.Y = 490
			nodes[6].Bounds.Y = 496
			return nodes
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := tc.mutate(append([]ui.AccessInfo(nil), base...))
			if _, err := validateDesktopPaletteOffscreenPrecondition(nodes, expected, viewport); err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("invalid evidence error = %v; want it to contain %q", err, tc.wantError)
			}
		})
	}
}

func TestDesktopPaletteOffscreenGeometryFitsShortViewport(t *testing.T) {
	const (
		listTop      = float32(208)
		listBottom   = float32(528)
		firstRowTop  = float32(208)
		targetRowTop = float32(568)
		rowStride    = float32(24)
		rowHeight    = float32(24)
	)
	viewport := desktopPaletteFilterTestViewport()
	wantList := ui.Rect{X: 20, Y: listTop, W: 1160, H: listBottom - listTop}
	nodes := []ui.AccessInfo{{Role: ui.RoleScroll, Name: "Mod list", Bounds: wantList}}
	names := desktopPaletteOffscreenModNames()
	expected := make([]desktopPaletteOffscreenMod, 0, len(names))
	for i, name := range names {
		mod := desktopPaletteOffscreenMod{ID: fmt.Sprintf("short-viewport-%02d-id", i+1), Name: name}
		expected = append(expected, mod)
		rowTop := firstRowTop + float32(i)*rowStride
		row := ui.Rect{X: 24, Y: rowTop, W: 1152, H: rowHeight}
		nodes = append(nodes,
			ui.AccessInfo{Role: ui.RoleGroup, Name: "mod." + mod.ID, Bounds: row},
			ui.AccessInfo{Role: ui.RoleText, Name: mod.Name, Bounds: ui.Rect{X: 60, Y: rowTop + 4, W: 240, H: 16}},
		)
	}

	geometry, err := validateDesktopPaletteOffscreenPrecondition(nodes, expected, viewport)
	if err != nil {
		t.Fatalf("predicted 540-DIP offscreen geometry rejected: %v", err)
	}
	wantTarget := ui.Rect{X: 24, Y: targetRowTop, W: 1152, H: rowHeight}
	if geometry.List.Bounds != wantList || geometry.First.Bounds.Y != firstRowTop || geometry.Target.Bounds != wantTarget {
		t.Fatalf("geometry list/first/target=%+v/%+v/%+v; want %+v/{Y:%g}/{%+v}", geometry.List.Bounds, geometry.First.Bounds, geometry.Target.Bounds, wantList, firstRowTop, wantTarget)
	}
	if desktopPaletteOffscreenRectsIntersect(geometry.Target.Bounds, geometry.List.Bounds) || desktopPaletteOffscreenRectsIntersect(geometry.Target.Bounds, viewport) {
		t.Fatalf("predicted target must be fully outside list and viewport: target=%+v list=%+v viewport=%+v", geometry.Target.Bounds, geometry.List.Bounds, viewport)
	}
}
