//go:build e2e

package uiapp_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func assertVisibleTaskHistoryStatus(t *testing.T, tester *ui.Tester, taskID, title, status string) {
	t.Helper()
	// Task identity is verified by the matching history event at the call site.
	// Here we verify the user-facing group contains its visible status.
	row, rowVisible := tester.AccessByRole(ui.RoleGroup, title)
	if !rowVisible || row.Offscreen {
		t.Fatalf("Task Center did not render history row %q for task %s: %q", title, taskID, tester.Texts())
	}
	count := 0
	for _, node := range tester.AccessAll() {
		box := node.Bounds
		if node.Role == ui.RoleText && node.Name == status && !node.Offscreen &&
			box.X >= row.Bounds.X && box.Y >= row.Bounds.Y &&
			box.X+box.W <= row.Bounds.X+row.Bounds.W && box.Y+box.H <= row.Bounds.Y+row.Bounds.H {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("Task Center history row %q for %s contains %d visible statuses %q: %q", title, taskID, count, status, tester.Texts())
	}
}
