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
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/modmanager"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	settingsInstallRootEnv  = "MODKEEPER_E2E_SETTINGS_INSTALL_ROOT"
	settingsInstallNonceEnv = "MODKEEPER_E2E_SETTINGS_INSTALL_NONCE"
	settingsInstallModName  = "settings-disabled-real"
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
		verifyDisabledInstallAfterChildExit(t, root, nonce)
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
	archive := fixture.WriteArchive(settingsInstallModName, "payload.txt")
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
	tester.ClickAt(initial.Bounds.X+initial.Bounds.W/2, initial.Bounds.Y+initial.Bounds.H/2)
	if !waitForDesktopRootSwitch(t, tester, "Enable mods after installation", false) {
		t.Fatal("Settings RoleSwitch did not become unchecked after clicking its bounds")
	}
	select {
	case err := <-settingsCompleted:
		if err != nil {
			t.Fatalf("Settings async completion reported an error: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Settings async-completion hook was not observed after the RoleSwitch changed to unchecked")
	}
	select {
	case saved := <-savedSettings:
		if saved.EnableModsOnInstall {
			t.Fatalf("production Settings save observer reported EnableModsOnInstall=true: %+v", saved)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("production root Settings-changed observer did not report the switch save")
	}
	turnedOff, found := tester.AccessByRole(ui.RoleSwitch, "Enable mods after installation")
	if !found || turnedOff.Checked {
		t.Fatalf("Settings switch after save = %+v, found=%t; want unchecked", turnedOff, found)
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
	var installAttempt *uiapp.TaskAttempt
	for _, attempt := range bus.SessionState().TaskAttempts() {
		if attempt.TaskID != taskID || attempt.LibraryID != libraryID || attempt.Operation != models.TaskOperationInstall {
			continue
		}
		if installAttempt != nil {
			t.Fatalf("production root retained duplicate matching install attempts: %+v", bus.SessionState().TaskAttempts())
		}
		attemptCopy := attempt
		installAttempt = &attemptCopy
	}
	if installAttempt == nil || !installAttempt.ReceiptAdopted || installAttempt.ExecutionID == "" {
		t.Fatalf("genuine install attempt did not adopt a nonempty accepted execution receipt: %+v", bus.SessionState().TaskAttempts())
	}
	completed := fixture.WaitForWorkspaceEventAfter(eventCursor, models.WorkspaceEventModInstallCompleted, taskID, libraryID)
	fixture.App.Library.Wait()
	if completed.Type != models.WorkspaceEventModInstallCompleted || completed.TaskID != taskID || completed.LibraryID != libraryID {
		t.Fatalf("install completion correlation = type=%q task=%q library=%q; want task=%q library=%q", completed.Type, completed.TaskID, completed.LibraryID, taskID, libraryID)
	}
	if err := requireEmptySettingsInstallFailures(completed.Failures); err != nil {
		t.Fatalf("real archive install reported invalid failures: %v", err)
	}
	mods := completed.Workspace.ModsByLibraryID[libraryID]
	if len(mods) != 1 {
		t.Fatalf("completed install has %d mods, want only fixture mod: %+v", len(mods), mods)
	}
	installed := mods[0]
	if installed.Name != settingsInstallModName || installed.IsEnabled || installed.InstalledPath == nil {
		t.Fatalf("real install result = %+v; want fixture name %q present and disabled", installed, settingsInstallModName)
	}
	modID := installed.ID
	if err := validateSettingsInstallModID(modID); err != nil {
		t.Fatalf("real install produced unsafe mod ID %q: %v", modID, err)
	}
	uiWorkspace := bus.SessionState().Workspace()
	if uiWorkspace == nil {
		t.Fatal("production UI session has no reconciled workspace after install completion")
	}
	uiMods := uiWorkspace.ModsByLibraryID[libraryID]
	if len(uiMods) != 1 || uiMods[0].ID != modID || uiMods[0].Name != settingsInstallModName || uiMods[0].IsEnabled {
		t.Fatalf("reconciled production UI library mods = %+v; want exactly allocated ID %q, name %q, disabled", uiMods, modID, settingsInstallModName)
	}
	fixtureRoot := fixture.Env.Root
	_, libraryRoot := settingsInstallActiveLibraryRoots(t, &completed.Workspace, fixtureRoot)
	installedPath := settingsInstallContainedPath(t, fixture.Env.Root, *installed.InstalledPath, "installed path")
	expectedInstalledPath := settingsInstallContainedPath(t, fixtureRoot, filepath.Join(libraryRoot, "mods", modID), "expected installed mod path")
	if installedPath != expectedInstalledPath {
		t.Fatalf("installed mod path = %q, want exact active fixture mod path %q", installedPath, expectedInstalledPath)
	}
	payloadRoot := settingsInstallExistingDirectory(t, installedPath, filepath.Join(installedPath, "SPT", "user", "mods", settingsInstallModName), "installed payload directory")
	payloadPath := settingsInstallExistingFile(t, installedPath, filepath.Join(payloadRoot, "payload.txt"), "installed payload")
	payloadBefore, err := os.ReadFile(payloadPath)
	if err != nil || string(payloadBefore) != "test archive" {
		t.Fatalf("installed real archive payload = %q, %v", payloadBefore, err)
	}
	const sentinelContents = "installed payload remains intact"
	sentinelPath := filepath.Join(payloadRoot, "settings-install-sentinel.txt")
	// Only this bounded child mutates the parent-owned private fixture; O_EXCL
	// prevents following a pre-existing final-component symlink.
	sentinelFile, err := os.OpenFile(sentinelPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatalf("write installed payload sentinel: %v", err)
	}
	if _, err := sentinelFile.WriteString(sentinelContents); err != nil {
		_ = sentinelFile.Close()
		t.Fatalf("write installed payload sentinel: %v", err)
	}
	if err := sentinelFile.Close(); err != nil {
		t.Fatalf("close installed payload sentinel: %v", err)
	}
	manifestPath := settingsInstallExistingFile(t, installedPath, filepath.Join(installedPath, "manifest.toml"), "active library mod manifest")
	manifest := readDisabledModManifest(t, manifestPath)
	if manifest.ID != modID || manifest.Name != settingsInstallModName || manifest.IsActive {
		t.Fatalf("installed mod manifest = %+v; want ID %q, name %q, inactive", manifest, modID, settingsInstallModName)
	}
	if err := waitForDesktopRootLibraryMod(t, tester, modID, settingsInstallModName); err != nil {
		t.Fatalf("Library did not render the exact installed mod card and disabled switch: %v", err)
	}
	var sawStarted, sawCompleted bool
	for _, event := range fixture.Events.Events()[eventCursor:] {
		if event.Kind != "progress" || event.Progress.TaskID != taskID || event.Progress.LibraryID != libraryID || event.Progress.Operation != models.TaskOperationInstall {
			continue
		}
		if event.Progress.ExecutionID != installAttempt.ExecutionID || event.Progress.ClientAttemptID != installAttempt.ClientAttemptID {
			t.Fatalf("real install progress correlation = execution=%q attempt=%q; want adopted receipt execution=%q attempt=%q", event.Progress.ExecutionID, event.Progress.ClientAttemptID, installAttempt.ExecutionID, installAttempt.ClientAttemptID)
		}
		sawStarted = sawStarted || event.Progress.Kind == models.TaskProgressStarted
		sawCompleted = sawCompleted || event.Progress.Stage == models.TaskStageTaskCompleted
	}
	if !sawStarted || !sawCompleted {
		t.Fatalf("real archive install progress missing start/completion: started=%t completed=%t", sawStarted, sawCompleted)
	}
	writeSettingsInstallResult(t, root, modID)
}

func verifyDisabledInstallAfterChildExit(t *testing.T, root, nonce string) {
	t.Helper()
	state, err := inspectSettingsInstallParentState(root, nonce)
	if err != nil {
		t.Fatalf("read-only fixture verification after child exit: %v", err)
	}
	if state.Config.Settings.EnableModsOnInstall {
		t.Fatal("persisted EnableModsOnInstall is true after the Settings switch was turned off")
	}
	if len(state.LibraryManifest.Mods) != 1 {
		t.Fatalf("persisted library manifest contains unexpected mods: %+v", state.LibraryManifest.Mods)
	}
	mod, exists := state.LibraryManifest.Mods[state.ModID]
	if !exists || mod.ID != state.ModID || mod.Name != settingsInstallModName || mod.Enabled {
		t.Fatalf("persisted library mod state = %+v, exists=%t; want ID %q, name %q, disabled", mod, exists, state.ModID, settingsInstallModName)
	}
	if state.ModManifest.ID != state.ModID || state.ModManifest.Name != settingsInstallModName || state.ModManifest.IsActive {
		t.Fatalf("persisted mod manifest = %+v; want ID %q, name %q, inactive", state.ModManifest, state.ModID, settingsInstallModName)
	}
	if state.Payload != "test archive" || state.Sentinel != "installed payload remains intact" {
		t.Fatalf("persisted mod files changed: payload=%q sentinel=%q", state.Payload, state.Sentinel)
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

func requireEmptySettingsInstallFailures(value any) error {
	failures, ok := value.([]any)
	if !ok {
		return fmt.Errorf("failure list has type %T, want nonnil []any", value)
	}
	if failures == nil {
		return fmt.Errorf("failure list is typed nil []any")
	}
	if len(failures) != 0 {
		return fmt.Errorf("failure list is nonempty: %#v", failures)
	}
	return nil
}

func TestSettingsInstallCompletionFailureShape(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		wantErr bool
	}{
		{name: "empty decoded list", value: []any{}},
		{name: "missing value", value: nil, wantErr: true},
		{name: "typed nil decoded list", value: []any(nil), wantErr: true},
		{name: "typed nil archive failures", value: []models.ArchiveFailure(nil), wantErr: true},
		{name: "typed archive failure list", value: []models.ArchiveFailure{}, wantErr: true},
		{name: "nonempty decoded list", value: []any{map[string]any{"error": "install failed"}}, wantErr: true},
		{name: "wrong type", value: "no failures", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := requireEmptySettingsInstallFailures(tc.value)
			if (err != nil) != tc.wantErr {
				t.Fatalf("failure validation error = %v; wantErr=%t", err, tc.wantErr)
			}
		})
	}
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

func waitForDesktopRootLibraryMod(t *testing.T, tester *ui.Tester, modID, modName string) error {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var lastError error
	var lastAccess []ui.AccessInfo
	for time.Now().Before(deadline) {
		tester.Frame()
		lastAccess = tester.AccessAll()
		lastError = validateSettingsInstallRenderedModAccess(lastAccess, modID, modName, ui.Rect{X: 0, Y: 0, W: 1200, H: 800})
		if lastError == nil {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return fmt.Errorf("last accessibility validation: %w; visible text=%q; accessibility nodes=%+v", lastError, tester.Texts(), lastAccess)
}
