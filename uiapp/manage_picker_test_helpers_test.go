package uiapp_test

import (
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func waitForManagePickerDirectory(t *testing.T, tester *ui.Tester, path string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		breadcrumb, hasBreadcrumb := tester.AccessByRole(ui.RoleButton, "Browse path "+path)
		selectDirectory, hasSelectDirectory := tester.AccessByRole(ui.RoleButton, "Select this directory")
		if hasBreadcrumb && breadcrumb.Bounds.W > 0 && hasSelectDirectory && !selectDirectory.Disabled {
			return
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("Manage Library picker did not show ready directory %q: breadcrumb=%+v present=%t selector=%+v present=%t UI=%q",
				path, breadcrumb.Bounds, hasBreadcrumb, selectDirectory, hasSelectDirectory, tester.Texts())
		}
		tester.Frame()
		runtime.Gosched()
	}
}
