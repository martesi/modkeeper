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
	librarySortRootEnv  = "MODKEEPER_E2E_LIBRARY_SORT_ROOT"
	librarySortNonceEnv = "MODKEEPER_E2E_LIBRARY_SORT_NONCE"
	librarySortSentinel = "parent-owned Library natural-sort sentinel"
	modSortTwo          = "sort-mod-2"
	modSortTen          = "sort-mod-10"
	modSortOther        = "sort-other-1"
)

func TestHeadlessProductionDesktopLibraryNaturalSortAndRouteRetention(t *testing.T) {
	root := os.Getenv(librarySortRootEnv)
	if root == "" {
		root = t.TempDir()
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".library-sort-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		sentinelPath := filepath.Join(root, "parent-sentinel.txt")
		if err := os.WriteFile(sentinelPath, []byte(librarySortSentinel), 0600); err != nil {
			t.Fatal(err)
		}
		defer func() {
			info, statErr := os.Lstat(sentinelPath)
			contents, readErr := os.ReadFile(sentinelPath)
			if statErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || readErr != nil || string(contents) != librarySortSentinel {
				t.Errorf("parent sentinel after bounded Library sort child exit = mode %v, bytes %q, stat %v, read %v; want unchanged regular-file bytes", info, contents, statErr, readErr)
			}
		}()
		runLibrarySortRouteChild(t, root, nonce)
		return
	}
	if !filepath.IsAbs(root) {
		t.Fatalf("Library sort child root must be absolute, got %q", root)
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("Library sort child root must be a real directory at %q: %v", root, err)
	}
	markerPath := filepath.Join(root, ".library-sort-sandbox")
	markerInfo, err := os.Lstat(markerPath)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("Library sort nonce marker must be a regular file at %q: %v", markerPath, err)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || os.Getenv(librarySortNonceEnv) == "" || string(marker) != os.Getenv(librarySortNonceEnv) {
		t.Fatalf("Library sort child has no matching parent-owned nonce at %q: %v", root, err)
	}
	librarySortRouteJourneyChild(t, root)
}

func runLibrarySortRouteChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopLibraryNaturalSortAndRouteRetention$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case librarySortRootEnv, librarySortNonceEnv, "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMPDIR", "TMP", "TEMP":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env,
		"HOME="+filepath.Join(root, "home"), "USERPROFILE="+filepath.Join(root, "home"),
		"XDG_CONFIG_HOME="+filepath.Join(root, "config"), "XDG_DATA_HOME="+filepath.Join(root, "data"),
		"XDG_CACHE_HOME="+filepath.Join(root, "cache"), "TMPDIR="+filepath.Join(root, "tmp"),
		"TMP="+filepath.Join(root, "tmp"), "TEMP="+filepath.Join(root, "tmp"),
		librarySortRootEnv+"="+root, librarySortNonceEnv+"="+nonce,
	)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Library sort child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root Library sort child failed: %v\n%s", err, output)
	}
}

func librarySortRouteJourneyChild(t *testing.T, root string) {
	t.Helper()
	// The parent-created t.TempDir tree is private to this test. The parent
	// sentinel is outside fixtureRoot, and no concurrent untrusted writer can
	// replace validated fixture components while the bounded child uses them.
	desktopTaskStateDir = filepath.Join(root, "task-state")
	fixtureRoot := filepath.Join(root, "fixture")
	if err := preflightHiddenSelectionFixture(root, fixtureRoot); err != nil {
		t.Fatalf("fresh fixture path/symlink preflight before setup: %v", err)
	}
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"), filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"), filepath.Join(gameRoot, "BepInEx", "plugins"), libraryRoot, filepath.Join(fixtureRoot, "config", "config.toml")); err != nil {
		t.Fatalf("predicted app/library install and recovery paths before backend writes: %v", err)
	}
	for label, path := range map[string]string{
		"task state": filepath.Join(root, "task-state"),
		"home":       filepath.Join(root, "home"), "config home": filepath.Join(root, "config"),
		"data home": filepath.Join(root, "data"), "cache home": filepath.Join(root, "cache"), "temporary directory": filepath.Join(root, "tmp"),
	} {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			t.Fatalf("%s isolation path preflight: %v", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			t.Fatalf("%s isolation path must be fresh: %v", label, err)
		}
	}
	fixture := testkit.NewEmptyFixtureAt(t, fixtureRoot)
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 || len(workspace.ModsByLibraryID) != 0 {
		t.Fatalf("fresh backend workspace = %+v; want no registered or active library", workspace)
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual app/library install and recovery paths after empty backend startup: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(libraryRoot); err != nil {
		t.Fatalf("actual library root must be fresh before CreateLibrary: %v", err)
	}
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatalf("create disposable child-owned library: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 || len(workspace.ModsByLibraryID[*workspace.ActiveLibraryID]) != 0 {
		t.Fatalf("fixture workspace after CreateLibrary = %+v; want one empty active library", workspace)
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual app/library install and recovery paths after CreateLibrary: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	archives := []string{
		fixture.WriteArchive(modSortTwo, "payload.txt"),
		fixture.WriteArchive(modSortTen, "payload.txt"),
		fixture.WriteArchive(modSortOther, "payload.txt"),
	}
	archivePaths := map[string]string{}
	for _, name := range []string{modSortTwo, modSortTen, modSortOther} {
		archivePaths["archive "+name] = filepath.Join(fixtureRoot, name+".zip")
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, archivePaths); err != nil {
		t.Fatalf("fixture archives must remain inside the owned root: %v", err)
	}
	fixture.InstallArchives(archives...)
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library after archive installs")
	}
	mods := workspace.ModsByLibraryID[*workspace.ActiveLibraryID]
	if len(mods) != 3 {
		t.Fatalf("fixture installed %d mods, want exactly three: %+v", len(mods), mods)
	}
	ids := make(map[string]string, len(mods))
	for _, mod := range mods {
		if mod.ID == "" || (mod.Name != modSortTwo && mod.Name != modSortTen && mod.Name != modSortOther) || ids[mod.Name] != "" {
			t.Fatalf("unexpected fixture mod identity: %+v", mod)
		}
		ids[mod.Name] = mod.ID
	}
	for _, name := range []string{modSortTwo, modSortTen, modSortOther} {
		if ids[name] == "" {
			t.Fatalf("fixture mod %q is missing: %+v", name, ids)
		}
	}
	if ids[modSortTwo] == ids[modSortTen] || ids[modSortTwo] == ids[modSortOther] || ids[modSortTen] == ids[modSortOther] {
		t.Fatalf("fixture mods do not have distinct IDs: %+v", ids)
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual install and recovery paths after fixture installs: %v", err)
	}

	bus := uiapp.NewEventBus()
	uiapp.RegisterRootScreens(desktopRootScreens)
	tester := ui.NewTester(RootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	responsiveMods := make([]libraryResponsiveMod, 0, len(mods))
	for _, mod := range mods {
		responsiveMods = append(responsiveMods, libraryResponsiveMod{ID: mod.ID, Name: mod.Name, Type: string(mod.Type)})
	}
	for _, size := range []struct{ width, height int }{{350, 800}, {1664, 1105}} {
		tester.Resize(float32(size.width), float32(size.height))
		selectedBeforeClick := "List view"
		if size.width == 350 {
			selectedBeforeClick = "Grid view"
		}
		assertLibraryResponsiveToolbarSettled(t, tester, size.width, size.height, selectedBeforeClick)
		if err := tester.Click("List view"); err != nil {
			t.Fatalf("select production Library List view at %dx%d: %v; UI=%q", size.width, size.height, err, tester.Texts())
		}
		assertLibraryResponsiveListSettled(t, tester, size.width, size.height, responsiveMods)
		// Leave the pointer on List view while using Sort. A hover tip on
		// the neighboring control must not consume the first Escape.
		if err := tester.Focus("Select all visible"); err != nil {
			t.Fatal(err)
		}
		tester.Key(0, ui.KeyTab)
		if !tester.Focused("Sort") {
			t.Fatal("Tab did not reach Sort")
		}
		tester.Key(0, ui.KeyEnter)
		if !tester.Focused("Name (A–Z)") {
			t.Fatal("Enter did not focus the first sort option")
		}
		tester.Key(0, ui.KeyDown)
		tester.Advance(time.Second)
		if !tester.Focused("Status") {
			t.Fatal("Down did not focus Status")
		}
		tester.Key(0, ui.KeyEscape)
		if sort, ok := tester.AccessByRole(ui.RoleMenuButton, "Sort"); !ok || sort.Expanded || !sort.Focused {
			t.Fatalf("Escape did not close and return to Sort: %+v", sort)
		}
		for _, direction := range []string{"Name (Z–A)", "Name (A–Z)"} {
			tester.Key(0, ui.KeyEnter)
			tester.Key(0, ui.KeySpace)
			tester.Frame()
			if !tester.Focused("Sort") {
				t.Fatal("Sort lost focus when the list updated")
			}
			tester.Key(0, ui.KeyEnter)
			if option, ok := tester.AccessByRole(ui.RoleMenuItemRadio, direction); !ok || !option.Checked || !option.Focused {
				t.Fatalf("expected focused, checked %q: %+v", direction, option)
			}
			tester.Key(0, ui.KeyEscape)
		}
	}
	tester.Resize(float32(1200), float32(800))
	assertLibraryResponsiveListSettled(t, tester, 1200, 800, responsiveMods)
	assertLibraryNaturalSortSelected(t, tester, "Name (A–Z)")
	assertLibrarySortRows(t, tester, []librarySortExpectedRow{{ids[modSortTwo], modSortTwo}, {ids[modSortTen], modSortTen}, {ids[modSortOther], modSortOther}})

	selectLibraryNaturalSort(t, tester, "Name (A–Z)", "Name (Z–A)")
	assertLibrarySortRows(t, tester, []librarySortExpectedRow{{ids[modSortOther], modSortOther}, {ids[modSortTen], modSortTen}, {ids[modSortTwo], modSortTwo}})
	if err := tester.Click("Search mods"); err != nil {
		t.Fatal(err)
	}
	tester.Type("sort-mod")
	waitForLibrarySortRows(t, tester, []librarySortExpectedRow{{ids[modSortTen], modSortTen}, {ids[modSortTwo], modSortTwo}})

	if err := tester.Click("Settings"); err != nil {
		t.Fatalf("navigate away from filtered Library to Settings: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, "Enable mods after installation") {
		t.Fatalf("Settings did not render: UI=%q", tester.Texts())
	}
	if err := tester.Click("Library"); err != nil {
		t.Fatalf("return to filtered Library: %v; UI=%q", err, tester.Texts())
	}
	waitForLibrarySortRows(t, tester, []librarySortExpectedRow{{ids[modSortTen], modSortTen}, {ids[modSortTwo], modSortTwo}})
	assertLibraryNaturalSortSelected(t, tester, "Name (Z–A)")

	clearDesktopLibrarySearch(t, tester)
	waitForLibrarySortRows(t, tester, []librarySortExpectedRow{{ids[modSortOther], modSortOther}, {ids[modSortTen], modSortTen}, {ids[modSortTwo], modSortTwo}})
	assertLibraryNaturalSortSelected(t, tester, "Name (Z–A)")
}

type librarySortExpectedRow struct {
	ID   string
	Name string
}

func selectLibraryNaturalSort(t *testing.T, tester *ui.Tester, option, expected string) {
	t.Helper()
	if _, ok := tester.AccessByRole(ui.RoleMenuButton, "Sort"); !ok {
		t.Fatalf("accessible Library sort control is missing: UI=%q nodes=%+v", tester.Texts(), tester.AccessAll())
	}
	if err := tester.Click("Sort"); err != nil {
		t.Fatalf("open accessible Library sort control: %v; UI=%q", err, tester.Texts())
	}
	if _, ok := tester.AccessByRole(ui.RoleMenuItemRadio, option); !ok {
		t.Fatalf("sort option %q is not exposed as a menu radio item: UI=%q nodes=%+v", option, tester.Texts(), tester.AccessAll())
	}
	if err := tester.Click(option); err != nil {
		t.Fatalf("select Library sort option %q: %v; UI=%q", option, err, tester.Texts())
	}
	if err := tester.Click("Sort"); err != nil {
		t.Fatalf("reopen Library sort control to verify selection: %v; UI=%q", err, tester.Texts())
	}
	selected, ok := tester.AccessByRole(ui.RoleMenuItemRadio, expected)
	if !ok || !selected.Checked {
		t.Fatalf("Library sort option %q is not selected: found=%t option=%+v", expected, ok, selected)
	}
	if err := tester.Click("Sort"); err != nil {
		t.Fatalf("close Library sort control after selection check: %v; UI=%q", err, tester.Texts())
	}
}

func assertLibraryNaturalSortSelected(t *testing.T, tester *ui.Tester, option string) {
	t.Helper()
	if err := tester.Click("Sort"); err != nil {
		t.Fatalf("open Library sort control to verify retained option: %v; UI=%q", err, tester.Texts())
	}
	selected, ok := tester.AccessByRole(ui.RoleMenuItemRadio, option)
	if !ok || !selected.Checked {
		t.Fatalf("Library sort option %q was not retained: found=%t option=%+v; nodes=%+v", option, ok, selected, tester.AccessAll())
	}
	if err := tester.Click("Sort"); err != nil {
		t.Fatalf("close Library sort control: %v; UI=%q", err, tester.Texts())
	}
}

func waitForLibrarySortRows(t *testing.T, tester *ui.Tester, expected []librarySortExpectedRow) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		tester.Frame()
		lastErr = validateLibrarySortRows(tester.AccessAll(), expected, ui.Rect{X: 0, Y: 0, W: 1200, H: 800})
		if lastErr == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("Library rows did not settle into expected exact order %v: %v; UI=%q nodes=%+v", expected, lastErr, tester.Texts(), tester.AccessAll())
}

func assertLibrarySortRows(t *testing.T, tester *ui.Tester, expected []librarySortExpectedRow) {
	t.Helper()
	if err := validateLibrarySortRows(tester.AccessAll(), expected, ui.Rect{X: 0, Y: 0, W: 1200, H: 800}); err != nil {
		t.Fatalf("Library rows do not have expected exact order %v: %v; UI=%q nodes=%+v", expected, err, tester.Texts(), tester.AccessAll())
	}
}

func validateLibrarySortRows(nodes []ui.AccessInfo, expected []librarySortExpectedRow, viewport ui.Rect) error {
	list, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleScroll, "Mod list")
	if err != nil {
		return err
	}
	if !settingsInstallAccessRectInside(list, list.Bounds, viewport) {
		return fmt.Errorf("Mod list is not visible within the test viewport: list=%+v viewport=%+v", list, viewport)
	}
	want := make(map[string]librarySortExpectedRow, len(expected))
	seenIDs := make(map[string]bool, len(expected))
	for _, row := range expected {
		key := "Mod row: " + row.Name
		if _, duplicate := want[key]; duplicate || seenIDs[row.ID] {
			return fmt.Errorf("duplicate expected fixture name %q or ID %q", row.Name, row.ID)
		}
		want[key] = row
		seenIDs[row.ID] = true
	}
	found := make(map[string]ui.AccessInfo, len(expected))
	for _, node := range nodes {
		if !strings.HasPrefix(node.Name, "Mod row: ") {
			continue
		}
		if _, ok := want[node.Name]; !ok {
			return fmt.Errorf("unexpected named Library row %q: %+v", node.Name, node)
		}
		if _, duplicate := found[node.Name]; duplicate {
			return fmt.Errorf("duplicate named Library row %q", node.Name)
		}
		if !settingsInstallAccessRectInside(node, node.Bounds, list.Bounds) || !settingsInstallAccessRectInside(node, node.Bounds, viewport) {
			return fmt.Errorf("named row %q is not positively visible inside Mod list and viewport: row=%+v list=%+v viewport=%+v", node.Name, node, list.Bounds, viewport)
		}
		name, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleText, want[node.Name].Name)
		if err != nil {
			return fmt.Errorf("row %q name association: %w", node.Name, err)
		}
		if !settingsInstallAccessRectInside(name, name.Bounds, node.Bounds) {
			return fmt.Errorf("fixture name %q is not positively visible inside its named row %q: name=%+v row=%+v", want[node.Name].Name, node.Name, name, node)
		}
		found[node.Name] = node
	}
	if len(found) != len(expected) {
		return fmt.Errorf("visible named Library rows=%d, want exactly %d; found=%v expected=%v", len(found), len(expected), keysLibrarySortRows(found), expected)
	}
	for i, row := range expected {
		name := "Mod row: " + row.Name
		access, ok := found[name]
		if !ok {
			return fmt.Errorf("missing exact named row %q for mod %q", name, row.Name)
		}
		if i > 0 {
			previous := found["Mod row: "+expected[i-1].Name]
			if access.Bounds.Y <= previous.Bounds.Y {
				return fmt.Errorf("row order is not strictly top-to-bottom: %q y=%g before %q y=%g", previous.Name, previous.Bounds.Y, access.Name, access.Bounds.Y)
			}
		}
	}
	return nil
}

func keysLibrarySortRows(rows map[string]ui.AccessInfo) []string {
	keys := make([]string, 0, len(rows))
	for key := range rows {
		keys = append(keys, key)
	}
	return keys
}
