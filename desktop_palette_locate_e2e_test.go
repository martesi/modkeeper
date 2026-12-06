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
	desktopPaletteLocateRootEnv  = "MODKEEPER_E2E_DESKTOP_PALETTE_ROOT"
	desktopPaletteLocateNonceEnv = "MODKEEPER_E2E_DESKTOP_PALETTE_NONCE"
)

func TestHeadlessProductionDesktopRootPaletteLocatesInstalledMods(t *testing.T) {
	root := os.Getenv(desktopPaletteLocateRootEnv)
	if root == "" {
		runDesktopPaletteLocateJourney(t)
		return
	}
	validateDesktopPaletteLocateSandbox(t, root, os.Getenv(desktopPaletteLocateNonceEnv))
	desktopPaletteLocateJourneyChild(t, root)
}

func runDesktopPaletteLocateJourney(t *testing.T) {
	t.Helper()
	// Keep the fixture root until the bounded child exits. Root initialization
	// starts a goroutine, so this also contains it after a failed assertion.
	root := t.TempDir()
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(proof)
	if err := os.WriteFile(filepath.Join(root, ".desktop-palette-locate-sandbox"), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	testBinary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, testBinary, "-test.run=^TestHeadlessProductionDesktopRootPaletteLocatesInstalledMods$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key == desktopPaletteLocateRootEnv || key == desktopPaletteLocateNonceEnv {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, desktopPaletteLocateRootEnv+"="+root, desktopPaletteLocateNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded desktop palette journey exceeded 60 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production desktop palette child failed: %v\n%s", err, output)
	}
}

func validateDesktopPaletteLocateSandbox(t *testing.T, root, nonce string) {
	t.Helper()
	if !filepath.IsAbs(root) {
		t.Fatalf("desktop palette child root must be absolute, got %q", root)
	}
	marker, err := os.ReadFile(filepath.Join(root, ".desktop-palette-locate-sandbox"))
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("desktop palette child has no parent-owned fixture proof at %q: %v", root, err)
	}
}

func desktopPaletteLocateJourneyChild(t *testing.T, root string) {
	t.Helper()
	desktopTaskStateDir = filepath.Join(root, "task-state")
	bus := uiapp.NewEventBus()
	fixture := testkit.NewFixtureAt(t, filepath.Join(root, "fixture"))
	fixture.InstallArchives(
		fixture.WriteArchive("palette-target-alpha", "entry.dll"),
		fixture.WriteArchive("palette-other-beta", "entry.dll"),
	)
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active Library")
	}
	mods := workspace.ModsByLibraryID[*workspace.ActiveLibraryID]
	if len(mods) != 2 {
		t.Fatalf("fixture installed %d mods, want 2: %+v", len(mods), mods)
	}
	var targetID, otherID string
	for _, mod := range mods {
		switch mod.Name {
		case "palette-target-alpha":
			targetID = mod.ID
		case "palette-other-beta":
			otherID = mod.ID
		}
	}
	if targetID == "" || otherID == "" || targetID == otherID {
		t.Fatalf("fixture mods do not have distinct expected IDs: target=%q other=%q", targetID, otherID)
	}

	uiapp.RegisterRootScreens(desktopRootScreens)
	backend := uiapp.NewDesktopBackend(fixture.App, bus)
	tester := ui.NewTester(RootView(backend, bus), 1200, 800)
	waitForDesktopPaletteLibrary(t, tester, bus)
	if err := tester.Click("List view"); err != nil {
		t.Fatalf("switch fixture Library to list view: %v", err)
	}
	waitForDesktopPaletteRow(t, tester, targetID)
	waitForDesktopPaletteRow(t, tester, otherID)

	// The palette query also filters Library. Readiness above proves both
	// installed rows were present before opening the palette.
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("palette-target-alpha")
	tester.Frame()
	if !tester.HasText("Locate") || !tester.HasText("palette-target-alpha") || tester.HasText("palette-other-beta") {
		t.Fatalf("keyboard palette did not isolate the target mod: %q", tester.Texts())
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	assertDesktopPaletteLocatedRow(t, tester, targetID, otherID, "palette-target-alpha")

	tester.Key(ui.Cmd, ui.KeyK)
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("palette-other-beta")
	tester.Frame()
	if !tester.HasText("Locate") || !tester.HasText("palette-other-beta") || tester.HasText("palette-target-alpha") {
		t.Fatalf("pointer palette did not isolate the other mod: %q", tester.Texts())
	}
	result, visible := tester.AccessByRole(ui.RoleButton, "palette-other-beta")
	if !visible || result.Bounds.W <= 0 || result.Bounds.H <= 0 {
		t.Fatalf("pointer locate result has no accessible button with non-empty hit bounds: %+v", result)
	}
	tester.ClickAt(result.Bounds.X+result.Bounds.W/2, result.Bounds.Y+result.Bounds.H/2)
	tester.Frame()
	assertDesktopPaletteLocatedRow(t, tester, otherID, targetID, "palette-other-beta")
}

func waitForDesktopPaletteLibrary(t *testing.T, tester *ui.Tester, bus *uiapp.EventBus) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if bus.SessionState().Workspace() != nil && tester.HasText("Import archives") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("production desktop root did not initialize Library: %q", tester.Texts())
}

func waitForDesktopPaletteRow(t *testing.T, tester *ui.Tester, modID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if _, visible := tester.Find("mod." + modID); visible {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("installed Library row %q was not visible before opening palette: %q", modID, tester.Texts())
}

func assertDesktopPaletteLocatedRow(t *testing.T, tester *ui.Tester, wantID, otherID, name string) {
	t.Helper()
	if tester.HasText("Library mods") || !tester.HasText(name) {
		t.Fatalf("locate did not close palette and retain the selected Library search: %q", tester.Texts())
	}
	if _, visible := tester.Find("mod." + wantID); !visible {
		t.Fatalf("locate did not expose exact selected row %q: %q", wantID, tester.Texts())
	}
	if _, visible := tester.Find("mod." + otherID); visible {
		t.Fatalf("locate exposed non-selected row %q: %q", otherID, tester.Texts())
	}
	if !tester.Focused("mod." + wantID) {
		t.Fatalf("MyGo focus did not move to selected row %q", wantID)
	}
}
