//go:build !js

package uiapp_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestRootCommandPalette(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	if !tester.HasText("Library mods") {
		t.Fatalf("Ctrl+K did not open palette: %q", tester.Texts())
	}
	tester.Type("Settings")
	tester.Frame()
	if installedLibraryState.Search != "Settings" || installedRegistryState.Query != "Settings" {
		t.Fatalf("palette query did not reach screen search state: Library=%q Registry=%q", installedLibraryState.Search, installedRegistryState.Query)
	}
	if !tester.HasText("Settings") || tester.HasText("No results") {
		t.Fatalf("palette query did not filter results: %q", tester.Texts())
	}
	tester.KeyDown(ui.KeyEnter)
	tester.Frame()
	if !tester.HasText("Find and configure settings instantly.") {
		t.Fatalf("Enter did not navigate to Settings: %q", tester.Texts())
	}
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	tester.KeyDown(ui.KeyEscape)
	tester.Frame()
	if tester.HasText("Library mods") {
		t.Fatalf("Escape did not close palette: %q", tester.Texts())
	}
}

func TestRootSearchShortcutOpensFocusedPaletteAndForwardsQuery(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyF)
	if !tester.HasText("Library mods") || !tester.Focused("Library mods") {
		t.Fatalf("Cmd-F did not open and focus the contextual search palette: %q", tester.Texts())
	}
	tester.Type("native search query")
	if installedLibraryState.Search != "native search query" {
		t.Fatalf("Cmd-F query was not forwarded to Library state: %q", installedLibraryState.Search)
	}
	tester.Key(0, ui.KeyEscape)
	if tester.HasText("Library mods") {
		t.Fatalf("Escape did not close Cmd-F palette: %q", tester.Texts())
	}
}

func TestRootPaletteDefaultsToLocateInstalledMod(t *testing.T) {
	fixture := testkit.NewFixture(t)
	fixture.InstallArchives(fixture.WriteArchive("palette-example", "entry.dll"))
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyK)
	if !tester.HasText("Locate") || tester.HasText("Navigation") {
		t.Fatalf("default palette did not show contextual mod: %q", tester.Texts())
	}
	tester.Key(0, ui.KeyEnter)
	if tester.HasText("Library mods") || installedLibraryState.Search != "" {
		t.Fatalf("Enter did not locate the mod without changing the query: search=%q texts=%q", installedLibraryState.Search, tester.Texts())
	}
}

func TestRootPaletteReopenAndPointerLocate(t *testing.T) {
	fixture := testkit.NewFixture(t)
	fixture.InstallArchives(fixture.WriteArchive("palette-example", "entry.dll"))
	workspace := fixture.Workspace()
	mod := workspace.ModsByLibraryID[*workspace.ActiveLibraryID][0]
	bus := uiapp.NewEventBus()
	var located []string
	uiapp.RegisterRootScreens(func(uiapp.Backend, *uiapp.EventBus, func()) uiapp.RootScreens {
		return uiapp.RootScreens{
			Library:   func(c *ui.Context, _ uiapp.Theme) { ui.Text(c, "Fixture library") },
			LocateMod: func(id string) { located = append(located, id) },
		}
	})
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type(mod.Name)
	tester.Key(0, ui.KeyEnter)
	if len(located) != 1 || located[0] != mod.ID {
		t.Fatalf("keyboard locate = %v, want %q", located, mod.ID)
	}
	if err := tester.Click("shell.search-trigger"); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type(mod.Name)
	if !tester.HasText("Locate") || !tester.Focused("Library mods") {
		t.Fatalf("reopened palette has no focused matching result: %q", tester.Texts())
	}
	tester.ClickAt(600, 428)
	if len(located) != 2 || located[1] != mod.ID || tester.HasText("Library mods") {
		t.Fatalf("pointer locate = %v, palette texts = %q", located, tester.Texts())
	}
}

func TestRootRegistryPaletteEditsRegistryQuery(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	if !tester.HasText("Registry query") || !tester.HasText("Search Forge mods & addons…") {
		t.Fatalf("Registry palette omitted its query context: %q", tester.Texts())
	}
	tester.Type("My query")
	tester.Frame()
	if installedRegistryState.Query != "My query" {
		t.Fatalf("palette query did not update Registry field: %q", installedRegistryState.Query)
	}
}

func TestRootPaletteDoesNotOpenDuringComposition(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Compose("に", 1)
	tester.Key(0, ui.KeyK)
	tester.Frame()
	if tester.HasText("Library mods") {
		t.Fatalf("composition key opened palette: %q", tester.Texts())
	}
}

func TestRootPaletteKeyboardAndClickTarget(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyK)
	if !tester.Focused("Library mods") {
		t.Fatalf("palette did not focus its search field: %q", tester.Texts())
	}
	tester.Type("Registry")
	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Registry") {
		t.Fatalf("palette item did not navigate: %q", tester.Texts())
	}
}

func TestRootPaletteArrowSelectionAndComposition(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Compose("に", 1)
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Key(0, ui.KeyEscape)
	if !tester.HasText("Library mods") {
		t.Fatal("composition keys closed or activated palette")
	}
	tester.Compose("", 0)
	tester.Type("Registry")
	tester.Key(0, ui.KeyEnter)
	if !tester.HasText("Registry query") && !tester.HasText("Search Forge mods & addons…") {
		t.Fatalf("arrow and Enter did not navigate to Registry: %q", tester.Texts())
	}
}

func TestRootPalettePointerReopensExistingQuery(t *testing.T) {
	fixture := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("Settings")
	tester.Key(0, ui.KeyEscape)
	if err := tester.Click("shell.search-trigger"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Library mods") || !tester.HasText("Settings") || tester.HasText("Task Center") {
		t.Fatalf("pointer reopen lost the existing query: %q", tester.Texts())
	}
}
