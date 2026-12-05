//go:build e2e

package uiapp_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func assertTaskCenterCloseTooltip(t *testing.T, tester *ui.Tester, wantVisible bool) {
	t.Helper()
	var closeButton, tooltip ui.AccessInfo
	var closeCount, tooltipCount int
	for _, element := range tester.AccessAll() {
		if element.Role == ui.RoleButton && element.Name == "Close task center" {
			closeButton = element
			closeCount++
		}
		if element.Role == ui.RoleTooltip && element.Name == "Close task center" {
			tooltip = element
			tooltipCount++
		}
	}
	if closeCount != 1 || !closeButton.Focused {
		t.Fatalf("found %d Close task center buttons; want one semantically focused button: %+v", closeCount, closeButton)
	}
	wantTooltipCount := 0
	if wantVisible {
		wantTooltipCount = 1
	}
	if tooltipCount != wantTooltipCount {
		t.Fatalf("found %d Close task center tooltips, want %d (button=%+v tooltip=%+v)",
			tooltipCount, wantTooltipCount, closeButton, tooltip)
	}
	if wantVisible && (tooltip.Bounds.W <= 0 || tooltip.Bounds.H <= 0 ||
		tooltip.Bounds.X < 0 || tooltip.Bounds.Y < 0 ||
		tooltip.Bounds.X+tooltip.Bounds.W > 1200 || tooltip.Bounds.Y+tooltip.Bounds.H > 800 ||
		tooltip.Bounds.Y+tooltip.Bounds.H > closeButton.Bounds.Y) {
		t.Fatalf("Close task center tooltip is not visibly bounded above its button: %+v", tooltip)
	}
}

func assertVisibleTaskHistoryStatus(t *testing.T, tester *ui.Tester, taskID, status string) {
	t.Helper()
	// Tester exposes label bounds but not parent-child relations, so prove the
	// visible status text lies inside this task's specifically labelled row.
	row, rowVisible := tester.Find("task-history." + taskID)
	if !rowVisible {
		t.Fatalf("Task Center did not render history row for task %s: %q", taskID, tester.Texts())
	}
	statusBounds, statusVisible := tester.Find(status)
	if !statusVisible || statusBounds.X < row.X || statusBounds.Y < row.Y ||
		statusBounds.X+statusBounds.W > row.X+row.W || statusBounds.Y+statusBounds.H > row.Y+row.H {
		t.Fatalf("Task Center history row %s does not visibly contain status %q (row=%+v status=%+v visible=%t): %q",
			taskID, status, row, statusBounds, statusVisible, tester.Texts())
	}
}
