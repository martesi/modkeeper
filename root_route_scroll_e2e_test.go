//go:build e2e && !server

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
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

	gate := &routeAppearanceGate{Backend: uiapp.NewDesktopBackend(fixture.App, bus), began: make(chan config.AppearancePatch, 1), release: make(chan error, 1)}
	defer close(gate.release)
	tester := ui.NewTester(RootView(gate, bus), width, 680)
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
	if narrow {
		click("List view")
	}
	// Both grid and list stay mounted under the dialog. Scroll the results
	// before opening, since the scrim must block the wheel afterward.
	scroll(locales.RegistryA11yResults(), 318)
	result := func() ui.AccessInfo { return visible(ui.RoleButton, "Night Flight 07") }
	origin := result().Bounds
	awayBack("Registry")
	if result().Bounds != origin {
		t.Fatalf("results moved after route change: %+v -> %+v", origin, result().Bounds)
	}
	before := visible(ui.RoleScroll, locales.RegistryA11yResults()).Bounds
	rail, title, paper := tester.Image().RGBAAt(24, 100), tester.Image().RGBAAt(100, 10), tester.Image().RGBAAt(55, 100)
	click("Night Flight 07")
	wait("v1.0.1")
	tester.Advance(250 * time.Millisecond)
	if !result().Disabled || result().Bounds != origin || visible(ui.RoleScroll, locales.RegistryA11yResults()).Bounds != before {
		t.Fatalf("covered results still enabled or resized: %+v -> %+v", origin, result())
	}
	if !tester.Focused(locales.RegistryDetailClose()) || tester.Image().RGBAAt(24, 100) != rail || tester.Image().RGBAAt(100, 10) != title {
		t.Fatal("expected focus on Close and untouched rail and title bar")
	}
	// The uncovered workspace gutter should show a 15% black scrim.
	// Allow a single byte of rounding when compositing each channel.
	dim := tester.Image().RGBAAt(55, 100)
	for _, channel := range [][2]uint8{{paper.R, dim.R}, {paper.G, dim.G}, {paper.B, dim.B}} {
		want := (85*int(channel[0]) + 50) / 100
		if got := int(channel[1]); got < want-1 || got > want+1 {
			t.Fatalf("expected 15%% black over %v, got %v", paper, dim)
		}
	}
	chooseRegistryVersion(t, tester)
	if !narrow {
		verifyRegistryOverlayInteractions(t, tester, registry)
		scroll(locales.RegistryA11yResults(), 318)
		if result().Bounds != origin {
			t.Fatal("wheel reached covered results")
		}
	}
	filterY := visible(ui.RoleSwitch, locales.RegistryDetailCompatibleOnly()).Bounds.Y
	scroll(locales.RegistryDetailSelectRelease(), 272)
	releaseY := func() float32 { return visible(ui.RoleButton, locales.RegistryActionsInstallVersion("1.0.4")).Bounds.Y }
	y := releaseY()
	awayBack("Registry")
	if got := releaseY(); got != y {
		t.Fatalf("release moved: %g -> %g", y, got)
	}
	if result().Bounds != origin {
		t.Fatal("returning to detail moved results")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if !tester.Focused(locales.RegistryDetailChooseVersion()) {
		t.Fatal("sheet dismissal lost trigger focus")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if !result().Focused || result().Disabled || result().Bounds != origin {
		t.Fatalf("did not restore trigger: %+v", result())
	}
	scroll(locales.RegistryA11yResults(), -5000)
	click("Night Flight 02")
	wait("v1.0.1")
	chooseRegistryVersion(t, tester)
	if got := visible(ui.RoleSwitch, locales.RegistryDetailCompatibleOnly()).Bounds.Y; got != filterY {
		t.Fatalf("new detail inherited previous position: got %g, want %g", got, filterY)
	}
	click(locales.RegistryDetailClose())
	if !tester.Focused("Night Flight 02") {
		t.Fatal("Close did not return focus")
	}
	scroll(locales.RegistryA11yResults(), 318)
	click("Search Forge")
	tester.Type("second")
	wait("Night Flight 101")

	visible(ui.RoleButton, "Night Flight 101")

	holdDark := func() {
		t.Helper()
		click("Settings")
		click("Dark")
		select {
		case pending := <-gate.began:
			if pending.Theme != config.ThemeDark {
				t.Fatalf("held appearance choice = %v", pending.Theme)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("appearance save did not start")
		}
	}
	failDark := func() {
		t.Helper()
		dark := tester.Image().RGBAAt(24, 100)
		gate.release <- errors.New("deliberate appearance rollback")
		deadline := time.Now().Add(2 * time.Second)
		for tester.Image().RGBAAt(24, 100).R <= dark.R+20 {
			if time.Now().After(deadline) {
				t.Fatal("appearance rollback did not repaint")
			}
			tester.Frame()
			time.Sleep(time.Millisecond)
		}
		tester.Advance(250 * time.Millisecond)
	}

	// A failed pending theme save changes the palette back, replacing the
	// shell while Registry is active. Closing must update the new mount.
	for _, method := range []string{"Escape", "Close button"} {
		holdDark()
		click("Registry")
		wait("Night Flight 101")
		result := visible(ui.RoleButton, "Night Flight 101")
		click("Night Flight 101")
		wait("v1.0.1")
		tester.Advance(250 * time.Millisecond)
		failDark()
		if !tester.Focused(locales.RegistryDetailClose()) {
			t.Fatal("replaced drawer did not focus its Close button")
		}
		if method == "Escape" {
			tester.Key(0, ui.KeyEscape)
		} else {
			click(locales.RegistryDetailClose())
		}
		tester.Advance(250 * time.Millisecond)
		if got := visible(ui.RoleButton, "Night Flight 101"); got.Disabled || !got.Focused || got.Bounds != result.Bounds {
			t.Fatalf("%s did not dismiss the remounted inspector and restore focus: before=%+v after=%+v", method, result.Bounds, got)
		}
	}
	click("Library")
	click("Search mods")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Key(0, ui.KeyBackspace)
	wait("Local Pilot 01")
	scroll(locales.LibraryListLabel(), 384)
	for _, target := range []string{"Select Local Pilot 07", "Select Local Pilot 08"} {
		anchor := visible(ui.RoleCheckBox, target)
		holdDark()
		click("Library")
		if err := tester.Focus("Select Local Pilot 07"); err != nil {
			t.Fatal(err)
		}
		if target != "Select Local Pilot 07" {
			if err := tester.Focus(target); err != nil {
				t.Fatal(err)
			}
		}
		tester.Frame()
		if !tester.Focused(target) {
			t.Fatalf("focus was not on %s before rollback", target)
		}
		failDark()
		if current := visible(ui.RoleCheckBox, target); current.Bounds != anchor.Bounds || current.Checked != anchor.Checked || !current.Focused {
			t.Fatalf("lost Library keyboard focus after rollback: %s before=%+v after=%+v", target, anchor, current)
		}
		tester.Key(0, ui.KeySpace)
		tester.Frame()
		if current := visible(ui.RoleCheckBox, target); current.Checked == anchor.Checked {
			t.Fatalf("keyboard cannot select %s after rollback: %+v", target, current)
		}
		if target == "Select Local Pilot 08" {
			click("Search mods")
			tester.Type("no fixture mod matches this query")
			tester.Advance(350 * time.Millisecond)
			if a, present := tester.AccessByRole(ui.RoleCheckBox, target); present {
				t.Fatalf("Library search did not update the current mount after rollback: %+v", a)
			}
			tester.Key(ui.Cmd, ui.KeyA)
			tester.Key(0, ui.KeyBackspace)
			wait("Local Pilot 01")
			scroll(locales.LibraryListLabel(), 384)
			if a := visible(ui.RoleCheckBox, target); a.Checked == anchor.Checked {
				t.Fatalf("keyboard selection did not persist in rebuilt results: %+v", a)
			}
		}
	}

	holdDark()
	click("Library")
	if err := tester.Focus("Select Local Pilot 07"); err != nil {
		t.Fatal(err)
	}
	click("Registry")
	wait("Night Flight 101")
	click("Night Flight 101")
	wait("v1.0.1")
	tester.Advance(250 * time.Millisecond)
	failDark()
	if !tester.Focused(locales.RegistryDetailClose()) {
		t.Fatal("old Library control stole focus from Registry")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Advance(250 * time.Millisecond)
	click("Library")
	if tester.Focused("Select Local Pilot 07") {
		t.Fatal("return to Library restored a stale checkbox focus")
	}
}

type routeAppearanceGate struct {
	uiapp.Backend
	began   chan config.AppearancePatch
	release chan error
}

func (g *routeAppearanceGate) SaveAppearance(p config.AppearancePatch) (config.AppSettings, error) {
	g.began <- p
	return config.AppSettings{}, <-g.release
}

func (g *routeAppearanceGate) ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	return g.Backend.(interface {
		ForgeSearchForScope(string, uint32, uint32, uint32, string, string, string, string, ...string) (*models.ForgeSearchResponse, bool, error)
	}).ForgeSearchForScope(query, modPage, addonPage, perPage, libraryID, sptVersion, endpoint, token, browseSPT...)
}

func (g *routeAppearanceGate) RefreshForgeSearchForScope(query string, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	return g.Backend.(uiapp.RegistryScopeRefresher).RefreshForgeSearchForScope(query, perPage, libraryID, sptVersion, endpoint, token, browseSPT...)
}

// Exercise the mounted desktop route across a live resize, including a
// nested Match popover. Neither dismissal can commit a staged match.
func verifyRegistryOverlayInteractions(t *testing.T, tester *ui.Tester, registry *screens.RegistryState) {
	t.Helper()
	// The 1300 DIP content cap must not pin the dimmer to the old rail.
	tester.Resize(1640, 680)
	tester.Advance(250 * time.Millisecond)
	for _, toggle := range []string{"Expand navigation", "Collapse navigation"} {
		if err := tester.Click(toggle); err != nil {
			t.Fatal(err)
		}
		tester.Advance(220 * time.Millisecond)
		nav, ok := tester.AccessByRole(ui.RoleNavigation, locales.CommonNavPrimaryNavigation())
		boundary := int(nav.Bounds.X + nav.Bounds.W)
		if !ok || boundary <= 0 || tester.Image().RGBAAt(boundary-4, 480).R <= tester.Image().RGBAAt(boundary+4, 480).R {
			t.Fatalf("%s: scrim did not track navigation edge %+v", toggle, nav)
		}
	}
	for step, width := range []float32{1200, 440, 1200} {
		tester.Resize(width, 680)
		tester.Frame()
		tester.Advance(260 * time.Millisecond)
		panel, ok := tester.AccessByRole(ui.RoleDialog, locales.RegistryA11yDetails())
		w := min(width-48, 460)
		if !ok || panel.Bounds != (ui.Rect{X: width - w, Y: 44, W: w, H: 636}) {
			t.Fatalf("drawer at %g: %+v", width, panel)
		}
		// Clicking blank dialog chrome must not hit the scrim behind it.
		tester.ClickAt(ui.Point{X: panel.Bounds.X + 5, Y: 60})
		trigger := locales.RegistryDetailMatchVersion("1.0.1")
		if err := tester.Click(trigger); err != nil {
			t.Fatal(err)
		}
		if popup, ok := tester.AccessByRole(ui.RoleDialog, trigger); !ok || popup.Bounds.X < 0 || popup.Bounds.X+popup.Bounds.W > width {
			t.Fatalf("Match escaped %g: %+v", width, popup)
		}
		if step == 0 {
			tester.Type("Local Pilot 13")
			tester.Key(0, ui.KeyEnter)
			registry.Refresh()
			tester.Frame()
			if staged, ok := tester.AccessByRole(ui.RoleListItem, "Local Pilot 13"); !ok || !staged.Selected || !tester.Focused(locales.RegistryDetailMatchSearch()) {
				t.Fatalf("unrelated refresh lost staged Match: %+v", staged)
			}
			tester.ClickAt(ui.Point{X: 80, Y: 140})
		} else {
			tester.Key(0, ui.KeyEscape)
		}
		tester.Frame()
		if _, open := tester.AccessByRole(ui.RoleDialog, trigger); open || !tester.Focused(trigger) {
			t.Fatalf("dismissing Match should only return to its trigger at step %d", step)
		}
		if err := tester.Focus(locales.RegistryDetailClose()); err != nil {
			t.Fatal(err)
		}
		tester.Key(ui.Shift, ui.KeyTab)
		for _, n := range tester.AccessAll() {
			if n.Focused && (n.Disabled || strings.HasPrefix(n.Name, "Night Flight")) {
				t.Fatalf("Tab reached covered results: %+v", n)
			}
		}
	}
}
