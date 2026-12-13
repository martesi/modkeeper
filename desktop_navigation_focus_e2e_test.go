//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	desktopNavigationRootEnv  = "MODKEEPER_E2E_DESKTOP_NAV_ROOT"
	desktopNavigationNonceEnv = "MODKEEPER_E2E_DESKTOP_NAV_NONCE"
)

func TestHeadlessProductionDesktopRootNavigationToggleKeepsFocusAcrossResize(t *testing.T) {
	root := os.Getenv(desktopNavigationRootEnv)
	if root == "" {
		runDesktopNavigationJourney(t)
		return
	}
	validateDesktopNavigationSandbox(t, root, os.Getenv(desktopNavigationNonceEnv))
	desktopNavigationJourneyChild(t, root)
}

func runDesktopNavigationJourney(t *testing.T) {
	t.Helper()
	// Keep the fixture root until the bounded child exits. Root initialization
	// starts a goroutine, so this contains it even when an assertion fails.
	root := t.TempDir()
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(proof)
	if err := os.WriteFile(filepath.Join(root, ".desktop-navigation-sandbox"), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	testBinary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, testBinary, "-test.run=^TestHeadlessProductionDesktopRootNavigationToggleKeepsFocusAcrossResize$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key == desktopNavigationRootEnv || key == desktopNavigationNonceEnv {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, desktopNavigationRootEnv+"="+root, desktopNavigationNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded desktop navigation journey exceeded 60 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production desktop navigation child failed: %v\n%s", err, output)
	}
}

func validateDesktopNavigationSandbox(t *testing.T, root, nonce string) {
	t.Helper()
	if !filepath.IsAbs(root) {
		t.Fatalf("desktop navigation child root must be absolute, got %q", root)
	}
	marker, err := os.ReadFile(filepath.Join(root, ".desktop-navigation-sandbox"))
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("desktop navigation child has no parent-owned fixture proof at %q: %v", root, err)
	}
}

func desktopNavigationJourneyChild(t *testing.T, root string) {
	t.Helper()
	bus := uiapp.NewEventBus()
	var appBackend uiapp.Backend
	desktopTaskStateDir = filepath.Join(root, "task-state")
	testkit.NewFixtureAtWithAppSetup(t, filepath.Join(root, "fixture"), func(fixture *testkit.Fixture) func() {
		appBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return nil
	})
	uiapp.RegisterRootScreens(desktopRootScreens)
	tester := ui.NewTester(RootView(appBackend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)

	assertToggle := func(name string, wantEnabled, wantFocused bool) ui.AccessInfo {
		t.Helper()
		button, found := tester.AccessByRole(ui.RoleButton, name)
		if !found {
			t.Fatalf("navigation toggle missing from accessibility tree: role=button name=%q; tree=%+v", name, tester.AccessAll())
		}
		if enabled := !button.Disabled; enabled != wantEnabled {
			t.Fatalf("navigation toggle enabled=%v, want %v: %+v", enabled, wantEnabled, button)
		}
		if button.Focused != wantFocused {
			t.Fatalf("navigation toggle focused=%v, want %v: %+v", button.Focused, wantFocused, button)
		}
		if button.Bounds.W <= 0 || button.Bounds.H <= 0 {
			t.Fatalf("navigation toggle has unsettled or empty bounds: %+v", button.Bounds)
		}
		return button
	}
	assertRail := func(wantWidth float32) {
		t.Helper()
		rail, found := tester.AccessByRole(ui.RoleNavigation, "Main navigation")
		if !found || rail.Bounds.W != wantWidth || rail.Bounds.H <= 0 {
			t.Fatalf("navigation rail bounds = %+v (found=%v), want width %g with settled height", rail.Bounds, found, wantWidth)
		}
	}

	assertToggle("Expand navigation", true, false)
	if err := tester.Click("Expand navigation"); err != nil {
		t.Fatal(err)
	}
	initial := assertToggle("Collapse navigation", true, true)
	if initial.Role != ui.RoleButton || initial.Name != "Collapse navigation" {
		t.Fatalf("initial toggle accessibility = %+v", initial)
	}
	if err := tester.Click("Collapse navigation"); err != nil {
		t.Fatalf("pointer click collapse navigation: %v", err)
	}
	assertToggle("Expand navigation", true, true)
	tester.Advance(160 * time.Millisecond)
	assertRail(48)
	assertToggle("Expand navigation", true, true)

	tester.Resize(float32(350), float32(800))
	tester.Frame()
	assertRail(48)
	assertToggle("Expand navigation", false, true)
	tester.Resize(float32(1200), float32(800))
	tester.Frame()
	assertRail(48)
	assertToggle("Expand navigation", true, true)

	// Send Enter to the focused control without locating or refocusing it.
	tester.Key(0, ui.KeyEnter)
	assertToggle("Collapse navigation", true, true)
	tester.Advance(160 * time.Millisecond)
	assertRail(184)
	assertToggle("Collapse navigation", true, true)
}
