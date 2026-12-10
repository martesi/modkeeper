//go:build e2e

package uiapp_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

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
