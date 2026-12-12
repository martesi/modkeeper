//go:build e2e && !server

package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

const libraryActiveFilterHiddenSelectionWarning = "1 hidden selection remains included in bulk actions"

type libraryActiveFilterExpectedMod struct {
	id       string
	name     string
	enabled  bool
	selected bool
}

func TestLibraryActiveFilterSingleToggleAccessEvidence(t *testing.T) {
	viewport := ui.Rect{W: 1200, H: 800}
	listView := libraryActiveFilterViewButtonsFixture("List view")
	if err := validateLibraryActiveFilterViewSelection(listView, "List view", "list", viewport); err != nil {
		t.Fatalf("valid initial List view selection rejected: %v", err)
	}
	gridView := libraryActiveFilterViewButtonsFixture("Grid view")
	if err := validateLibraryActiveFilterViewSelection(gridView, "Grid view", "grid", viewport); err != nil {
		t.Fatalf("valid Grid view selection rejected: %v", err)
	}
	for _, tc := range []struct {
		name       string
		actualView string
		mutate     func([]ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "unchecked expected view", actualView: "list", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			libraryActiveFilterViewNode(nodes, "List view").Checked = false
			return nodes
		}},
		{name: "Selected without Checked", actualView: "list", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			view := libraryActiveFilterViewNode(nodes, "List view")
			view.Checked = false
			view.Selected = true
			return nodes
		}},
		{name: "duplicate expected view button", actualView: "list", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			return append(nodes, *libraryActiveFilterViewNode(nodes, "List view"))
		}},
		{name: "clipped expected view bounds", actualView: "list", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			libraryActiveFilterViewNode(nodes, "List view").Bounds.X = 1190
			return nodes
		}},
		{name: "mixed expected view", actualView: "list", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			libraryActiveFilterViewNode(nodes, "List view").Mixed = true
			return nodes
		}},
		{name: "actual state disagrees with expected view", actualView: "grid", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			return nodes
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]ui.AccessInfo(nil), listView...)
			nodes = tc.mutate(nodes)
			if err := validateLibraryActiveFilterViewSelection(nodes, "List view", tc.actualView, viewport); err == nil {
				t.Fatal("invalid view-selection accessibility or actual-state evidence passed validation")
			}
		})
	}

	alpha := libraryActiveFilterExpectedMod{id: "toggle-alpha-id", name: "active-filter-toggle-alpha", enabled: true}
	beta := libraryActiveFilterExpectedMod{id: "toggle-beta-id", name: "active-filter-toggle-beta", enabled: true}

	initial := libraryActiveFilterRowsFixture(alpha, beta)
	if err := validateLibraryActiveFilterEvidence(initial, []libraryActiveFilterExpectedMod{alpha, beta}, nil, false, viewport); err != nil {
		t.Fatalf("valid Enabled-only rows rejected: %v", err)
	}

	selectedAlpha := alpha
	selectedAlpha.selected = true
	disabledAlpha := selectedAlpha
	disabledAlpha.enabled = false
	enabledOnly := append(libraryActiveFilterRowsFixture(beta), libraryActiveFilterWarningFixture())
	if err := validateLibraryActiveFilterEvidence(enabledOnly, []libraryActiveFilterExpectedMod{beta}, []libraryActiveFilterExpectedMod{selectedAlpha}, true, viewport); err != nil {
		t.Fatalf("valid hidden Alpha selection after disabling rejected: %v", err)
	}
	disabledOnly := libraryActiveFilterRowsFixture(disabledAlpha)
	if err := validateLibraryActiveFilterEvidence(disabledOnly, []libraryActiveFilterExpectedMod{disabledAlpha}, []libraryActiveFilterExpectedMod{beta}, false, viewport); err != nil {
		t.Fatalf("valid Disabled-only rows rejected: %v", err)
	}
	allStatuses := libraryActiveFilterRowsFixture(disabledAlpha, beta)
	if err := validateLibraryActiveFilterEvidence(allStatuses, []libraryActiveFilterExpectedMod{disabledAlpha, beta}, nil, false, viewport); err != nil {
		t.Fatalf("valid All-status rows rejected: %v", err)
	}

	for _, tc := range []struct {
		name   string
		mutate func([]ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "duplicate ID row", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			return append(nodes, libraryActiveFilterRowFixture(beta, 250)...)
		}},
		{name: "ID row with wrong role", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			libraryActiveFilterNode(nodes, ui.RoleGroup, "Mod row: "+beta.name).Role = ui.RoleText
			return nodes
		}},
		{name: "duplicate enabled switch", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			return append(nodes, *libraryActiveFilterNode(nodes, ui.RoleSwitch, "Enabled: "+beta.name))
		}},
		{name: "switch associated with wrong ID row", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			betaRow := libraryActiveFilterNode(nodes, ui.RoleGroup, "Mod row: "+beta.name)
			alphaSwitch := libraryActiveFilterNode(nodes, ui.RoleSwitch, "Enabled: "+alpha.name)
			alphaSwitch.Bounds.Y = betaRow.Bounds.Y
			return nodes
		}},
		{name: "disabled switch", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			libraryActiveFilterNode(nodes, ui.RoleSwitch, "Enabled: "+beta.name).Disabled = true
			return nodes
		}},
		{name: "offscreen switch", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			libraryActiveFilterNode(nodes, ui.RoleSwitch, "Enabled: "+beta.name).Offscreen = true
			return nodes
		}},
		{name: "switch clipped by its row", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			libraryActiveFilterNode(nodes, ui.RoleSwitch, "Enabled: "+beta.name).Bounds.X = 1150
			return nodes
		}},
		{name: "invalid switch bounds", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			libraryActiveFilterNode(nodes, ui.RoleSwitch, "Enabled: "+beta.name).Bounds.W = 0
			return nodes
		}},
		{name: "wrong enabled state", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			libraryActiveFilterNode(nodes, ui.RoleSwitch, "Enabled: "+beta.name).Checked = false
			return nodes
		}},
		{name: "unexpected selection", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			libraryActiveFilterNode(nodes, ui.RoleCheckBox, "Select "+beta.name).Checked = true
			return nodes
		}},
		{name: "hidden ID row remains accessible", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			return append(nodes, libraryActiveFilterRowFixture(selectedAlpha, 250)...)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]ui.AccessInfo(nil), allStatuses...)
			if tc.name == "hidden ID row remains accessible" {
				nodes = append([]ui.AccessInfo(nil), enabledOnly...)
			}
			nodes = tc.mutate(nodes)
			visible := []libraryActiveFilterExpectedMod{disabledAlpha, beta}
			hidden := []libraryActiveFilterExpectedMod(nil)
			if tc.name == "hidden ID row remains accessible" {
				visible = []libraryActiveFilterExpectedMod{beta}
				hidden = []libraryActiveFilterExpectedMod{selectedAlpha}
			}
			if err := validateLibraryActiveFilterEvidence(nodes, visible, hidden, tc.name == "hidden ID row remains accessible", viewport); err == nil {
				t.Fatal("invalid exact-row/switch/selection evidence passed validation")
			}
		})
	}
}

// MyGo reports ButtonBase.Selected through AccessInfo.Checked; AccessInfo.Selected is for tabs and chosen list items.
func validateLibraryActiveFilterViewSelection(nodes []ui.AccessInfo, expectedName, actualView string, viewport ui.Rect) error {
	viewValues := map[string]string{"List view": "list", "Grid view": "grid"}
	expectedValue, ok := viewValues[expectedName]
	if !ok {
		return fmt.Errorf("unknown expected Library view %q", expectedName)
	}
	if actualView != expectedValue {
		return fmt.Errorf("actual Library view state=%q; want %q for %q", actualView, expectedValue, expectedName)
	}
	if !settingsInstallValidAccessRect(viewport) {
		return fmt.Errorf("invalid Library view test viewport: %+v", viewport)
	}
	checkedCount := 0
	for _, label := range []string{"List view", "Grid view"} {
		button, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleButton, label)
		if err != nil {
			return err
		}
		if button.Disabled || !settingsInstallAccessRectInside(button, button.Bounds, viewport) {
			return fmt.Errorf("view button %q is disabled, offscreen, clipped, or has invalid bounds: %+v viewport=%+v", label, button, viewport)
		}
		wantChecked := label == expectedName
		if button.Checked {
			checkedCount++
		}
		if button.Checked != wantChecked || button.Mixed {
			return fmt.Errorf("view button %q checked/mixed=%t/%t; want %t/false: %+v", label, button.Checked, button.Mixed, wantChecked, button)
		}
	}
	if checkedCount != 1 {
		return fmt.Errorf("checked Library view button count=%d; want exactly one (%q)", checkedCount, expectedName)
	}
	return nil
}

func libraryActiveFilterViewButtonsFixture(checkedView string) []ui.AccessInfo {
	labels := []string{"List view", "Grid view"}
	nodes := make([]ui.AccessInfo, 0, len(labels))
	for index, label := range labels {
		nodes = append(nodes, ui.AccessInfo{
			Role: ui.RoleButton, Name: label,
			Bounds:  ui.Rect{X: float32(300 + index*40), Y: 60, W: 32, H: 32},
			Checked: label == checkedView,
		})
	}
	return nodes
}

func libraryActiveFilterViewNode(nodes []ui.AccessInfo, name string) *ui.AccessInfo {
	for index := range nodes {
		if nodes[index].Role == ui.RoleButton && nodes[index].Name == name {
			return &nodes[index]
		}
	}
	panic(fmt.Sprintf("test fixture has no view button %q", name))
}

func TestLibraryActiveFilterSingleToggleWarningEvidence(t *testing.T) {
	viewport := ui.Rect{W: 1200, H: 800}
	alpha := libraryActiveFilterExpectedMod{id: "toggle-alpha-id", name: "active-filter-toggle-alpha", enabled: false, selected: true}
	beta := libraryActiveFilterExpectedMod{id: "toggle-beta-id", name: "active-filter-toggle-beta", enabled: true}
	base := libraryActiveFilterRowsFixture(beta)
	base = append(base, libraryActiveFilterWarningFixture())
	if err := validateLibraryActiveFilterEvidence(base, []libraryActiveFilterExpectedMod{beta}, []libraryActiveFilterExpectedMod{alpha}, true, viewport); err != nil {
		t.Fatalf("valid hidden-selection warning rejected: %v", err)
	}

	for _, tc := range []struct {
		name   string
		mutate func([]ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "missing warning", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { return nodes[:len(nodes)-1] }},
		{name: "duplicate warning", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			return append(nodes, libraryActiveFilterWarningFixture())
		}},
		{name: "offscreen warning", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			libraryActiveFilterNode(nodes, ui.RoleText, libraryActiveFilterHiddenSelectionWarning).Offscreen = true
			return nodes
		}},
		{name: "warning clipped by viewport", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			libraryActiveFilterNode(nodes, ui.RoleText, libraryActiveFilterHiddenSelectionWarning).Bounds.X = 1190
			return nodes
		}},
		{name: "invalid warning bounds", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			libraryActiveFilterNode(nodes, ui.RoleText, libraryActiveFilterHiddenSelectionWarning).Bounds.H = 0
			return nodes
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := tc.mutate(append([]ui.AccessInfo(nil), base...))
			if err := validateLibraryActiveFilterEvidence(nodes, []libraryActiveFilterExpectedMod{beta}, []libraryActiveFilterExpectedMod{alpha}, true, viewport); err == nil {
				t.Fatal("invalid hidden-selection warning evidence passed validation")
			}
		})
	}
	alphaUnselected := alpha
	alphaUnselected.selected = false
	noHiddenSelection := libraryActiveFilterRowsFixture(beta)
	if err := validateLibraryActiveFilterEvidence(noHiddenSelection, []libraryActiveFilterExpectedMod{beta}, []libraryActiveFilterExpectedMod{alphaUnselected}, false, viewport); err != nil {
		t.Fatalf("valid hidden but unselected mod with no warning rejected: %v", err)
	}
	allStatuses := libraryActiveFilterRowsFixture(alpha, beta)
	if err := validateLibraryActiveFilterEvidence(allStatuses, []libraryActiveFilterExpectedMod{alpha, beta}, nil, false, viewport); err != nil {
		t.Fatalf("valid All-status evidence without a warning rejected: %v", err)
	}
	if err := validateLibraryActiveFilterEvidence(append(noHiddenSelection, libraryActiveFilterWarningFixture()), []libraryActiveFilterExpectedMod{beta}, []libraryActiveFilterExpectedMod{alphaUnselected}, false, viewport); err == nil {
		t.Fatal("unexpected hidden-selection warning passed validation")
	}
}

func validateLibraryActiveFilterEvidence(nodes []ui.AccessInfo, visible, hidden []libraryActiveFilterExpectedMod, warningVisible bool, viewport ui.Rect) error {
	list, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleScroll, "Mod list")
	if err != nil {
		return err
	}
	if !settingsInstallAccessRectInside(list, list.Bounds, viewport) {
		return fmt.Errorf("Mod list is not positively visible inside viewport %+v: %+v", viewport, list)
	}
	wantVisible := make(map[string]libraryActiveFilterExpectedMod, len(visible))
	wantHidden := make(map[string]libraryActiveFilterExpectedMod, len(hidden))
	seenIDs := make(map[string]bool, len(visible)+len(hidden))
	for _, expected := range visible {
		if expected.id == "" || expected.name == "" {
			return fmt.Errorf("visible mod identity is incomplete: %+v", expected)
		}
		if _, duplicate := wantVisible[expected.name]; duplicate || seenIDs[expected.id] {
			return fmt.Errorf("visible mod name %q or ID %q is duplicated in expected evidence", expected.name, expected.id)
		}
		seenIDs[expected.id] = true
		wantVisible[expected.name] = expected
	}
	for _, expected := range hidden {
		if expected.id == "" || expected.name == "" {
			return fmt.Errorf("hidden mod identity is incomplete: %+v", expected)
		}
		if _, duplicate := wantVisible[expected.name]; duplicate || seenIDs[expected.id] {
			return fmt.Errorf("mod name %q or ID %q is duplicated in expected evidence", expected.name, expected.id)
		}
		seenIDs[expected.id] = true
		if _, duplicate := wantHidden[expected.name]; duplicate {
			return fmt.Errorf("hidden mod ID %q is duplicated in expected evidence", expected.id)
		}
		wantHidden[expected.name] = expected
	}

	rows := make(map[string]ui.AccessInfo, len(visible))
	for _, node := range nodes {
		if !strings.HasPrefix(node.Name, "Mod row: ") {
			continue
		}
		if node.Role != ui.RoleGroup {
			return fmt.Errorf("named row %q has role %v; want group", node.Name, node.Role)
		}
		name := strings.TrimPrefix(node.Name, "Mod row: ")
		if _, expected := wantVisible[name]; !expected {
			return fmt.Errorf("unexpected or hidden named row %q remains accessible: %+v", node.Name, node)
		}
		if _, duplicate := rows[name]; duplicate {
			return fmt.Errorf("named row %q is duplicated", node.Name)
		}
		if !settingsInstallAccessRectInside(node, node.Bounds, list.Bounds) || !settingsInstallAccessRectInside(node, node.Bounds, viewport) {
			return fmt.Errorf("named row %q is not positively visible in Mod list and viewport: row=%+v list=%+v viewport=%+v", node.Name, node, list.Bounds, viewport)
		}
		rows[name] = node
	}
	if len(rows) != len(wantVisible) {
		return fmt.Errorf("visible named rows=%d, want exactly %d", len(rows), len(wantVisible))
	}
	for _, expected := range visible {
		row, found := rows[expected.name]
		if !found {
			return fmt.Errorf("missing exact named row for %q", expected.name)
		}
		name, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleText, expected.name)
		if err != nil {
			return fmt.Errorf("mod.%s name: %w", expected.id, err)
		}
		selection, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleCheckBox, "Select "+expected.name)
		if err != nil {
			return fmt.Errorf("mod.%s selection: %w", expected.id, err)
		}
		switchNode, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleSwitch, "Enabled: "+expected.name)
		if err != nil {
			return fmt.Errorf("mod.%s enabled switch: %w", expected.id, err)
		}
		for label, control := range map[string]ui.AccessInfo{"name": name, "selection": selection, "enabled switch": switchNode} {
			if !settingsInstallAccessRectInside(control, control.Bounds, row.Bounds) || !settingsInstallAccessRectInside(control, control.Bounds, list.Bounds) || !settingsInstallAccessRectInside(control, control.Bounds, viewport) {
				return fmt.Errorf("%s for exact mod.%s is clipped or outside its row/list/viewport: control=%+v row=%+v list=%+v viewport=%+v", label, expected.id, control, row.Bounds, list.Bounds, viewport)
			}
		}
		if selection.Checked != expected.selected || selection.Mixed || selection.Disabled {
			return fmt.Errorf("selection for exact mod.%s checked/mixed/disabled=%t/%t/%t; want %t/false/false", expected.id, selection.Checked, selection.Mixed, selection.Disabled, expected.selected)
		}
		if switchNode.Checked != expected.enabled || switchNode.Mixed || switchNode.Disabled {
			return fmt.Errorf("enabled switch for exact mod.%s checked/mixed/disabled=%t/%t/%t; want %t/false/false", expected.id, switchNode.Checked, switchNode.Mixed, switchNode.Disabled, expected.enabled)
		}
	}
	for _, expected := range hidden {
		for _, node := range nodes {
			if node.Name == "Mod row: "+expected.name || node.Name == expected.name || node.Name == "Select "+expected.name || node.Name == "Enabled: "+expected.name {
				return fmt.Errorf("hidden mod %q ID %s still exposes an accessible row/control: %+v", expected.name, expected.id, node)
			}
		}
	}
	hiddenSelected := false
	for _, expected := range hidden {
		hiddenSelected = hiddenSelected || expected.selected
	}
	if warningVisible != hiddenSelected {
		return fmt.Errorf("warning visibility=%t does not match hidden selected mod state=%t", warningVisible, hiddenSelected)
	}
	return validateLibraryActiveFilterWarning(nodes, warningVisible, viewport)
}

func validateLibraryActiveFilterWarning(nodes []ui.AccessInfo, expectedVisible bool, viewport ui.Rect) error {
	var warning ui.AccessInfo
	count := 0
	for _, node := range nodes {
		if node.Role == ui.RoleText && node.Name == libraryActiveFilterHiddenSelectionWarning {
			warning = node
			count++
		}
	}
	if !expectedVisible {
		if count != 0 {
			return fmt.Errorf("unexpected hidden-selection warning count=%d; node=%+v", count, warning)
		}
		return nil
	}
	if count != 1 {
		return fmt.Errorf("hidden-selection warning count=%d; want exactly one", count)
	}
	if !settingsInstallAccessRectInside(warning, warning.Bounds, viewport) {
		return fmt.Errorf("hidden-selection warning is not positively visible in viewport %+v: %+v", viewport, warning)
	}
	return nil
}

func libraryActiveFilterRowsFixture(mods ...libraryActiveFilterExpectedMod) []ui.AccessInfo {
	nodes := []ui.AccessInfo{{Role: ui.RoleScroll, Name: "Mod list", Bounds: ui.Rect{X: 184, Y: 180, W: 1000, H: 600}}}
	for index, mod := range mods {
		nodes = append(nodes, libraryActiveFilterRowFixture(mod, float32(190+index*60))...)
	}
	return nodes
}

func libraryActiveFilterRowFixture(mod libraryActiveFilterExpectedMod, y float32) []ui.AccessInfo {
	return []ui.AccessInfo{
		{Role: ui.RoleGroup, Name: "Mod row: " + mod.name, Bounds: ui.Rect{X: 200, Y: y, W: 960, H: 48}},
		{Role: ui.RoleCheckBox, Name: "Select " + mod.name, Bounds: ui.Rect{X: 208, Y: y + 8, W: 20, H: 28}, Checked: mod.selected},
		{Role: ui.RoleText, Name: mod.name, Bounds: ui.Rect{X: 240, Y: y + 12, W: 420, H: 24}},
		{Role: ui.RoleSwitch, Name: "Enabled: " + mod.name, Bounds: ui.Rect{X: 1090, Y: y + 8, W: 60, H: 32}, Checked: mod.enabled},
	}
}

func libraryActiveFilterWarningFixture() ui.AccessInfo {
	return ui.AccessInfo{Role: ui.RoleText, Name: libraryActiveFilterHiddenSelectionWarning, Bounds: ui.Rect{X: 200, Y: 135, W: 440, H: 20}}
}

func libraryActiveFilterNode(nodes []ui.AccessInfo, role ui.AccessRole, name string) *ui.AccessInfo {
	for index := range nodes {
		if nodes[index].Role == role && nodes[index].Name == name {
			return &nodes[index]
		}
	}
	panic(fmt.Sprintf("test fixture has no %v %q", role, name))
}
