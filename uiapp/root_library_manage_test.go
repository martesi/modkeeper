//go:build !js

package uiapp_test

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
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
			Library: func(theme uiapp.Theme) {
				screens.LibraryViewWithActions(b, theme, state, func() { managed = true; manage() }, func() { imported = true }, nil)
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
	if _, ok := tester.Find("Library form"); !ok {
		t.Fatal("Manage Library dialog is missing its scroll view")
	}
	const narrowWidth = 560
	tester.Resize(float32(narrowWidth), float32(600))
	dialog, ok := tester.Find("Manage Library dialog")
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
	if _, stillOpen := tester.Find("Manage Library dialog"); stillOpen {
		t.Fatal("close button did not dismiss the resized dialog")
	}
}

func TestRootManageShortDialogRebuildsAndShowsHistory(t *testing.T) {
	bus := uiapp.NewEventBus()
	var desktopBackend uiapp.Backend
	fixture := testkit.NewFixtureWithAppSetup(t, func(fixture *testkit.Fixture) func() {
		desktopBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return nil
	})
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(desktopBackend, bus), 800, 400)
	waitForRoot(t, tester)
	library := fixture.Workspace().Libraries[0].Summary

	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	assertVisibleFooter := func(label string) {
		t.Helper()
		dialog, dialogOK := tester.Find("Manage Library dialog")
		body, bodyOK := tester.Find("Library form")
		button, found := tester.AccessByRole(ui.RoleButton, label)
		if !dialogOK || !bodyOK || !found || button.Offscreen || button.Disabled || button.Bounds.H < 32 ||
			button.Bounds.Y < body.Y+body.H || button.Bounds.Y+button.Bounds.H > dialog.Y+dialog.H {
			t.Fatalf("%q must remain enabled in a visible footer below the form: dialog=%+v body=%+v button=%+v", label, dialog, body, button)
		}
	}

	click("Manage Library")
	deletion := "Delete Library " + library.Name
	assertVisibleFooter(deletion)
	focusRootControl(t, tester, deletion)
	tester.Key(0, ui.KeyEnter)
	waitForRootText(t, tester, "Delete "+library.Name+"?")
	confirm, found := tester.AccessByRole(ui.RoleButton, "Confirm library deletion")
	body, _ := tester.Find("Library form")
	if !found || confirm.Offscreen || confirm.Bounds.Y < body.Y || confirm.Bounds.Y+confirm.Bounds.H > body.Y+body.H {
		t.Fatalf("Delete confirmation must open visibly within the form body: body=%+v button=%+v found=%t", body, confirm, found)
	}
	rebuild, hasRebuild := tester.AccessByRole(ui.RoleButton, "Rebuild Cache")
	if !hasRebuild || !rebuild.Disabled || !tester.Focused("Cancel library deletion") {
		t.Fatalf("confirmation must disable Rebuild and focus Cancel: rebuild=%+v present=%t", rebuild, hasRebuild)
	}
	tester.Key(0, ui.KeyEnter)
	if tester.HasText("Delete "+library.Name+"?") || !tester.Focused(deletion) {
		t.Fatal("keyboard cancellation did not restore focus to the Delete opener")
	}
	if entries := fixture.Workspace().Libraries; len(entries) != 1 || entries[0].Summary == nil || entries[0].Summary.ID != library.ID {
		t.Fatalf("cancelling Delete changed the active registration: %+v", entries)
	}

	click("Add library")
	assertVisibleFooter("Create library")
	click(library.Name)
	assertVisibleFooter("Rebuild Cache")
	click("Rebuild Cache")
	// Leave the Rebuild hover target before testing the dialog shortcut; a
	// visible tooltip owns the first Escape independently of the dialog.
	tester.MoveTo(ui.Point{X: 0, Y: 0})
	tester.Key(0, ui.KeyEscape)
	for deadline := time.Now().Add(time.Second); ; tester.Frame() {
		if _, open := tester.AccessByRole(ui.RoleDialog, "Manage Library dialog"); !open {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Escape did not close Manage Library")
		}
	}
	click("Tasks")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, entry := range installedTaskCenter.History() {
			if string(entry.Operation) == string(models.TaskOperationCacheRebuild) && entry.LibraryID == library.ID && entry.Status == "success" {
				cache := fixture.Workspace().Libraries[0].Summary.CacheStatus
				if cache.State != models.CacheStateReady || cache.LastRebuiltAt == nil {
					t.Fatalf("real rebuild did not update the cache: %+v", cache)
				}
				waitForRootText(t, tester, "Cache rebuild · Library: "+library.Name)
				waitForRootText(t, tester, "Completed")
				return
			}
		}
		tester.Frame()
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("no successful real cache rebuild in Task Center history: %+v", installedTaskCenter.History())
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

type failingRootDeleteBackend struct{ uiapp.Backend }

func (b failingRootDeleteBackend) DeleteLibrary(models.DeleteLibraryInput) (*models.LibraryWorkspace, error) {
	return nil, errors.New("Files are open. Close them before deleting this library.")
}

func TestRootManageLibraryDeleteFailureUsesTopmostToast(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	b := failingRootDeleteBackend{uiapp.NewDesktopBackend(fixture.App, bus)}
	installRootScreens(new(uiapp.Theme))
	const width, height = 1200, 800
	tt := ui.NewTester(uiapp.NewRootView(b, bus), width, height)
	waitForRoot(t, tt)
	library := fixture.Workspace().Libraries[0].Summary
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Manage Library")
	click("Delete Library " + library.Name)
	click("Confirm library deletion")
	waitForRootText(t, tt, "Couldn’t remove library")
	waitForRootText(t, tt, "Files are open. Close them before deleting this library.")
	alert, ok := tt.AccessByRole(ui.RoleAlert, "Couldn’t remove library")
	if !ok || alert.Bounds.X+alert.Bounds.W < width-20 || alert.Bounds.Y+alert.Bounds.H < height-20 {
		t.Fatalf("expected the production bottom-right alert: %+v, found=%t", alert, ok)
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Manage Library dialog"); !ok || tt.HasText("Confirm library deletion") {
		t.Fatal("failure must keep Manage Library open and close confirmation")
	}
	click("Dismiss error notification")
	if tt.HasText("Couldn’t remove library") || !tt.Focused("Delete Library "+library.Name) {
		t.Fatal("dismissal did not clear the toast and restore focus")
	}
}
