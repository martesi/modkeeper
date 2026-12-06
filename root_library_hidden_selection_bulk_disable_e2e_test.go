//go:build e2e && !server

package main

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	hiddenBulkRootEnv  = "MODKEEPER_E2E_LIBRARY_HIDDEN_BULK_ROOT"
	hiddenBulkNonceEnv = "MODKEEPER_E2E_LIBRARY_HIDDEN_BULK_NONCE"
	hiddenBulkSentinel = "parent-owned hidden bulk-disable sentinel"
	hiddenBulkAlpha    = "hidden-bulk-alpha"
	hiddenBulkBeta     = "hidden-bulk-beta"
	hiddenBulkGamma    = "hidden-bulk-gamma"
)

func TestHeadlessProductionDesktopLibraryDisablesHiddenSelectedMods(t *testing.T) {
	root := os.Getenv(hiddenBulkRootEnv)
	if root == "" {
		root = t.TempDir()
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".library-hidden-bulk-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		sentinelPath := filepath.Join(root, "parent-sentinel.txt")
		if err := os.WriteFile(sentinelPath, []byte(hiddenBulkSentinel), 0600); err != nil {
			t.Fatal(err)
		}
		defer func() {
			info, statErr := os.Lstat(sentinelPath)
			contents, readErr := os.ReadFile(sentinelPath)
			if statErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || readErr != nil || string(contents) != hiddenBulkSentinel {
				t.Errorf("parent sentinel after bounded hidden bulk child = mode %v bytes %q stat %v read %v; want unchanged regular-file bytes", info, contents, statErr, readErr)
			}
		}()
		runHiddenBulkDisableChild(t, root, nonce)
		validateHiddenBulkDisableArtifacts(t, root)
		return
	}
	validateHiddenBulkDisableChild(t, root, os.Getenv(hiddenBulkNonceEnv))
	hiddenBulkDisableJourneyChild(t, root)
}

func runHiddenBulkDisableChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopLibraryDisablesHiddenSelectedMods$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case hiddenBulkRootEnv, hiddenBulkNonceEnv, "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMPDIR", "TMP", "TEMP":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env,
		"HOME="+filepath.Join(root, "home"), "USERPROFILE="+filepath.Join(root, "home"),
		"XDG_CONFIG_HOME="+filepath.Join(root, "config"), "XDG_DATA_HOME="+filepath.Join(root, "data"),
		"XDG_CACHE_HOME="+filepath.Join(root, "cache"), "TMPDIR="+filepath.Join(root, "tmp"),
		"TMP="+filepath.Join(root, "tmp"), "TEMP="+filepath.Join(root, "tmp"),
		hiddenBulkRootEnv+"="+root, hiddenBulkNonceEnv+"="+nonce,
	)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded hidden bulk-disable child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root hidden bulk-disable child failed: %v\n%s", err, output)
	}
}

func validateHiddenBulkDisableChild(t *testing.T, root, nonce string) {
	t.Helper()
	if !filepath.IsAbs(root) {
		t.Fatalf("hidden bulk child root must be absolute, got %q", root)
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("hidden bulk child root must be a real directory at %q: %v", root, err)
	}
	markerPath := filepath.Join(root, ".library-hidden-bulk-sandbox")
	markerInfo, err := os.Lstat(markerPath)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("hidden bulk nonce marker must be a regular file at %q: %v", markerPath, err)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("hidden bulk child has no matching parent-owned nonce at %q: %v", root, err)
	}
}

type hiddenBulkBackend struct {
	uiapp.Backend
	mu    sync.Mutex
	calls []models.BulkUpdateModsInput
}

func (b *hiddenBulkBackend) BulkUpdateMods(input models.BulkUpdateModsInput) (*models.LibraryWorkspace, error) {
	workspace, err := b.Backend.BulkUpdateMods(input)
	b.mu.Lock()
	input.ModIDs = append([]string(nil), input.ModIDs...)
	b.calls = append(b.calls, input)
	b.mu.Unlock()
	return workspace, err
}

func (b *hiddenBulkBackend) callSnapshot() []models.BulkUpdateModsInput {
	b.mu.Lock()
	defer b.mu.Unlock()
	calls := append([]models.BulkUpdateModsInput(nil), b.calls...)
	for i := range calls {
		calls[i].ModIDs = append([]string(nil), calls[i].ModIDs...)
	}
	return calls
}

func hiddenBulkDisableJourneyChild(t *testing.T, root string) {
	t.Helper()
	// This private, parent-created tree has no concurrent untrusted writer.
	// Check every predicted write/recovery path before backend startup or archive creation.
	desktopTaskStateDir = filepath.Join(root, "task-state")
	fixtureRoot := filepath.Join(root, "fixture")
	if err := preflightHiddenSelectionFixture(root, fixtureRoot); err != nil {
		t.Fatalf("fresh fixture path/symlink preflight before setup: %v", err)
	}
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"), filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"), filepath.Join(gameRoot, "BepInEx", "plugins"), libraryRoot, filepath.Join(fixtureRoot, "config", "config.toml")); err != nil {
		t.Fatalf("predicted backend/install/recovery paths before writes: %v", err)
	}
	for label, path := range map[string]string{
		"task state": desktopTaskStateDir, "home": filepath.Join(root, "home"), "config home": filepath.Join(root, "config"),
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
		t.Fatalf("actual backend/install paths after empty startup: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(libraryRoot); err != nil {
		t.Fatalf("actual library root must be fresh before CreateLibrary: %v", err)
	}
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatalf("create child-owned active library: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 {
		t.Fatalf("created workspace = %+v; want one active library", workspace)
	}
	libraryID := *workspace.ActiveLibraryID
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual paths after library creation: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)

	archiveNames := []string{hiddenBulkAlpha, hiddenBulkBeta, hiddenBulkGamma}
	archives := make([]string, 0, len(archiveNames))
	archivePaths := make(map[string]string, len(archiveNames))
	for _, name := range archiveNames {
		archivePaths["archive "+name] = filepath.Join(fixtureRoot, name+".zip")
	}
	if err := validateHiddenSelectionPaths(fixtureRoot, archivePaths); err != nil {
		t.Fatalf("archive paths must remain below the owned fixture root and contain no symlink before writes: %v", err)
	}
	for label, path := range archivePaths {
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			t.Fatalf("%s must be absent before archive creation: %v", label, err)
		}
	}
	for _, name := range archiveNames {
		archives = append(archives, fixture.WriteArchive(name, "payload.txt"))
	}
	fixture.InstallArchives(archives...)
	workspace = fixture.Workspace()
	mods := workspace.ModsByLibraryID[libraryID]
	if len(mods) != 3 {
		t.Fatalf("fixture installed %d mods, want three: %+v", len(mods), mods)
	}
	ids := make(map[string]string, len(mods))
	for _, mod := range mods {
		if mod.ID == "" || !slices.Contains(archiveNames, mod.Name) || ids[mod.Name] != "" {
			t.Fatalf("unexpected fixture mod identity: %+v", mod)
		}
		ids[mod.Name] = mod.ID
	}
	for _, name := range archiveNames {
		if ids[name] == "" {
			t.Fatalf("missing installed mod %q: %+v", name, ids)
		}
	}
	if ids[hiddenBulkAlpha] == ids[hiddenBulkBeta] || ids[hiddenBulkAlpha] == ids[hiddenBulkGamma] || ids[hiddenBulkBeta] == ids[hiddenBulkGamma] {
		t.Fatalf("fixture mod IDs are not unique: %+v", ids)
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual paths after archive installation: %v", err)
	}

	bus := uiapp.NewEventBus()
	backend := &hiddenBulkBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus)}
	completion := make(chan error, 1)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithLibraryCompletionHook(b, eventBus, manage, func(state *screens.LibraryState) {
			state.SetAsyncCompletionHookForTesting(func(operation string, err error) {
				if operation != "bulk" {
					completion <- fmt.Errorf("unexpected Library async completion operation %q", operation)
					return
				}
				completion <- err
			})
		})
	})
	tester := ui.NewTester(RootView(backend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	if err := tester.Click("Select " + hiddenBulkAlpha); err != nil {
		t.Fatalf("select alpha: %v; UI=%q", err, tester.Texts())
	}
	if err := tester.Click("Select " + hiddenBulkBeta); err != nil {
		t.Fatalf("select beta: %v; UI=%q", err, tester.Texts())
	}
	assertHiddenBulkSelectionCheckboxes(t, tester, ids[hiddenBulkAlpha], ids[hiddenBulkBeta], ids[hiddenBulkGamma], true, true, false)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type(hiddenBulkAlpha)
	tester.Key(0, ui.KeyEscape)
	waitForHiddenSelectionFilter(t, tester, ids[hiddenBulkAlpha], hiddenBulkAlpha, ids[hiddenBulkBeta])
	assertHiddenSelectionWarning(t, tester, true)
	alphaCheckbox, alphaFound := tester.AccessByRole(ui.RoleCheckBox, "Select "+hiddenBulkAlpha)
	if !alphaFound || !alphaCheckbox.Checked || tester.HasText(hiddenBulkBeta) || tester.HasText(hiddenBulkGamma) {
		t.Fatalf("filtered selection evidence does not show selected A alone: alpha=%+v found=%t UI=%q", alphaCheckbox, alphaFound, tester.Texts())
	}
	if err := tester.Click("Bulk actions"); err != nil {
		t.Fatalf("open production Library bulk actions: %v; UI=%q", err, tester.Texts())
	}
	if err := tester.Click("Disable selected"); err != nil {
		t.Fatalf("invoke production Disable selected action with B filtered out: %v; UI=%q", err, tester.Texts())
	}

	select {
	case err := <-completion:
		if err != nil {
			t.Fatalf("real Library bulk mutation completion hook: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for real Library bulk async completion and root reconciliation")
	}
	calls := backend.callSnapshot()
	if len(calls) != 1 {
		t.Fatalf("real DesktopBackend BulkUpdateMods calls = %+v, want exactly one", calls)
	}
	call := calls[0]
	wantIDs := []string{ids[hiddenBulkAlpha], ids[hiddenBulkBeta]}
	slices.Sort(wantIDs)
	gotIDs := append([]string(nil), call.ModIDs...)
	slices.Sort(gotIDs)
	if call.LibraryID != libraryID || call.Action != models.BulkActionDisable || !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("actual forwarded bulk-disable call = %+v, want active library %q, disable, unordered IDs %v", call, libraryID, wantIDs)
	}
	assertHiddenBulkRootReconciliation(t, bus, ids[hiddenBulkAlpha], ids[hiddenBulkBeta], ids[hiddenBulkGamma])
	clearDesktopPaletteLibrarySearch(t, tester)
	waitForHiddenSelectionFilterCleared(t, tester, ids[hiddenBulkAlpha], hiddenBulkAlpha, ids[hiddenBulkBeta], hiddenBulkBeta)
	assertHiddenSelectionWarning(t, tester, false)
	assertHiddenBulkSelectionCheckboxes(t, tester, ids[hiddenBulkAlpha], ids[hiddenBulkBeta], ids[hiddenBulkGamma], true, true, false)
	assertHiddenBulkEnabledSwitches(t, tester,
		ids[hiddenBulkAlpha], hiddenBulkAlpha, false,
		ids[hiddenBulkBeta], hiddenBulkBeta, false,
		ids[hiddenBulkGamma], hiddenBulkGamma, true,
	)
	if got := tester.Texts(); !slices.Contains(got, hiddenBulkGamma) {
		t.Fatalf("unselected control mod %q is absent after clearing filter: %q", hiddenBulkGamma, got)
	}
	if attempts := bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("read-only bulk Library journey unexpectedly admitted operation tasks: %+v", attempts)
	}
}

func assertHiddenBulkSelectionCheckboxes(t *testing.T, tester *ui.Tester, idA, idB, idC string, checkedA, checkedB, checkedC bool) {
	t.Helper()
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	for _, want := range []struct {
		id      string
		name    string
		checked bool
	}{{idA, hiddenBulkAlpha, checkedA}, {idB, hiddenBulkBeta, checkedB}, {idC, hiddenBulkGamma, checkedC}} {
		nodes := tester.AccessAll()
		associationErr := validateHiddenSelectionCardAccess(nodes, want.id, want.name, want.checked, viewport)
		checkbox, found := tester.AccessByRole(ui.RoleCheckBox, "Select "+want.name)
		if associationErr != nil || !found || checkbox.Checked != want.checked || checkbox.Mixed {
			t.Fatalf("selection state for %q (ID %s): association=%v checkbox found=%t access=%+v want checked=%t; UI=%q", want.name, want.id, associationErr, found, checkbox, want.checked, tester.Texts())
		}
	}
}

func assertHiddenBulkEnabledSwitches(t *testing.T, tester *ui.Tester,
	idA, nameA string, enabledA bool,
	idB, nameB string, enabledB bool,
	idC, nameC string, enabledC bool,
) {
	t.Helper()
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	for _, want := range []struct {
		id      string
		name    string
		enabled bool
	}{{idA, nameA, enabledA}, {idB, nameB, enabledB}, {idC, nameC, enabledC}} {
		if err := validateHiddenBulkEnabledSwitchAccess(tester.AccessAll(), want.id, want.name, want.enabled, viewport); err != nil {
			t.Fatalf("UI enabled state for exact ID %q name %q: %v; UI=%q", want.id, want.name, err, tester.Texts())
		}
	}
}

func validateHiddenBulkEnabledSwitchAccess(nodes []ui.AccessInfo, id, name string, expectedEnabled bool, viewport ui.Rect) error {
	list, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleScroll, "Mod list")
	if err != nil {
		return err
	}
	card, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleGroup, "library.card."+id)
	if err != nil {
		return err
	}
	switchNode, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleSwitch, "Enabled: "+name)
	if err != nil {
		return err
	}
	if switchNode.Checked != expectedEnabled || switchNode.Mixed {
		return fmt.Errorf("switch checked/mixed = %t/%t, want %t/false: %+v", switchNode.Checked, switchNode.Mixed, expectedEnabled, switchNode)
	}
	if !settingsInstallAccessRectInside(list, list.Bounds, viewport) {
		return fmt.Errorf("Mod list is offscreen, clipped, or outside viewport: %+v viewport=%+v", list, viewport)
	}
	if !settingsInstallAccessRectInside(card, card.Bounds, viewport) || !settingsInstallAccessRectInside(card, card.Bounds, list.Bounds) {
		return fmt.Errorf("exact ID card is offscreen, clipped, or outside Mod list/viewport: card=%+v list=%+v viewport=%+v", card, list.Bounds, viewport)
	}
	if !settingsInstallAccessRectInside(switchNode, switchNode.Bounds, card.Bounds) || !settingsInstallAccessRectInside(switchNode, switchNode.Bounds, list.Bounds) || !settingsInstallAccessRectInside(switchNode, switchNode.Bounds, viewport) {
		return fmt.Errorf("named switch is not positively visible inside exact ID card, Mod list, and viewport: switch=%+v card=%+v list=%+v viewport=%+v", switchNode, card.Bounds, list.Bounds, viewport)
	}
	return nil
}

func TestHiddenBulkEnabledSwitchAccessAssociation(t *testing.T) {
	const (
		id   = "bulk-disabled-alpha-id"
		name = hiddenBulkAlpha
	)
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	base := []ui.AccessInfo{
		{Role: ui.RoleScroll, Name: "Mod list", Bounds: ui.Rect{X: 20, Y: 80, W: 1160, H: 680}},
		{Role: ui.RoleGroup, Name: "library.card." + id, Bounds: ui.Rect{X: 30, Y: 100, W: 300, H: 180}},
		{Role: ui.RoleSwitch, Name: "Enabled: " + name, Bounds: ui.Rect{X: 260, Y: 140, W: 60, H: 32}, Checked: false},
	}
	if err := validateHiddenBulkEnabledSwitchAccess(base, id, name, false, viewport); err != nil {
		t.Fatalf("valid disabled exact-ID switch evidence rejected: %v", err)
	}
	if err := validateHiddenBulkEnabledSwitchAccess(base, id, name, true, viewport); err == nil {
		t.Fatal("disabled switch evidence passed when enabled state was required")
	}
	for _, tc := range []struct {
		name   string
		mutate func([]ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "switch belongs to wrong card", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[2].Bounds = ui.Rect{X: 445, Y: 140, W: 60, H: 32}
			return append(nodes, ui.AccessInfo{Role: ui.RoleGroup, Name: "library.card.other-id", Bounds: ui.Rect{X: 430, Y: 100, W: 300, H: 180}})
		}},
		{name: "switch clipped by card", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[2].Bounds.X = 310
			return nodes
		}},
		{name: "duplicate switch", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { return append(nodes, nodes[2]) }},
		{name: "duplicate exact ID card", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { return append(nodes, nodes[1]) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]ui.AccessInfo(nil), base...)
			nodes = tc.mutate(nodes)
			if err := validateHiddenBulkEnabledSwitchAccess(nodes, id, name, false, viewport); err == nil {
				t.Fatal("invalid switch/card association passed validation")
			}
		})
	}
}

func assertHiddenBulkRootReconciliation(t *testing.T, bus *uiapp.EventBus, idA, idB, idC string) {
	t.Helper()
	// The Library completion hook fires only after the root adapter receives and
	// applies the real backend snapshot.
	workspace := bus.SessionState().Workspace()
	if workspace == nil || workspace.ActiveLibraryID == nil {
		t.Fatalf("production root session has no active workspace after Library completion: %+v", workspace)
	}
	states := map[string]bool{}
	for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
		states[mod.ID] = mod.IsEnabled
	}
	if len(states) != 3 || states[idA] || states[idB] || !states[idC] {
		t.Fatalf("production root session did not apply exact bulk result: states=%v workspace=%+v", states, workspace)
	}
}

func validateHiddenBulkDisableArtifacts(t *testing.T, root string) {
	t.Helper()
	fixtureRoot := filepath.Join(root, "fixture")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	if err := validateHiddenSelectionPaths(fixtureRoot, map[string]string{
		"library manifest": filepath.Join(libraryRoot, "manifest.toml"),
		"alpha archive":    filepath.Join(fixtureRoot, hiddenBulkAlpha+".zip"),
		"beta archive":     filepath.Join(fixtureRoot, hiddenBulkBeta+".zip"),
		"gamma archive":    filepath.Join(fixtureRoot, hiddenBulkGamma+".zip"),
	}); err != nil {
		t.Fatalf("parent read-only artifact paths: %v", err)
	}
	var manifest struct {
		ID      string                `toml:"id"`
		IsDirty bool                  `toml:"isDirty"`
		Mods    map[string]models.Mod `toml:"mods"`
	}
	manifestMetadata, err := toml.DecodeFile(filepath.Join(libraryRoot, "manifest.toml"), &manifest)
	if err != nil {
		t.Fatalf("parent read-only library manifest decode: %v", err)
	}
	if manifest.ID == "" || !manifest.IsDirty || len(manifest.Mods) != 3 {
		t.Fatalf("parent read-only manifest identity/dirty/mod count = %q/%t/%d; want nonempty ID, dirty true, exactly three", manifest.ID, manifest.IsDirty, len(manifest.Mods))
	}
	wantNames := map[string]bool{hiddenBulkAlpha: true, hiddenBulkBeta: true, hiddenBulkGamma: true}
	idByName := make(map[string]string, 3)
	for id, mod := range manifest.Mods {
		if id == "" || mod.ID != id || !wantNames[mod.Name] || idByName[mod.Name] != "" {
			t.Fatalf("parent manifest contains unexpected/duplicate mod identity at key %q: %+v", id, mod)
		}
		idByName[mod.Name] = id
		wantEnabled := mod.Name == hiddenBulkGamma
		if mod.Enabled != wantEnabled {
			t.Fatalf("manifest enabled state for %s (ID %s) = %t, want %t", mod.Name, id, mod.Enabled, wantEnabled)
		}
		if !manifestMetadata.IsDefined("mods", id, "isActive") {
			t.Fatalf("parent library manifest omits explicit mods.%s.isActive for %s", id, mod.Name)
		}
		payloadPath := filepath.Join(libraryRoot, "mods", id, "SPT", "user", "mods", mod.Name, "payload.txt")
		if err := requireHiddenSelectionPathWithin(fixtureRoot, payloadPath); err != nil {
			t.Fatalf("parent payload path for %s: %v", id, err)
		}
		payload, err := os.ReadFile(payloadPath)
		if err != nil || string(payload) != "test archive" {
			t.Fatalf("parent installed payload bytes for %s = %q err=%v; want exact fixture payload", id, payload, err)
		}
	}
	for name := range wantNames {
		if idByName[name] == "" {
			t.Fatalf("parent manifest is missing expected mod %q", name)
		}
	}
	for _, name := range []string{hiddenBulkAlpha, hiddenBulkBeta, hiddenBulkGamma} {
		archive, err := zip.OpenReader(filepath.Join(fixtureRoot, name+".zip"))
		if err != nil {
			t.Fatalf("parent read-only fixture payload archive %s: %v", name, err)
		}
		if len(archive.File) != 1 || archive.File[0].Name != "SPT/user/mods/"+name+"/payload.txt" {
			_ = archive.Close()
			t.Fatalf("fixture archive %s entries = %+v", name, archive.File)
		}
		payload, readErr := archive.File[0].Open()
		if readErr != nil {
			_ = archive.Close()
			t.Fatalf("open fixture archive payload %s: %v", name, readErr)
		}
		data, readErr := io.ReadAll(payload)
		closePayloadErr := payload.Close()
		archiveCloseErr := archive.Close()
		if readErr != nil || closePayloadErr != nil || archiveCloseErr != nil || string(data) != "test archive" {
			t.Fatalf("fixture archive payload %s = %q, errors read=%v payload-close=%v archive-close=%v; want exact bytes", name, data, readErr, closePayloadErr, archiveCloseErr)
		}
	}
	const sentinel = hiddenBulkSentinel
	sentinelPath := filepath.Join(root, "parent-sentinel.txt")
	info, err := os.Lstat(sentinelPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("parent sentinel is not a regular file: info=%v err=%v", info, err)
	}
	contents, err := os.ReadFile(sentinelPath)
	if err != nil || string(contents) != sentinel {
		t.Fatalf("parent sentinel bytes = %q err=%v; want unchanged %q", contents, err, sentinel)
	}
}
