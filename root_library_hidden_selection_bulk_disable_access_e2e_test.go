//go:build e2e && !server

package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
)

func assertHiddenBulkSelectionCheckboxes(t *testing.T, tester *ui.Tester, scenario hiddenBulkDisableScenario, ids map[string]string, expected [3]bool) {
	t.Helper()
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	for _, want := range []struct {
		id      string
		name    string
		checked bool
	}{{ids[scenario.alphaName], scenario.alphaName, expected[0]}, {ids[scenario.betaName], scenario.betaName, expected[1]}, {ids[scenario.gammaName], scenario.gammaName, expected[2]}} {
		nodes := tester.AccessAll()
		associationErr := validateHiddenSelectionCardAccess(nodes, want.id, want.name, want.checked, viewport)
		checkbox, found := tester.AccessByRole(ui.RoleCheckBox, "Select "+want.name)
		if associationErr != nil || !found || checkbox.Checked != want.checked || checkbox.Mixed {
			t.Fatalf("selection state for %q (ID %s): association=%v checkbox found=%t access=%+v want checked=%t; UI=%q", want.name, want.id, associationErr, found, checkbox, want.checked, tester.Texts())
		}
	}
}

func assertHiddenBulkSelectAllState(t *testing.T, tester *ui.Tester, checked, mixed bool) {
	t.Helper()
	if err := validateHiddenBulkSelectAllAccess(tester.AccessAll(), checked, mixed, ui.Rect{X: 0, Y: 0, W: 1200, H: 800}); err != nil {
		t.Fatalf("Select all visible state checked/mixed=%t/%t: %v; nodes=%+v", checked, mixed, err, tester.AccessAll())
	}
}

func validateHiddenBulkSelectAllAccess(nodes []ui.AccessInfo, expectedChecked, expectedMixed bool, viewport ui.Rect) error {
	selectAll, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleCheckBox, "Select all visible")
	if err != nil {
		return err
	}
	if selectAll.Checked != expectedChecked || selectAll.Mixed != expectedMixed {
		return fmt.Errorf("Select all visible checked/mixed=%t/%t; want %t/%t: %+v", selectAll.Checked, selectAll.Mixed, expectedChecked, expectedMixed, selectAll)
	}
	if selectAll.Disabled {
		return fmt.Errorf("Select all visible is disabled: %+v", selectAll)
	}
	if !settingsInstallAccessRectInside(selectAll, selectAll.Bounds, viewport) {
		return fmt.Errorf("Select all visible is offscreen, clipped, or outside viewport: %+v viewport=%+v", selectAll, viewport)
	}
	return nil
}

func validateHiddenBulkFilteredSelection(nodes []ui.AccessInfo, scenario hiddenBulkDisableScenario, ids map[string]string, checkedA, checkedC bool, viewport ui.Rect) error {
	if err := validateHiddenSelectionCardAccess(nodes, ids[scenario.alphaName], scenario.alphaName, checkedA, viewport); err != nil {
		return fmt.Errorf("visible Alpha selection: %w", err)
	}
	if checkedC || scenario.selectAllVisible {
		if err := validateHiddenSelectionCardAccess(nodes, ids[scenario.gammaName], scenario.gammaName, checkedC, viewport); err != nil {
			return fmt.Errorf("visible Gamma selection: %w", err)
		}
	}
	for _, node := range nodes {
		if (node.Role == ui.RoleGroup && (node.Name == "Mod details: "+scenario.betaName || (!scenario.selectAllVisible && node.Name == "Mod details: "+scenario.gammaName))) ||
			(node.Role == ui.RoleCheckBox && (node.Name == "Select "+scenario.betaName || (!scenario.selectAllVisible && node.Name == "Select "+scenario.gammaName))) {
			return fmt.Errorf("filtered hidden mod control remains accessible: %+v", node)
		}
	}
	return nil
}

func waitForHiddenBulkFilteredSelection(t *testing.T, tester *ui.Tester, scenario hiddenBulkDisableScenario, ids map[string]string, checkedA, checkedC bool) {
	t.Helper()
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		tester.Frame()
		nodes := tester.AccessAll()
		lastErr = validateHiddenBulkFilteredSelection(nodes, scenario, ids, checkedA, checkedC, viewport)
		if lastErr == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("filtered selection did not settle to A=%t/C=%t with hidden mods absent: %v; nodes=%+v", checkedA, checkedC, lastErr, tester.AccessAll())
}

func waitForHiddenBulkAllVisibleSelection(t *testing.T, tester *ui.Tester, scenario hiddenBulkDisableScenario, ids map[string]string, expected [3]bool) {
	t.Helper()
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		tester.Frame()
		lastErr = nil
		for _, want := range []struct {
			id      string
			name    string
			checked bool
		}{{ids[scenario.alphaName], scenario.alphaName, expected[0]}, {ids[scenario.betaName], scenario.betaName, expected[1]}, {ids[scenario.gammaName], scenario.gammaName, expected[2]}} {
			lastErr = validateHiddenSelectionCardAccess(tester.AccessAll(), want.id, want.name, want.checked, viewport)
			if lastErr != nil {
				break
			}
		}
		if lastErr == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("selection did not settle to A/B/C=%t/%t/%t: %v; nodes=%+v", expected[0], expected[1], expected[2], lastErr, tester.AccessAll())
}

func assertHiddenBulkActionsEnabled(t *testing.T, tester *ui.Tester, enabled bool) {
	t.Helper()
	if !enabled {
		if node, ok := tester.AccessByRole(ui.RoleButton, "Bulk actions"); ok {
			t.Fatalf("Bulk actions must be hidden without a selection: %+v", node)
		}
		return
	}
	button, err := uniqueSettingsInstallAccessNode(tester.AccessAll(), ui.RoleButton, "Bulk actions")
	if err != nil {
		t.Fatalf("Bulk actions control: %v; nodes=%+v", err, tester.AccessAll())
	}
	if button.Disabled != !enabled || !settingsInstallAccessRectInside(button, button.Bounds, ui.Rect{X: 0, Y: 0, W: 1200, H: 800}) {
		t.Fatalf("Bulk actions access=%+v; want unique visible enabled=%t", button, enabled)
	}
}

func assertHiddenBulkDisableActionVisible(t *testing.T, tester *ui.Tester) {
	t.Helper()
	button, err := uniqueSettingsInstallAccessNode(tester.AccessAll(), ui.RoleButton, "Disable selected")
	if err != nil {
		t.Fatalf("Disable selected action: %v; nodes=%+v", err, tester.AccessAll())
	}
	if button.Disabled || !settingsInstallAccessRectInside(button, button.Bounds, ui.Rect{X: 0, Y: 0, W: 1200, H: 800}) {
		t.Fatalf("Disable selected action is disabled, offscreen, or clipped: %+v", button)
	}
}

func assertHiddenBulkEnabledSwitches(t *testing.T, tester *ui.Tester,
	idA, nameA string, enabledA bool,
	idB, nameB string, enabledB bool,
	idC, nameC string, enabledC bool,
) {
	t.Helper()
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	for _, want := range []struct {
		id      string
		name    string
		enabled bool
	}{{idA, nameA, enabledA}, {idB, nameB, enabledB}, {idC, nameC, enabledC}} {
		if err := validateHiddenBulkEnabledSwitchAccess(tester.AccessAll(), want.id, want.name, want.enabled, viewport); err != nil {
			t.Fatalf("UI enabled state for exact ID %q name %q: %v; UI=%q", want.id, want.name, err, tester.Texts())
		}
	}
}

func validateHiddenBulkEnabledSwitchAccess(nodes []ui.AccessInfo, id, name string, expectedEnabled bool, viewport ui.Rect) error {
	list, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleScroll, "Mod list")
	if err != nil {
		return err
	}
	card, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleGroup, "Mod details: "+name)
	if err != nil {
		return err
	}
	switchNode, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleSwitch, "Enabled: "+name)
	if err != nil {
		return err
	}
	if switchNode.Checked != expectedEnabled || switchNode.Mixed {
		return fmt.Errorf("switch checked/mixed = %t/%t, want %t/false: %+v", switchNode.Checked, switchNode.Mixed, expectedEnabled, switchNode)
	}
	if !settingsInstallAccessRectInside(list, list.Bounds, viewport) {
		return fmt.Errorf("Mod list is offscreen, clipped, or outside viewport: %+v viewport=%+v", list, viewport)
	}
	if !settingsInstallAccessRectInside(card, card.Bounds, viewport) || !settingsInstallAccessRectInside(card, card.Bounds, list.Bounds) {
		return fmt.Errorf("named card is offscreen, clipped, or outside Mod list/viewport: card=%+v list=%+v viewport=%+v", card, list.Bounds, viewport)
	}
	if !settingsInstallAccessRectInside(switchNode, switchNode.Bounds, card.Bounds) || !settingsInstallAccessRectInside(switchNode, switchNode.Bounds, list.Bounds) || !settingsInstallAccessRectInside(switchNode, switchNode.Bounds, viewport) {
		return fmt.Errorf("named switch is not positively visible inside named card, Mod list, and viewport: switch=%+v card=%+v list=%+v viewport=%+v", switchNode, card.Bounds, list.Bounds, viewport)
	}
	return nil
}

func assertHiddenBulkRootReconciliation(t *testing.T, bus *uiapp.EventBus, libraryID, idA, idB, idC string, expected [3]bool) map[string]bool {
	t.Helper()
	// The Library completion hook fires only after the root adapter receives and
	// applies the real backend snapshot.
	workspace := bus.SessionState().Workspace()
	if workspace == nil || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != libraryID {
		t.Fatalf("production root session active workspace after Library completion = %+v; want library %q", workspace, libraryID)
	}
	states := make(map[string]bool, 3)
	for _, mod := range workspace.ModsByLibraryID[libraryID] {
		states[mod.ID] = mod.IsEnabled
	}
	_, hasA := states[idA]
	_, hasB := states[idB]
	_, hasC := states[idC]
	if len(states) != 3 || !hasA || !hasB || !hasC || states[idA] != expected[0] || states[idB] != expected[1] || states[idC] != expected[2] {
		t.Fatalf("production root session state=%v; want A/B/C=%t/%t/%t", states, expected[0], expected[1], expected[2])
	}
	return states
}

func TestHiddenBulkSelectAllAccessAssociation(t *testing.T) {
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	base := []ui.AccessInfo{{Role: ui.RoleCheckBox, Name: "Select all visible", Bounds: ui.Rect{X: 40, Y: 20, W: 24, H: 24}, Mixed: true}}
	if err := validateHiddenBulkSelectAllAccess(base, false, true, viewport); err != nil {
		t.Fatalf("valid mixed Select all visible evidence rejected: %v", err)
	}
	selected := append([]ui.AccessInfo(nil), base...)
	selected[0].Mixed = false
	selected[0].Checked = true
	if err := validateHiddenBulkSelectAllAccess(selected, true, false, viewport); err != nil {
		t.Fatalf("valid checked Select all visible evidence rejected: %v", err)
	}
	unchecked := append([]ui.AccessInfo(nil), base...)
	unchecked[0].Mixed = false
	if err := validateHiddenBulkSelectAllAccess(unchecked, false, false, viewport); err != nil {
		t.Fatalf("valid unchecked Select all visible evidence rejected: %v", err)
	}

	for _, tc := range []struct {
		name   string
		mutate func([]ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "duplicate selector", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { return append(nodes, nodes[0]) }},
		{name: "clipped selector", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[0].Bounds.X = 1190; return nodes }},
		{name: "offscreen selector", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[0].Offscreen = true; return nodes }},
		{name: "zero-sized selector", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[0].Bounds.W = 0; return nodes }},
		{name: "disabled selector", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[0].Disabled = true; return nodes }},
		{name: "wrong mixed state", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[0].Mixed = false; return nodes }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := tc.mutate(append([]ui.AccessInfo(nil), base...))
			if err := validateHiddenBulkSelectAllAccess(nodes, false, true, viewport); err == nil {
				t.Fatal("invalid Select all visible access evidence passed validation")
			}
		})
	}
}

func TestHiddenBulkEnabledSwitchAccessAssociation(t *testing.T) {
	const (
		id   = "bulk-disabled-alpha-id"
		name = hiddenBulkAlpha
	)
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	base := []ui.AccessInfo{
		{Role: ui.RoleScroll, Name: "Mod list", Bounds: ui.Rect{X: 20, Y: 80, W: 1160, H: 680}},
		{Role: ui.RoleGroup, Name: "Mod details: " + name, Bounds: ui.Rect{X: 30, Y: 100, W: 300, H: 180}},
		{Role: ui.RoleSwitch, Name: "Enabled: " + name, Bounds: ui.Rect{X: 260, Y: 140, W: 60, H: 32}, Checked: false},
	}
	if err := validateHiddenBulkEnabledSwitchAccess(base, id, name, false, viewport); err != nil {
		t.Fatalf("valid disabled exact-ID switch evidence rejected: %v", err)
	}
	if err := validateHiddenBulkEnabledSwitchAccess(base, id, name, true, viewport); err == nil {
		t.Fatal("disabled switch evidence passed when enabled state was required")
	}
	for _, tc := range []struct {
		name   string
		mutate func([]ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "switch belongs to wrong card", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[2].Bounds = ui.Rect{X: 445, Y: 140, W: 60, H: 32}
			return append(nodes, ui.AccessInfo{Role: ui.RoleGroup, Name: "Mod details: Other mod", Bounds: ui.Rect{X: 430, Y: 100, W: 300, H: 180}})
		}},
		{name: "switch clipped by card", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[2].Bounds.X = 310
			return nodes
		}},
		{name: "duplicate switch", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { return append(nodes, nodes[2]) }},
		{name: "duplicate named card", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { return append(nodes, nodes[1]) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]ui.AccessInfo(nil), base...)
			nodes = tc.mutate(nodes)
			if err := validateHiddenBulkEnabledSwitchAccess(nodes, id, name, false, viewport); err == nil {
				t.Fatal("invalid switch/card association passed validation")
			}
		})
	}
}
