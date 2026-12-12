package uiapp_test

import (
	"runtime"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func waitForManagePickerDirectory(t *testing.T, tester *ui.Tester, path string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		tester.Frame()
		if managePickerDirectoryReady(tester, path) {
			return
		}
		if !time.Now().Before(deadline) {
			directory, hasDirectory := tester.AccessByRole(ui.RoleTextField, "Game path")
			selectDirectory, hasSelectDirectory := tester.AccessByRole(ui.RoleButton, "Select this directory")
			t.Fatalf("Manage Library picker did not show ready directory %q: current=%q present=%t selector=%+v present=%t UI=%q",
				path, directory.Value, hasDirectory, selectDirectory, hasSelectDirectory, tester.Texts())
		}
		runtime.Gosched()
	}
}

func managePickerDirectoryReady(tester *ui.Tester, path string) bool {
	directory, hasDirectory := tester.AccessByRole(ui.RoleTextField, "Game path")
	selectDirectory, hasSelectDirectory := tester.AccessByRole(ui.RoleButton, "Select this directory")
	return hasDirectory && directory.Value == path && directory.Bounds.W > 0 &&
		hasSelectDirectory && !selectDirectory.Disabled
}

func TestManagePickerReadinessRequiresFreshExactPath(t *testing.T) {
	currentPath := ui.NewSignal("game/SPT")
	var c *ui.Context
	const ancestorPath = "game"
	tester := ui.NewTester(func() {
		c = ui.Current()
		ui.TextInput(currentPath).Label("Game path").Style(s.Width(s.Fill))
		ui.Button("Parent folder")
		ui.Button("Select this directory")
	}, 800, 600)

	ancestor, hasAncestor := tester.AccessByRole(ui.RoleButton, "Parent folder")
	selectDirectory, hasSelectDirectory := tester.AccessByRole(ui.RoleButton, "Select this directory")
	if !hasAncestor || ancestor.Bounds.W == 0 || !hasSelectDirectory || selectDirectory.Disabled {
		t.Fatalf("regression fixture lacks the ready-looking parent control: parent=%+v present=%t selector=%+v present=%t",
			ancestor, hasAncestor, selectDirectory, hasSelectDirectory)
	}
	if managePickerDirectoryReady(tester, ancestorPath) {
		t.Fatal("parent control made the nested directory appear ready as its parent")
	}

	c.Post(func() { currentPath.Set(ancestorPath) })
	if managePickerDirectoryReady(tester, ancestorPath) {
		t.Fatal("stale text-field frame made the previous nested directory appear current")
	}
	waitForManagePickerDirectory(t, tester, ancestorPath)
	if !managePickerDirectoryReady(tester, ancestorPath) {
		t.Fatal("fresh frame did not expose the current directory path")
	}
}
