//go:build e2e && !server

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestHeadlessProductionDesktopRootRouteScrollWide(t *testing.T) {
	withRegistryMatchSandbox(t, func(t *testing.T, root string) { verifyRouteScroll(t, root, 1200) })
}

func TestHeadlessProductionDesktopRootRouteScrollNarrow(t *testing.T) {
	withRegistryMatchSandbox(t, func(t *testing.T, root string) { verifyRouteScroll(t, root, 640) })
}

func verifyRouteScroll(t *testing.T, root string, width float32) {
	desktopTaskStateDir = filepath.Join(root, "task-state")
	bus := uiapp.NewEventBus()
	fixture := testkit.NewFixtureAt(t, filepath.Join(root, "app"))
	var archives []string
	for i := 1; i <= 32; i++ {
		archives = append(archives, fixture.WriteArchive(fmt.Sprintf("Local Pilot %02d", i), "gear.txt"))
	}
	fixture.InstallArchives(archives...)
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		rows := []map[string]any{}
		item := func(i int) map[string]any {
			return map[string]any{"id": i, "name": fmt.Sprintf("Night Flight %02d", i), "guid": fmt.Sprintf("flight-%d", i), "slug": fmt.Sprintf("flight-%d", i)}
		}
		switch {
		case r.URL.Path == "/mods":
			start := 1
			if r.URL.Query().Get("query") == "second" {
				start = 101
			}
			for i := start; i < start+24; i++ {
				rows = append(rows, item(i))
			}
		case r.URL.Path == "/addons":
		case strings.HasSuffix(r.URL.Path, "/versions"):
			for i := 1; i <= 16; i++ {
				rows = append(rows, map[string]any{
					"id": 100 + i, "version": fmt.Sprintf("1.0.%d", i),
					"link": "http://" + r.Host + "/archive.zip", "content_length": 128,
					"spt_version_constraint": "^4.0.0",
					"description":            fmt.Sprintf("Flight paths and terrain improvements for route %d.", i),
				})
			}
		case strings.HasPrefix(r.URL.Path, "/mod/"):
			var id int
			if _, err := fmt.Sscanf(r.URL.Path, "/mod/%d", &id); err != nil {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": item(id)})
			return
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rows, "meta": map[string]int{"current_page": 1, "last_page": 1}})
	}))
	defer forge.Close()
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = forge.URL
	settings.Theme = config.ThemeLight
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	if err := fixture.App.Library.WaitForInitialLoad(); err != nil {
		t.Fatal(err)
	}
	var registry *screens.RegistryState
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithRegistryHook(b, bus, manage, func(s *screens.RegistryState) { registry = s })
	})
	defer uiapp.RegisterRootScreens(desktopRootScreens)
	defer func() {
		if registry != nil {
			waitForRegistryPaginationAsync(t, registry)
		}
	}()
	tester := ui.NewTester(RootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), width, 680)
	waitForDesktopRootWorkspace(t, tester, bus)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q failed %v UI=%q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	wait := func(label string) {
		t.Helper()
		if !waitForDesktopRootText(t, tester, label) {
			t.Fatalf("missing %q UI=%q", label, tester.Texts())
		}
	}
	visible := func(role ui.AccessRole, label string) ui.AccessInfo {
		t.Helper()
		a, ok := tester.AccessByRole(role, label)
		if !ok || a.Offscreen || a.Bounds.H <= 0 {
			t.Fatalf("expected visible %q: %+v", label, a)
		}
		return a
	}
	scroll := func(label string, dy float32) {
		t.Helper()
		node := visible(ui.RoleScroll, label)
		tester.Scroll(ui.Point{X: node.Bounds.X + 30, Y: node.Bounds.Y + 50}, 0, dy)
		tester.Frame()
	}
	awayBack := func(route string) {
		t.Helper()
		click("Settings")
		wait("Enable mods after installation")
		click(route)
		tester.Frame()
	}

	// Use real pointer scrolling and check visible anchors in the remounted
	// content. Selection is intentionally above the Library viewport.
	narrow := width <= 800
	wait("Local Pilot 01")
	if narrow {
		click("Grid view")
	} else {
		click("List view")
	}
	click("Select Local Pilot 01")
	scroll(locales.LibraryListLabel(), 384)
	local := visible(ui.RoleCheckBox, "Select Local Pilot 07")
	awayBack("Library")
	if got := visible(ui.RoleCheckBox, "Select Local Pilot 07"); got.Bounds != local.Bounds {
		t.Fatalf("Library row moved: %+v -> %+v", local.Bounds, got.Bounds)
	}
	if a, ok := tester.AccessByRole(ui.RoleCheckBox, "Select Local Pilot 01"); !ok || !a.Checked || !a.Offscreen {
		t.Fatalf("lost offscreen selection: %+v", a)
	}
	click("Search mods")
	tester.Type("Pilot 1")
	wait("Local Pilot 10")
	visible(ui.RoleCheckBox, "Select Local Pilot 10")

	click("Registry")
	wait("Night Flight 01")
	resultY := func() float32 { return visible(ui.RoleButton, "Night Flight 07").Bounds.Y }
	if narrow {
		// Narrow mode swaps out the entire results pane while inspecting.
		click("List view")
		scroll(locales.RegistryA11yResults(), 318)
		y := resultY()
		awayBack("Registry")
		if got := resultY(); got != y {
			t.Fatalf("narrow results moved: %g -> %g", y, got)
		}
		scroll(locales.RegistryA11yResults(), -5000)
	}
	click("Night Flight 01")
	wait("v1.0.1")
	filterY := visible(ui.RoleCheckBox, locales.RegistryDetailCompatibleOnly()).Bounds.Y
	var results float32
	if !narrow {
		scroll(locales.RegistryA11yResults(), 318)
		results = resultY()
	}
	scroll(locales.RegistryA11yDetailContent(), 272)
	releaseY := func() float32 { return visible(ui.RoleButton, locales.RegistryActionsInstallVersion("1.0.4")).Bounds.Y }
	y := releaseY()
	awayBack("Registry")
	if got := releaseY(); got != y {
		t.Fatalf("release moved: %g -> %g", y, got)
	}
	if !narrow {
		if got := resultY(); got != results {
			t.Fatalf("wide results moved: %g -> %g", results, got)
		}
	}

	click(locales.RegistryDetailClose())
	scroll(locales.RegistryA11yResults(), -5000)
	click("Night Flight 02")
	wait("v1.0.1")
	if got := visible(ui.RoleCheckBox, locales.RegistryDetailCompatibleOnly()).Bounds.Y; got != filterY {
		t.Fatalf("new detail inherited previous position: got %g, want %g", got, filterY)
	}
	click(locales.RegistryDetailClose())
	scroll(locales.RegistryA11yResults(), 318)
	click("Search Forge")
	tester.Type("second")
	wait("Night Flight 101")
	visible(ui.RoleButton, "Night Flight 101")
}
