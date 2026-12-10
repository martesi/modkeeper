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

func TestHeadlessProductionDesktopLibraryHiddenSelectionSurvivesSearchAndNavigation(t *testing.T) {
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
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopLibraryHiddenSelectionSurvivesSearchAndNavigation$", "-test.count=1")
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
	if err := preflightHiddenSelectionFixture(root, fixtureRoot); err != nil {
		t.Fatalf("fixture preflight before setup: %v", err)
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
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("fixture roots after empty child start: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(libraryRoot); err != nil {
		t.Fatalf("library root must be fresh before CreateLibrary: %v", err)
	}
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatalf("create disposable child-owned library: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 {
		t.Fatalf("created fixture workspace = %+v; want one active library", workspace)
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("fixture roots after CreateLibrary: %v", err)
	}
	// The parent-created t.TempDir is private to this test; no concurrent
	// untrusted writer can replace validated components between these checks.
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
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
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("fixture roots after archive install: %v", err)
	}

	bus := uiapp.NewEventBus()
	uiapp.RegisterRootScreens(desktopRootScreens)
	tester := ui.NewTester(RootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	if err := tester.Click("Select all visible"); err != nil {
		t.Fatalf("select all fixture mods: %v", err)
	}
	assertAllHiddenSelectionCardsSelected(t, tester, idA, hiddenSelectionNameA, idB, hiddenSelectionNameB)
	if err := tester.Click("Search mods"); err != nil {
		t.Fatal(err)
	}
	tester.Type(hiddenSelectionNameA)
	waitForHiddenSelectionFilter(t, tester, idA, hiddenSelectionNameA, idB, hiddenSelectionNameB)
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
	waitForHiddenSelectionFilter(t, tester, idA, hiddenSelectionNameA, idB, hiddenSelectionNameB)
	assertHiddenSelectionWarning(t, tester, true)
	clearDesktopLibrarySearch(t, tester)
	waitForHiddenSelectionFilterCleared(t, tester, idA, hiddenSelectionNameA, idB, hiddenSelectionNameB)
	assertHiddenSelectionWarning(t, tester, false)
	session := bus.SessionState()
	if session == nil {
		t.Fatal("production root did not retain its session state")
	}
	if attempts := session.TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("read-only selection journey unexpectedly admitted backend tasks: %+v", attempts)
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

func preflightHiddenSelectionFixture(parentRoot, fixtureRoot string) error {
	if err := validateHiddenSelectionPaths(parentRoot, hiddenSelectionOwnedPaths(fixtureRoot)); err != nil {
		return err
	}
	return requireFreshHiddenSelectionRoot(fixtureRoot)
}

func requireFreshHiddenSelectionRoot(path string) error {
	_, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("expected a fresh, absent fixture root at %q", path)
}

func hiddenSelectionOwnedPaths(root string) map[string]string {
	game := filepath.Join(root, "game")
	deploymentRoot := filepath.Join(game, ".mod_keeper")
	library := filepath.Join(root, "library")
	return map[string]string{
		"fixture root":       root,
		"game root":          game,
		"deployment root":    deploymentRoot,
		"deployment mods":    filepath.Join(deploymentRoot, "mods"),
		"deployment staging": filepath.Join(deploymentRoot, "staging"),
		"deployment backups": filepath.Join(deploymentRoot, "backups"),
		"server destination": filepath.Join(game, "SPT", "user", "mods"),
		"client destination": filepath.Join(game, "BepInEx", "plugins"),
		"game config":        filepath.Join(game, "BepInEx", "config"),
		"server executable":  filepath.Join(game, "SPT", "SPT.Server.exe"),
		"server registry":    filepath.Join(game, "SPT", "user", "sptRegistry", "registry.json"),
		"client executable":  filepath.Join(game, "EscapeFromTarkov.exe"),
		"application config": filepath.Join(root, "config", "config.toml"),
		"library root":       library,
		"library mods":       filepath.Join(library, "mods"),
		"library staging":    filepath.Join(library, "staging"),
		"library backups":    filepath.Join(library, "backups"),
		"library manifest":   filepath.Join(library, "manifest.toml"),
		"library cache":      filepath.Join(library, "cache.toml"),
		"deployment state":   filepath.Join(library, "deployment-v2.toml"),
		"sync intent":        filepath.Join(library, "sync-intent.toml"),
		"archive alpha":      filepath.Join(root, hiddenSelectionNameA+".zip"),
		"archive beta":       filepath.Join(root, hiddenSelectionNameB+".zip"),
	}
}

func validateHiddenSelectionInstallPaths(root string, game, deploymentRoot, deploymentMods, deploymentStaging, serverDestination, clientDestination, libraryRoot, configPath string) error {
	paths := map[string]string{
		"game root":          game,
		"deployment root":    deploymentRoot,
		"deployment mods":    deploymentMods,
		"deployment staging": deploymentStaging,
		"deployment backups": filepath.Join(deploymentRoot, "backups"),
		"server destination": serverDestination,
		"client destination": clientDestination,
		"library root":       libraryRoot,
		"library mods":       filepath.Join(libraryRoot, "mods"),
		"library staging":    filepath.Join(libraryRoot, "staging"),
		"library backups":    filepath.Join(libraryRoot, "backups"),
		"library manifest":   filepath.Join(libraryRoot, "manifest.toml"),
		"library cache":      filepath.Join(libraryRoot, "cache.toml"),
		"deployment state":   filepath.Join(libraryRoot, "deployment-v2.toml"),
		"sync intent":        filepath.Join(libraryRoot, "sync-intent.toml"),
		"archive alpha":      filepath.Join(root, hiddenSelectionNameA+".zip"),
		"archive beta":       filepath.Join(root, hiddenSelectionNameB+".zip"),
		"config":             configPath,
	}
	return validateHiddenSelectionPaths(root, paths)
}

func validateHiddenSelectionPaths(root string, paths map[string]string) error {
	for label, path := range paths {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
	}
	return nil
}

func assertEmptyHiddenSelectionRecoveryRoots(t *testing.T, libraryRoot string) {
	t.Helper()
	for _, directory := range []string{"staging", "backups"} {
		entries, err := os.ReadDir(filepath.Join(libraryRoot, directory))
		if err != nil || len(entries) != 0 {
			t.Fatalf("fresh library %s recovery directory entries=%v err=%v; want empty", directory, entries, err)
		}
	}
	for _, file := range []string{"deployment-v2.toml", "sync-intent.toml"} {
		if _, err := os.Lstat(filepath.Join(libraryRoot, file)); !os.IsNotExist(err) {
			t.Fatalf("fresh library recovery file %s exists or is unreadable: %v", file, err)
		}
	}
}

func assertAllHiddenSelectionCardsSelected(t *testing.T, tester *ui.Tester, idA, nameA, idB, nameB string) {
	t.Helper()
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	nodes := tester.AccessAll()
	for _, want := range []struct{ id, name string }{{idA, nameA}, {idB, nameB}} {
		if err := validateHiddenSelectionCardAccess(nodes, want.id, want.name, true, viewport); err != nil {
			t.Fatalf("selected grid card for ID %q and name %q is not valid visible evidence: %v; nodes=%+v", want.id, want.name, err, nodes)
		}
	}
}

func validateHiddenSelectionCardAccess(nodes []ui.AccessInfo, id, name string, expectedChecked bool, viewport ui.Rect) error {
	list, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleScroll, "Mod list")
	if err != nil {
		return err
	}
	card, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleGroup, "Mod details: "+name)
	if err != nil {
		return err
	}
	checkbox, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleCheckBox, "Select "+name)
	if err != nil {
		return err
	}
	if checkbox.Checked != expectedChecked || checkbox.Mixed {
		return fmt.Errorf("mod selection checkbox checked/mixed = %t/%t, want %t/false: %+v", checkbox.Checked, checkbox.Mixed, expectedChecked, checkbox)
	}
	if !settingsInstallAccessRectInside(card, card.Bounds, viewport) {
		return fmt.Errorf("named card is offscreen, clipped, or outside viewport: card=%+v viewport=%+v", card, viewport)
	}
	if !settingsInstallAccessRectInside(list, list.Bounds, viewport) {
		return fmt.Errorf("Mod list scroll is offscreen, clipped, or outside viewport: list=%+v viewport=%+v", list, viewport)
	}
	if !settingsInstallAccessRectInside(card, card.Bounds, list.Bounds) {
		return fmt.Errorf("named card is clipped by or outside Mod list scroll: card=%+v list=%+v", card, list.Bounds)
	}
	if !settingsInstallAccessRectInside(checkbox, checkbox.Bounds, card.Bounds) || !settingsInstallAccessRectInside(checkbox, checkbox.Bounds, list.Bounds) || !settingsInstallAccessRectInside(checkbox, checkbox.Bounds, viewport) {
		return fmt.Errorf("named selection is not visibly contained by named card, Mod list scroll, and viewport: checkbox=%+v card=%+v list=%+v viewport=%+v", checkbox, card.Bounds, list.Bounds, viewport)
	}
	return nil
}

func assertHiddenSelectionWarning(t *testing.T, tester *ui.Tester, visible bool) {
	t.Helper()
	const warning = "1 hidden selection remains included in bulk actions"
	if tester.HasText(warning) != visible {
		t.Fatalf("hidden-selection warning visibility=%t, want %t; UI=%q", tester.HasText(warning), visible, tester.Texts())
	}
}

func validateHiddenSelectionFilter(nodes []ui.AccessInfo, visibleID, visibleName, hiddenID, hiddenName string, viewport ui.Rect) error {
	if err := validateHiddenSelectionCardAccess(nodes, visibleID, visibleName, true, viewport); err != nil {
		return fmt.Errorf("visible selected card: %w", err)
	}
	for _, node := range nodes {
		if node.Role == ui.RoleGroup && node.Name == "Mod details: "+hiddenName {
			return fmt.Errorf("hidden named card %q is still accessible: %+v", hiddenID, node)
		}
	}
	return nil
}

func waitForHiddenSelectionFilter(t *testing.T, tester *ui.Tester, visibleID, visibleName, hiddenID, hiddenName string) {
	t.Helper()
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if err := validateHiddenSelectionFilter(tester.AccessAll(), visibleID, visibleName, hiddenID, hiddenName, viewport); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	nodes := tester.AccessAll()
	t.Fatalf("Library search did not retain the selected named card %q and hide %q: %v; nodes=%+v", visibleID, hiddenID, validateHiddenSelectionFilter(nodes, visibleID, visibleName, hiddenID, hiddenName, viewport), nodes)
}

func waitForHiddenSelectionFilterCleared(t *testing.T, tester *ui.Tester, idA, nameA, idB, nameB string) {
	t.Helper()
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		nodes := tester.AccessAll()
		if validateHiddenSelectionCardAccess(nodes, idA, nameA, true, viewport) == nil && validateHiddenSelectionCardAccess(nodes, idB, nameB, true, viewport) == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	nodes := tester.AccessAll()
	t.Fatalf("clearing Library search did not restore both exact selected ID cards: alpha=%v beta=%v; nodes=%+v", validateHiddenSelectionCardAccess(nodes, idA, nameA, true, viewport), validateHiddenSelectionCardAccess(nodes, idB, nameB, true, viewport), nodes)
}

func clearDesktopLibrarySearch(t *testing.T, tester *ui.Tester) {
	t.Helper()
	if err := tester.Click("Search mods"); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Key(0, ui.KeyBackspace)
}

func TestHiddenSelectionPreflightRejectsSymlinkDescendants(t *testing.T) {
	tests := []struct {
		name       string
		phase      string
		symlinkRel string
	}{
		{name: "testenv game root", phase: "setup", symlinkRel: "game"},
		{name: "testenv deployment staging", phase: "setup", symlinkRel: "game/.mod_keeper/staging"},
		{name: "fixture application config", phase: "setup", symlinkRel: "config"},
		{name: "actual library root", phase: "install", symlinkRel: "library"},
		{name: "actual library mods", phase: "install", symlinkRel: "library/mods"},
		{name: "actual library staging", phase: "install", symlinkRel: "library/staging"},
		{name: "actual library backups", phase: "install", symlinkRel: "library/backups"},
		{name: "actual library sync-intent destination", phase: "install", symlinkRel: "library/sync-intent.toml"},
		{name: "post-create app config", phase: "install", symlinkRel: "config"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			parentRoot := t.TempDir()
			fixtureRoot := filepath.Join(parentRoot, "fixture")
			external := t.TempDir()
			const sentinelContents = "external sentinel must remain untouched"
			sentinel := filepath.Join(external, "sentinel.txt")
			if err := os.WriteFile(sentinel, []byte(sentinelContents), 0600); err != nil {
				t.Fatal(err)
			}
			validate := func() error {
				switch tc.phase {
				case "setup":
					return preflightHiddenSelectionFixture(parentRoot, fixtureRoot)
				case "install":
					game := filepath.Join(fixtureRoot, "game")
					deploymentRoot := filepath.Join(game, ".mod_keeper")
					libraryRoot := filepath.Join(fixtureRoot, "library")
					return validateHiddenSelectionInstallPaths(
						fixtureRoot, game, deploymentRoot,
						filepath.Join(deploymentRoot, "mods"), filepath.Join(deploymentRoot, "staging"),
						filepath.Join(game, "SPT", "user", "mods"), filepath.Join(game, "BepInEx", "plugins"),
						libraryRoot, filepath.Join(fixtureRoot, "config", "config.toml"),
					)
				default:
					return fmt.Errorf("unknown preflight phase %q", tc.phase)
				}
			}
			if err := validate(); err != nil {
				t.Fatalf("valid baseline %s preflight rejected fresh fixture: %v", tc.phase, err)
			}
			if err := os.MkdirAll(fixtureRoot, 0700); err != nil {
				t.Fatal(err)
			}
			linkPath := filepath.Join(fixtureRoot, tc.symlinkRel)
			if err := os.MkdirAll(filepath.Dir(linkPath), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(external, linkPath); err != nil {
				t.Fatal(err)
			}
			err := validate()
			if err == nil || !strings.Contains(err.Error(), linkPath) {
				t.Fatalf("%s preflight error = %v; want rejection naming symlink component %q", tc.name, err, linkPath)
			}
			if contents, err := os.ReadFile(sentinel); err != nil || string(contents) != sentinelContents {
				t.Fatalf("external sentinel after read-only path preflight = %q, %v", contents, err)
			}
		})
	}
}

func TestHiddenSelectionCardAccessAssociation(t *testing.T) {
	const (
		alphaID   = "allocated-alpha-id"
		alphaName = hiddenSelectionNameA
		betaID    = "allocated-beta-id"
	)
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	base := []ui.AccessInfo{
		{Role: ui.RoleScroll, Name: "Mod list", Bounds: ui.Rect{X: 20, Y: 80, W: 1160, H: 680}},
		{Role: ui.RoleGroup, Name: "Mod details: " + alphaName, Bounds: ui.Rect{X: 30, Y: 100, W: 300, H: 180}},
		{Role: ui.RoleCheckBox, Name: "Select " + alphaName, Bounds: ui.Rect{X: 45, Y: 115, W: 24, H: 24}, Checked: true},
	}
	if err := validateHiddenSelectionCardAccess(base, alphaID, alphaName, true, viewport); err != nil {
		t.Fatalf("valid selected grid card evidence rejected: %v", err)
	}
	const (
		gammaID   = "allocated-gamma-id"
		gammaName = "selection-fixture-gamma"
	)
	unchecked := append([]ui.AccessInfo(nil), base...)
	unchecked[1].Name = "Mod details: " + gammaName
	unchecked[2].Name = "Select " + gammaName
	unchecked[2].Checked = false
	if err := validateHiddenSelectionCardAccess(unchecked, gammaID, gammaName, false, viewport); err != nil {
		t.Fatalf("valid unchecked card evidence for unselected mod C rejected: %v", err)
	}
	if err := validateHiddenSelectionCardAccess(unchecked, gammaID, gammaName, true, viewport); err == nil {
		t.Fatal("unchecked card evidence passed when checked state was required")
	}
	for _, tc := range []struct {
		name   string
		mutate func([]ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "checkbox mixed", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[2].Mixed = true; return nodes }},
		{name: "checkbox offscreen", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[2].Offscreen = true; return nodes }},
		{name: "checkbox clipped by card", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[2].Bounds.X = 320; return nodes }},
		{name: "card clipped by viewport", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[1].Bounds.X = 1000; return nodes }},
		{name: "viewport-contained card clipped by list scroll", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[0].Bounds = ui.Rect{X: 350, Y: 80, W: 400, H: 300}
			return nodes
		}},
		{name: "checkbox belongs to another card", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[2].Bounds = ui.Rect{X: 445, Y: 115, W: 24, H: 24}
			return append(nodes, ui.AccessInfo{Role: ui.RoleGroup, Name: "Mod details: Other mod", Bounds: ui.Rect{X: 430, Y: 100, W: 300, H: 180}})
		}},
		{name: "duplicate named card", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { return append(nodes, nodes[1]) }},
		{name: "duplicate named checkbox", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { return append(nodes, nodes[2]) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]ui.AccessInfo(nil), base...)
			nodes = tc.mutate(nodes)
			if err := validateHiddenSelectionCardAccess(nodes, alphaID, alphaName, true, viewport); err == nil {
				t.Fatal("invalid grid card/checkbox evidence passed association validation")
			}
		})
	}

	filtered := append([]ui.AccessInfo(nil), base...)
	filtered = append(filtered, ui.AccessInfo{Role: ui.RoleGroup, Name: "Mod details: " + hiddenSelectionNameB, Bounds: ui.Rect{X: 350, Y: 100, W: 300, H: 180}})
	if err := validateHiddenSelectionFilter(filtered, alphaID, alphaName, betaID, hiddenSelectionNameB, viewport); err == nil {
		t.Fatal("filtered grid evidence passed while the hidden beta ID card remained visible")
	}
}
