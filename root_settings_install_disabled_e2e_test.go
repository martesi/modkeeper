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

	"github.com/BurntSushi/toml"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/modmanager"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	settingsInstallRootEnv  = "MODKEEPER_E2E_SETTINGS_INSTALL_ROOT"
	settingsInstallNonceEnv = "MODKEEPER_E2E_SETTINGS_INSTALL_NONCE"
	settingsInstallModID    = "settings-disabled-real"
)

func TestHeadlessProductionDesktopSettingsDisableModsAfterInstall(t *testing.T) {
	root := os.Getenv(settingsInstallRootEnv)
	if root == "" {
		root = t.TempDir()
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".settings-install-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		runSettingsInstallChild(t, root, nonce)
		verifyDisabledInstallAfterChildExit(t, root)
		return
	}
	validateSettingsInstallSandbox(t, root, os.Getenv(settingsInstallNonceEnv))
	settingsInstallJourneyChild(t, root)
}

func runSettingsInstallChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	testBinary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, testBinary, "-test.run=^TestHeadlessProductionDesktopSettingsDisableModsAfterInstall$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key != settingsInstallRootEnv && key != settingsInstallNonceEnv {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, settingsInstallRootEnv+"="+root, settingsInstallNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Settings/install child exceeded 60 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production Settings/install child failed: %v\n%s", err, output)
	}
}

func validateSettingsInstallSandbox(t *testing.T, root, nonce string) {
	t.Helper()
	if !filepath.IsAbs(root) {
		t.Fatalf("Settings/install child root must be absolute, got %q", root)
	}
	marker, err := os.ReadFile(filepath.Join(root, ".settings-install-sandbox"))
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("Settings/install child has no parent-owned fixture proof at %q: %v", root, err)
	}
}

func settingsInstallJourneyChild(t *testing.T, root string) {
	t.Helper()
	desktopTaskStateDir = filepath.Join(root, "task-state")
	bus := uiapp.NewEventBus()
	var appBackend uiapp.Backend
	savedSettings := make(chan config.AppSettings, 1)
	fixture := testkit.NewFixtureAtWithAppSetup(t, filepath.Join(root, "fixture"), func(fixture *testkit.Fixture) func() {
		appBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return bus.Observe(func(event uiapp.Event) {
			testkit.RecordBusEvent(fixture.Events, event.Kind, event.Sequence, event.Data, func(err error) {
				t.Errorf("record production Settings/install event: %v", err)
			})
		})
	})
	archive := fixture.WriteArchive(settingsInstallModID, "payload.txt")
	settingsCompleted := make(chan error, 1)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		rootScreens := desktopRootScreensWithSettingsCompletionHook(b, bus, manage, func(err error) {
			settingsCompleted <- err
		})
		setObserver := rootScreens.SetSettingsChanged
		rootScreens.SetSettingsChanged = func(changed func(config.AppSettings)) {
			setObserver(func(settings config.AppSettings) {
				changed(settings)
				savedSettings <- settings
			})
		}
		return rootScreens
	})
	tester := ui.NewTester(RootView(appBackend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	if err := tester.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	initial, found := tester.AccessByRole(ui.RoleSwitch, "Enable mods after installation")
	if !found || !initial.Checked {
		t.Fatalf("Enable mods after installation initial value = %+v, found=%t; want checked", initial, found)
	}
	if err := tester.Click("Enable mods after installation"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-settingsCompleted:
		if err != nil {
			t.Fatalf("Settings async completion reported an error: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Settings async completion hook did not run after saveAsync returned")
	}
	select {
	case saved := <-savedSettings:
		if saved.EnableModsOnInstall {
			t.Fatalf("production Settings save observer reported EnableModsOnInstall=true: %+v", saved)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("production root Settings-changed observer did not report the switch save")
	}
	saved, err := fixture.App.GetSettings()
	if err != nil || saved.EnableModsOnInstall {
		t.Fatalf("real backend setting after switch = %+v, err=%v; want disabled", saved, err)
	}
	if sessionSettings := bus.SessionState().Workspace().Settings; sessionSettings.EnableModsOnInstall {
		t.Fatalf("session workspace did not reconcile saved setting: %+v", sessionSettings)
	}
	if err := tester.Click("Library"); err != nil {
		t.Fatal(err)
	}
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	libraryID := *workspace.ActiveLibraryID
	eventCursor := fixture.Events.Cursor()
	// This invokes the production desktop root's registered headless file-drop callback.
	if err := uiapp.DispatchDroppedArchives(bus.SessionState(), []string{archive}); err != nil {
		t.Fatalf("dispatch real archive through desktop root: %v", err)
	}
	var taskID string
	for _, attempt := range bus.SessionState().TaskAttempts() {
		if attempt.Operation == models.TaskOperationInstall && attempt.LibraryID == libraryID && strings.HasPrefix(attempt.TaskID, "drop-") {
			taskID = attempt.TaskID
			break
		}
	}
	if taskID == "" {
		t.Fatalf("production root did not admit archive-drop install: %+v", bus.SessionState().TaskAttempts())
	}
	completed := fixture.WaitForWorkspaceEventAfter(eventCursor, models.WorkspaceEventModInstallCompleted, taskID, libraryID)
	fixture.App.Library.Wait()
	var installed *models.ModSummary
	mods := completed.Workspace.ModsByLibraryID[libraryID]
	if len(mods) != 1 {
		t.Fatalf("completed install has %d mods, want only fixture mod: %+v", len(mods), mods)
	}
	if mods[0].ID == settingsInstallModID {
		installed = &mods[0]
	}
	if installed == nil || installed.Name != settingsInstallModID || installed.IsEnabled || installed.InstalledPath == nil {
		t.Fatalf("real install result = %+v; want exact fixture mod present and disabled", mods)
	}
	gameRoot, libraryRoot := settingsInstallActiveLibraryRoots(t, &completed.Workspace, fixture.Env.Root)
	installedPath := settingsInstallContainedPath(t, fixture.Env.Root, *installed.InstalledPath, "installed path")
	if installedPath != gameRoot {
		t.Fatalf("installed mod game root = %q, want active fixture game root %q", installedPath, gameRoot)
	}
	installedRoot := settingsInstallExistingDirectory(t, gameRoot, filepath.Join(gameRoot, "SPT", "user", "mods", settingsInstallModID), "installed mod directory")
	payloadPath := settingsInstallExistingFile(t, gameRoot, filepath.Join(installedRoot, "payload.txt"), "installed payload")
	payloadBefore, err := os.ReadFile(payloadPath)
	if err != nil || string(payloadBefore) != "test archive" {
		t.Fatalf("installed real archive payload = %q, %v", payloadBefore, err)
	}
	const sentinel = "installed payload remains intact"
	sentinelPath := filepath.Join(installedRoot, "settings-install-sentinel.txt")
	if err := os.WriteFile(sentinelPath, []byte(sentinel), 0600); err != nil {
		t.Fatalf("write installed payload sentinel: %v", err)
	}
	manifestPath := settingsInstallExistingFile(t, libraryRoot, filepath.Join(libraryRoot, "mods", settingsInstallModID, "manifest.toml"), "active library mod manifest")
	manifest := readDisabledModManifest(t, manifestPath)
	if manifest.ID != settingsInstallModID || manifest.IsActive {
		t.Fatalf("installed mod manifest = %+v; want fixture ID inactive", manifest)
	}
	if !waitForDesktopRootSwitch(t, tester, "Enabled: "+settingsInstallModID, false) || !waitForDesktopRootText(t, tester, settingsInstallModID) {
		t.Fatalf("Library did not show the installed mod disabled: %q", tester.Texts())
	}
	var sawStarted, sawCompleted bool
	for _, event := range fixture.Events.Events()[eventCursor:] {
		if event.Kind != "progress" || event.Progress.TaskID != taskID || event.Progress.LibraryID != libraryID || event.Progress.Operation != models.TaskOperationInstall {
			continue
		}
		sawStarted = sawStarted || event.Progress.Kind == models.TaskProgressStarted
		sawCompleted = sawCompleted || event.Progress.Stage == models.TaskStageTaskCompleted
	}
	if !sawStarted || !sawCompleted {
		t.Fatalf("real archive install progress missing start/completion: started=%t completed=%t", sawStarted, sawCompleted)
	}
}

func verifyDisabledInstallAfterChildExit(t *testing.T, root string) {
	t.Helper()
	configPath := filepath.Join(root, "fixture", "config", "config.toml")
	app := backend.NewAppAt(configPath)
	if app.InitErr != nil {
		t.Fatalf("open fresh real backend after child exit: %v", app.InitErr)
	}
	if err := app.Start(); err != nil {
		t.Fatalf("start fresh real backend after child exit: %v", err)
	}
	defer app.Library.Wait()
	workspace, err := app.GetLibraryWorkspace()
	if err != nil {
		t.Fatalf("read fresh backend workspace: %v", err)
	}
	settings, err := app.GetSettings()
	if err != nil || settings.EnableModsOnInstall {
		t.Fatalf("fresh backend EnableModsOnInstall = %+v, err=%v; want disabled", settings, err)
	}
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fresh backend has no active library")
	}
	mods := workspace.ModsByLibraryID[*workspace.ActiveLibraryID]
	if len(mods) != 1 || mods[0].ID != settingsInstallModID || mods[0].Name != settingsInstallModID || mods[0].IsEnabled || mods[0].InstalledPath == nil {
		t.Fatalf("fresh backend installed mods = %+v; want exactly the disabled fixture mod", mods)
	}
	fixtureRoot := filepath.Join(root, "fixture")
	gameRoot, libraryRoot := settingsInstallActiveLibraryRoots(t, workspace, fixtureRoot)
	installedPath := settingsInstallContainedPath(t, fixtureRoot, *mods[0].InstalledPath, "reopened installed path")
	if installedPath != gameRoot {
		t.Fatalf("reopened installed mod game root = %q, want active fixture game root %q", installedPath, gameRoot)
	}
	manifestPath := settingsInstallExistingFile(t, libraryRoot, filepath.Join(libraryRoot, "mods", settingsInstallModID, "manifest.toml"), "reopened active library mod manifest")
	manifest := readDisabledModManifest(t, manifestPath)
	if manifest.ID != settingsInstallModID || manifest.IsActive {
		t.Fatalf("fresh backend mod manifest = %+v; want fixture ID inactive", manifest)
	}
	installedRoot := settingsInstallExistingDirectory(t, gameRoot, filepath.Join(gameRoot, "SPT", "user", "mods", settingsInstallModID), "reopened installed mod directory")
	for path, want := range map[string]string{
		filepath.Join(installedRoot, "payload.txt"):                   "test archive",
		filepath.Join(installedRoot, "settings-install-sentinel.txt"): "installed payload remains intact",
	} {
		safePath := settingsInstallExistingFile(t, gameRoot, path, "reopened installed payload")
		got, err := os.ReadFile(safePath)
		if err != nil || string(got) != want {
			t.Errorf("fresh backend payload %q = %q, %v; want %q", path, got, err, want)
		}
	}
}

func readDisabledModManifest(t *testing.T, path string) modmanager.Manifest {
	t.Helper()
	var manifest modmanager.Manifest
	if _, err := toml.DecodeFile(path, &manifest); err != nil {
		t.Fatalf("decode installed mod manifest %q: %v", path, err)
	}
	return manifest
}

func settingsInstallActiveLibraryRoots(t *testing.T, workspace *models.LibraryWorkspace, fixtureRoot string) (gameRoot, libraryRoot string) {
	t.Helper()
	if workspace == nil || workspace.ActiveLibraryID == nil {
		t.Fatal("workspace has no active library")
	}
	var active *models.LibrarySummary
	for _, entry := range workspace.Libraries {
		if entry.Summary == nil || entry.Stub != nil || entry.Summary.ID != *workspace.ActiveLibraryID {
			continue
		}
		if active != nil {
			t.Fatalf("workspace contains duplicate summaries for active library %q", *workspace.ActiveLibraryID)
		}
		active = entry.Summary
	}
	if active == nil {
		t.Fatalf("workspace has no full summary for active library %q", *workspace.ActiveLibraryID)
	}
	gameRoot = settingsInstallContainedPath(t, fixtureRoot, active.GameRoot, "active game root")
	libraryRoot = settingsInstallContainedPath(t, fixtureRoot, active.LibraryRoot, "active library root")
	return gameRoot, libraryRoot
}

func settingsInstallContainedPath(t *testing.T, fixtureRoot, candidate, label string) string {
	t.Helper()
	if !filepath.IsAbs(fixtureRoot) || !filepath.IsAbs(candidate) {
		t.Fatalf("%s and fixture root must be absolute: fixture=%q candidate=%q", label, fixtureRoot, candidate)
	}
	fixtureReal, err := filepath.EvalSymlinks(fixtureRoot)
	if err != nil {
		t.Fatalf("resolve parent-owned fixture root %q: %v", fixtureRoot, err)
	}
	candidateReal, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		t.Fatalf("resolve %s %q: %v", label, candidate, err)
	}
	if err := requireSettingsInstallChildPath(fixtureReal, candidateReal, label); err != nil {
		t.Fatal(err)
	}
	return candidateReal
}

func settingsInstallExistingDirectory(t *testing.T, allowedRoot, candidate, label string) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		t.Fatalf("resolve %s %q: %v", label, candidate, err)
	}
	if err := requireSettingsInstallChildPath(allowedRoot, path, label); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		t.Fatalf("%s %q is not a directory: %v", label, path, err)
	}
	return path
}

func settingsInstallExistingFile(t *testing.T, allowedRoot, candidate, label string) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		t.Fatalf("resolve %s %q: %v", label, candidate, err)
	}
	if err := requireSettingsInstallChildPath(allowedRoot, path, label); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("%s %q is not a regular file: %v", label, path, err)
	}
	return path
}

func requireSettingsInstallChildPath(root, candidate, label string) error {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return err
	}
	if rel == "." || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s resolves outside its allowed fixture root: root=%q path=%q", label, root, candidate)
	}
	return nil
}

func waitForDesktopRootSwitch(t *testing.T, tester *ui.Tester, label string, checked bool) bool {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		control, found := tester.AccessByRole(ui.RoleSwitch, label)
		if found && control.Checked == checked {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}
