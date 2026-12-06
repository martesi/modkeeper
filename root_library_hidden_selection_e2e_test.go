//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	hiddenSelectionRootEnv  = "MODKEEPER_E2E_LIBRARY_SELECTION_ROOT"
	hiddenSelectionNonceEnv = "MODKEEPER_E2E_LIBRARY_SELECTION_NONCE"
	hiddenSelectionNameA    = "selection-fixture-alpha"
	hiddenSelectionNameB    = "selection-fixture-beta"
)

func TestHeadlessProductionDesktopLibraryHiddenSelectionSurvivesPaletteAndNavigation(t *testing.T) {
	root := os.Getenv(hiddenSelectionRootEnv)
	if root == "" {
		root = t.TempDir()
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		marker := filepath.Join(root, ".library-selection-sandbox")
		if err := os.WriteFile(marker, []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		sentinel := filepath.Join(root, "parent-sentinel.txt")
		const sentinelBytes = "parent-owned fixture sentinel remains unchanged"
		if err := os.WriteFile(sentinel, []byte(sentinelBytes), 0600); err != nil {
			t.Fatal(err)
		}
		runHiddenSelectionChild(t, root, nonce)
		if contents, err := os.ReadFile(sentinel); err != nil || string(contents) != sentinelBytes {
			t.Fatalf("read-only parent sentinel check = %q, %v", contents, err)
		}
		return
	}
	validateHiddenSelectionSandbox(t, root, os.Getenv(hiddenSelectionNonceEnv))
	hiddenSelectionJourneyChild(t, root)
}

func runHiddenSelectionChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopLibraryHiddenSelectionSurvivesPaletteAndNavigation$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key == hiddenSelectionRootEnv || key == hiddenSelectionNonceEnv || key == "HOME" || key == "USERPROFILE" || key == "XDG_CONFIG_HOME" || key == "XDG_DATA_HOME" || key == "XDG_CACHE_HOME" || key == "TMPDIR" || key == "TMP" || key == "TEMP" {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env,
		"HOME="+filepath.Join(root, "home"), "USERPROFILE="+filepath.Join(root, "home"),
		"XDG_CONFIG_HOME="+filepath.Join(root, "config"), "XDG_DATA_HOME="+filepath.Join(root, "data"),
		"XDG_CACHE_HOME="+filepath.Join(root, "cache"), "TMPDIR="+filepath.Join(root, "tmp"),
		"TMP="+filepath.Join(root, "tmp"), "TEMP="+filepath.Join(root, "tmp"),
		hiddenSelectionRootEnv+"="+root, hiddenSelectionNonceEnv+"="+nonce,
	)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Library-selection child exceeded 60 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production Library-selection child failed: %v\n%s", err, output)
	}
}

func validateHiddenSelectionSandbox(t *testing.T, root, nonce string) {
	t.Helper()
	if !filepath.IsAbs(root) {
		t.Fatalf("Library-selection root must be absolute, got %q", root)
	}
	marker, err := os.ReadFile(filepath.Join(root, ".library-selection-sandbox"))
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("child has no matching parent-owned fixture nonce at %q: %v", root, err)
	}
}

func hiddenSelectionJourneyChild(t *testing.T, root string) {
	t.Helper()
	desktopTaskStateDir = filepath.Join(root, "task-state")
	fixtureRoot := filepath.Join(root, "fixture")
	if err := requireHiddenSelectionPathWithin(root, fixtureRoot); err != nil {
		t.Fatalf("fixture root is outside parent-owned sandbox before setup: %v", err)
	}
	// testenv.NewAt constructs game, library, staging, and executable paths only
	// below its supplied root; NewEmptyFixtureAt writes an empty config before
	// its one app Start and does not register a library.
	fixture := testkit.NewEmptyFixtureAt(t, fixtureRoot)
	libraryRoot := filepath.Join(fixtureRoot, "library")
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 || len(workspace.ModsByLibraryID) != 0 {
		t.Fatalf("single child backend started with registered/active fixture state: %+v", workspace)
	}
	for label, path := range map[string]string{
		"fixture root": fixture.Env.Root, "game root": fixture.Env.GameRoot,
		"deployment root": fixture.Env.LibraryRoot, "library root": libraryRoot, "mods root": fixture.Env.ModsDir,
		"staging root": fixture.Env.StagingDir, "server destination": fixture.Env.ServerMods,
		"config": fixture.ConfigPath,
	} {
		if err := requireHiddenSelectionPathWithin(fixtureRoot, path); err != nil {
			t.Fatalf("unsafe %s before setup: %v", label, err)
		}
	}
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatalf("create disposable child-owned library: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 {
		t.Fatalf("created fixture workspace = %+v; want one active library", workspace)
	}
	fixture.InstallArchives(
		fixture.WriteArchive(hiddenSelectionNameA, "payload.txt"),
		fixture.WriteArchive(hiddenSelectionNameB, "payload.txt"),
	)
	workspace = fixture.Workspace()
	libraryID := *workspace.ActiveLibraryID
	mods := workspace.ModsByLibraryID[libraryID]
	if len(mods) != 2 {
		t.Fatalf("fixture installed %d mods, want exactly two: %+v", len(mods), mods)
	}
	ids := make(map[string]string, len(mods))
	for _, mod := range mods {
		if (mod.Name != hiddenSelectionNameA && mod.Name != hiddenSelectionNameB) || mod.ID == "" || ids[mod.Name] != "" {
			t.Fatalf("unexpected fixture mod identity: %+v", mod)
		}
		ids[mod.Name] = mod.ID
	}
	idA, idB := ids[hiddenSelectionNameA], ids[hiddenSelectionNameB]
	if idA == "" || idB == "" || idA == idB {
		t.Fatalf("fixture mod IDs are not distinct: %+v", ids)
	}
	if err := requireHiddenSelectionPathWithin(fixtureRoot, filepath.Join(libraryRoot, "manifest.toml")); err != nil {
		t.Fatalf("library manifest is outside fixture: %v", err)
	}
	for label, path := range map[string]string{
		"mods root": fixture.Env.ModsDir, "game root": fixture.Env.GameRoot,
		"server destination": fixture.Env.ServerMods,
	} {
		if err := requireHiddenSelectionPathWithin(fixtureRoot, path); err != nil {
			t.Fatalf("unsafe %s before UI journey: %v", label, err)
		}
	}

	bus := uiapp.NewEventBus()
	uiapp.RegisterRootScreens(desktopRootScreens)
	tester := ui.NewTester(RootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForDesktopPaletteLibrary(t, tester, bus)
	if err := tester.Click("Select all visible"); err != nil {
		t.Fatalf("select all fixture mods: %v", err)
	}
	assertHiddenSelectionRows(t, tester, idA, idB)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type(hiddenSelectionNameA)
	tester.Key(0, ui.KeyEscape)
	waitForHiddenSelectionFilter(t, tester, idA, idB)
	assertVisibleSelection(t, tester, idA, hiddenSelectionNameA)
	assertHiddenSelectionWarning(t, tester, true)

	if err := tester.Click("Settings"); err != nil {
		t.Fatalf("navigate to Settings with hidden selection: %v", err)
	}
	if !waitForDesktopRootText(t, tester, "Enable mods after installation") {
		t.Fatalf("Settings did not render: %q", tester.Texts())
	}
	if err := tester.Click("Library"); err != nil {
		t.Fatalf("return to Library: %v", err)
	}
	waitForHiddenSelectionFilter(t, tester, idA, idB)
	assertVisibleSelection(t, tester, idA, hiddenSelectionNameA)
	assertHiddenSelectionWarning(t, tester, true)
	clearDesktopPaletteLibrarySearch(t, tester)
	waitForHiddenSelectionFilterCleared(t, tester, idA, idB)
	assertHiddenSelectionRows(t, tester, idA, idB)
	assertHiddenSelectionWarning(t, tester, false)
	if installedTaskCenter.ActiveCount() != 0 {
		t.Fatalf("read-only selection journey unexpectedly admitted tasks: %d", installedTaskCenter.ActiveCount())
	}
}

func requireHiddenSelectionPathWithin(root, path string) error {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	pathAbs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(rootAbs, pathAbs)
	if err != nil || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path %q escapes owned root %q", path, root)
	}
	for current := pathAbs; ; current = filepath.Dir(current) {
		info, statErr := os.Lstat(current)
		if statErr == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("path component %q is a symlink", current)
		}
		if statErr != nil && !os.IsNotExist(statErr) {
			return statErr
		}
		if current == rootAbs || filepath.Dir(current) == current {
			break
		}
	}
	return nil
}

func assertHiddenSelectionRows(t *testing.T, tester *ui.Tester, idA, idB string) {
	t.Helper()
	for _, want := range []struct{ id, name string }{{idA, hiddenSelectionNameA}, {idB, hiddenSelectionNameB}} {
		control, found := tester.AccessByRole(ui.RoleCheckbox, "Select "+want.name)
		if !found || !control.Checked {
			t.Fatalf("selection for exact mod ID %q (%s) = %+v, found=%t; want checked; UI=%q", want.id, want.name, control, found, tester.Texts())
		}
	}
}

func assertVisibleSelection(t *testing.T, tester *ui.Tester, id, name string) {
	t.Helper()
	if _, visible := tester.Find("mod." + id); !visible {
		t.Fatalf("selected mod ID %q is not visible: %q", id, tester.Texts())
	}
	control, found := tester.AccessByRole(ui.RoleCheckbox, "Select "+name)
	if !found || !control.Checked {
		t.Fatalf("visible selection for exact mod ID %q (%s) = %+v, found=%t; want checked", id, name, control, found)
	}
}

func assertHiddenSelectionWarning(t *testing.T, tester *ui.Tester, visible bool) {
	t.Helper()
	const warning = "1 hidden selections remain included in bulk actions"
	if tester.HasText(warning) != visible {
		t.Fatalf("hidden-selection warning visibility=%t, want %t; UI=%q", tester.HasText(warning), visible, tester.Texts())
	}
}

func waitForHiddenSelectionFilter(t *testing.T, tester *ui.Tester, visibleID, hiddenID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, visible := tester.Find("mod." + visibleID)
		_, hidden := tester.Find("mod." + hiddenID)
		if visible && !hidden {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("palette filter did not retain only exact ID %q; UI=%q", visibleID, tester.Texts())
}

func waitForHiddenSelectionFilterCleared(t *testing.T, tester *ui.Tester, idA, idB string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		_, visibleA := tester.Find("mod." + idA)
		_, visibleB := tester.Find("mod." + idB)
		if visibleA && visibleB {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("clearing palette filter did not show both fixture IDs: %q", tester.Texts())
}

func clearDesktopPaletteLibrarySearch(t *testing.T, tester *ui.Tester) {
	t.Helper()
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Key(0, ui.KeyBackspace)
	tester.Key(0, ui.KeyEscape)
}
