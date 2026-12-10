//go:build !js

package uiapp_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestRootLibraryActionsReachHostCallbacks(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	backend := uiapp.NewDesktopBackend(fixture.App, bus)
	var imported, managed bool
	uiapp.RegisterRootScreens(func(b uiapp.Backend, _ *uiapp.EventBus, manage func()) uiapp.RootScreens {
		state := screens.NewLibraryState()
		return uiapp.RootScreens{
			Library: func(c *ui.Context, theme uiapp.Theme) {
				screens.LibraryViewWithActions(c, b, theme, state, func() { managed = true; manage() }, func() { imported = true }, nil)
			},
		}
	})
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	for _, action := range []string{"Manage Library", "Sync"} {
		count := 0
		for _, node := range tester.AccessAll() {
			if node.Role == ui.RoleButton && node.Name == action {
				count++
			}
		}
		if got := count; got != 1 {
			t.Fatalf("%q actions = %d, want one: %q", action, got, tester.Texts())
		}
	}
	if !tester.HasText("Add Mod") {
		t.Fatalf("active empty library is missing header and import-card actions: %q", tester.Texts())
	}
	if err := tester.Click("Add Mod"); err != nil {
		t.Fatal(err)
	}
	if !imported {
		t.Fatal("Library import entry did not call the host callback")
	}
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatal(err)
	}
	if !managed {
		t.Fatal("Library manage entry did not call the host callback")
	}
}

func TestRootManageLibraryOpensOneDialogAndCreateForm(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Add library"); err != nil {
		t.Fatal(err)
	}
	if got := countText(tester.Texts(), "Create library"); got != 1 {
		t.Fatalf("create forms = %d, want one: %q", got, tester.Texts())
	}
	if got := countText(tester.Texts(), "Close manage library"); got != 1 {
		t.Fatalf("manage dialogs = %d, want one: %q", got, tester.Texts())
	}
	if _, ok := tester.Find("manage-library.scroll"); !ok {
		t.Fatal("Manage Library dialog is missing its scroll view")
	}
	const narrowWidth = 560
	tester.SetSize(narrowWidth, 600)
	dialog, ok := tester.Find("manage-library.dialog")
	if !ok || dialog.W != narrowWidth-48 || dialog.X < 0 || dialog.X+dialog.W > narrowWidth {
		t.Fatalf("Manage Library dialog extends outside the resized window: %+v, present=%t", dialog, ok)
	}
	for _, name := range []string{"Browse game path", "Create library"} {
		button, ok := tester.AccessByRole(ui.RoleButton, name)
		if !ok || button.Bounds.W < 100 || button.Bounds.X+button.Bounds.W > narrowWidth {
			t.Errorf("%s button must fit in the resized window: bounds=%+v present=%t", name, button.Bounds, ok)
		}
	}
	closeButton, hasClose := tester.AccessByRole(ui.RoleButton, "Close manage library")
	box := closeButton.Bounds
	if !hasClose || box.W != 32 || box.H != 32 ||
		box.X < dialog.X || box.Y < dialog.Y || box.X+box.W > dialog.X+dialog.W || box.Y+box.H > dialog.Y+dialog.H {
		t.Fatalf("close target = %+v present=%t; want 32x32 inside the resized dialog", box, hasClose)
	}
	right := dialog.X + dialog.W - (box.X + box.W/2)
	top := box.Y + box.H/2 - dialog.Y
	if right < 32 || right > 34 || top < 30 || top > 32 {
		t.Errorf("close center inset = right %v, top %v; want about right 33, top 31", right, top)
	}
	if err := tester.Click("Close manage library"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if _, stillOpen := tester.Find("manage-library.dialog"); stillOpen {
		t.Fatal("close button did not dismiss the resized dialog")
	}
}

func countText(texts []string, want string) int {
	count := 0
	for _, text := range texts {
		if text == want {
			count++
		}
	}
	return count
}
