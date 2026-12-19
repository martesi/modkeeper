//go:build !js

package uiapp_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/library"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

const (
	manageLifecycleChildEnv = "MODKEEPER_NATIVE_LIFECYCLE_CHILD"
	manageLifecycleRootEnv  = "MODKEEPER_NATIVE_LIFECYCLE_ROOT"
	manageLifecycleNonceEnv = "MODKEEPER_NATIVE_LIFECYCLE_NONCE"
	manageLifecycleTimeout  = 60 * time.Second
)

func TestRootManageLibraryLifecyclePersistsThroughRealBackend(t *testing.T) {
	if os.Getenv(manageLifecycleChildEnv) != "1" {
		root, nonce := createManageLifecycleFixture(t)
		runManageLifecycleChild(t, root, nonce)
		verifyManageLifecycleAfterChild(t, root)
		return
	}
	validateManageLifecycleSandbox(t)
	exerciseManageLibraryLifecycle(t, os.Getenv(manageLifecycleRootEnv))
}

func TestManageLifecycleChildRequiresParentSandbox(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	testBinary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, testBinary, "-test.run=^TestRootManageLibraryLifecyclePersistsThroughRealBackend$", "-test.count=1")
	cmd.Dir = t.TempDir()
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "MODKEEPER_NATIVE_LIFECYCLE_") {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, manageLifecycleChildEnv+"=1")
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("lifecycle sandbox guard exceeded its 10 second bound: %v\n%s", ctx.Err(), output)
	}
	if err == nil || !strings.Contains(string(output), "lifecycle child requires a parent-created disposable sandbox") {
		t.Fatalf("lifecycle child did not fail closed without parent sandbox proof: err=%v output=%s", err, output)
	}
}

func createManageLifecycleFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(proof)
	if err := os.WriteFile(filepath.Join(root, ".native-manage-lifecycle-sandbox"), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"home", "config-home", "data", "cache", "tmp", "app-config"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}

	alphaGame := filepath.Join(root, "games", "alpha")
	betaGame := filepath.Join(root, "games", "beta")
	alphaLibrary := filepath.Join(root, "libraries", "alpha")
	betaLibrary := filepath.Join(root, "libraries", "beta")
	writeManageLifecycleGame(t, alphaGame, "alpha-game-sentinel", "alpha game bytes\n")
	writeManageLifecycleGame(t, betaGame, "beta-game-sentinel", "beta game bytes\n")
	alpha, err := library.Create(alphaGame, alphaLibrary, "Alpha")
	if err != nil {
		t.Fatalf("create valid Alpha library fixture: %v", err)
	}
	beta, err := library.Create(betaGame, betaLibrary, "Beta")
	if err != nil {
		t.Fatalf("create valid Beta library fixture: %v", err)
	}
	writeManageLifecycleSentinel(t, alphaLibrary, "alpha-library-sentinel", "alpha library bytes\n")
	writeManageLifecycleSentinel(t, betaLibrary, "beta-library-sentinel", "beta library bytes\n")

	activeID := alpha.DTO().ID
	appConfig := config.Default()
	appConfig.KnownLibraries = []config.KnownLibrary{
		{ID: alpha.DTO().ID, LibraryRoot: alphaLibrary},
		{ID: beta.DTO().ID, LibraryRoot: betaLibrary},
	}
	appConfig.AppState.ActiveLibraryID = &activeID
	configPath := filepath.Join(root, "app-config", "config.toml")
	file, err := os.OpenFile(configPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	encodeErr := toml.NewEncoder(file).Encode(appConfig)
	closeErr := file.Close()
	if encodeErr != nil {
		t.Fatalf("write lifecycle fixture config: %v", encodeErr)
	}
	if closeErr != nil {
		t.Fatalf("close lifecycle fixture config: %v", closeErr)
	}
	return root, nonce
}

func writeManageLifecycleGame(t *testing.T, root, sentinel, content string) {
	t.Helper()
	for relative, value := range map[string]string{
		filepath.Join("SPT", "SPT.Server.exe"):                       "fixture server executable",
		filepath.Join("SPT", "user", "sptRegistry", "registry.json"): `{"SPT_Version":"SPT 4.0.11 - 278e72"}`,
		"EscapeFromTarkov.exe":                                       "fixture game executable",
		sentinel:                                                     content,
	} {
		path := filepath.Join(root, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func writeManageLifecycleSentinel(t *testing.T, root, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func runManageLifecycleChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), manageLifecycleTimeout)
	defer cancel()
	testBinary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, testBinary, "-test.run=^TestRootManageLibraryLifecyclePersistsThroughRealBackend$", "-test.count=1", "-test.v")
	cmd.Dir = root
	cmd.Env = manageLifecycleEnvironment(root, nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Manage lifecycle process exceeded %s: %v\n%s", manageLifecycleTimeout, ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("real-backend Manage lifecycle child failed: %v\n%s", err, output)
	}
}

func manageLifecycleEnvironment(root, nonce string) []string {
	var environment []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMPDIR", "TMP", "TEMP":
			continue
		}
		if strings.HasPrefix(key, "MODKEEPER_NATIVE_LIFECYCLE_") {
			continue
		}
		environment = append(environment, entry)
	}
	return append(environment,
		"HOME="+filepath.Join(root, "home"),
		"USERPROFILE="+filepath.Join(root, "home"),
		"XDG_CONFIG_HOME="+filepath.Join(root, "config-home"),
		"XDG_DATA_HOME="+filepath.Join(root, "data"),
		"XDG_CACHE_HOME="+filepath.Join(root, "cache"),
		"TMPDIR="+filepath.Join(root, "tmp"),
		"TMP="+filepath.Join(root, "tmp"),
		"TEMP="+filepath.Join(root, "tmp"),
		manageLifecycleChildEnv+"=1",
		manageLifecycleRootEnv+"="+root,
		manageLifecycleNonceEnv+"="+nonce,
	)
}

func validateManageLifecycleSandbox(t *testing.T) {
	t.Helper()
	root := os.Getenv(manageLifecycleRootEnv)
	nonce := os.Getenv(manageLifecycleNonceEnv)
	if root == "" {
		t.Fatal("lifecycle child requires a parent-created disposable sandbox; refusing to access inherited data")
	}
	marker, err := os.ReadFile(filepath.Join(root, ".native-manage-lifecycle-sandbox"))
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("lifecycle child has no parent-created sandbox proof at %q: %v", root, err)
	}
	workingDirectory, err := os.Getwd()
	if err != nil || workingDirectory != root {
		t.Fatalf("lifecycle child working directory = %q, want sandbox %q (err=%v)", workingDirectory, root, err)
	}
	for key, expected := range map[string]string{
		"HOME":            filepath.Join(root, "home"),
		"USERPROFILE":     filepath.Join(root, "home"),
		"XDG_CONFIG_HOME": filepath.Join(root, "config-home"),
		"XDG_DATA_HOME":   filepath.Join(root, "data"),
		"XDG_CACHE_HOME":  filepath.Join(root, "cache"),
		"TMPDIR":          filepath.Join(root, "tmp"),
		"TMP":             filepath.Join(root, "tmp"),
		"TEMP":            filepath.Join(root, "tmp"),
	} {
		if got := os.Getenv(key); got != expected {
			t.Fatalf("lifecycle child %s=%q, want sandbox path %q", key, got, expected)
		}
	}
}

type manageLifecycleBackendResult struct {
	operation string
	rename    models.RenameLibraryInput
	activate  models.ActivateLibraryInput
	delete    models.DeleteLibraryInput
	workspace *models.LibraryWorkspace
	err       error
}

type recordingManageLifecycleBackend struct {
	uiapp.Backend
	results chan manageLifecycleBackendResult
}

func (b *recordingManageLifecycleBackend) RenameLibrary(input models.RenameLibraryInput) (*models.LibraryWorkspace, error) {
	workspace, err := b.Backend.RenameLibrary(input)
	b.results <- manageLifecycleBackendResult{operation: "rename", rename: input, workspace: workspace, err: err}
	return workspace, err
}

func (b *recordingManageLifecycleBackend) ActivateLibrary(input models.ActivateLibraryInput) (*models.LibraryWorkspace, error) {
	workspace, err := b.Backend.ActivateLibrary(input)
	b.results <- manageLifecycleBackendResult{operation: "activate", activate: input, workspace: workspace, err: err}
	return workspace, err
}

func (b *recordingManageLifecycleBackend) DeleteLibrary(input models.DeleteLibraryInput) (*models.LibraryWorkspace, error) {
	workspace, err := b.Backend.DeleteLibrary(input)
	b.results <- manageLifecycleBackendResult{operation: "delete-library", delete: input, workspace: workspace, err: err}
	return workspace, err
}

func exerciseManageLibraryLifecycle(t *testing.T, root string) {
	t.Helper()
	configPath := filepath.Join(root, "app-config", "config.toml")
	app := backend.NewAppAt(configPath)
	if app.InitErr != nil {
		t.Fatalf("open real lifecycle backend: %v", app.InitErr)
	}
	if err := app.Start(); err != nil {
		t.Fatalf("start real lifecycle backend: %v", err)
	}
	defer app.Library.Wait()
	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelStartup()
	if err := app.Library.Registry.WaitForStartupLoad(startupCtx); err != nil {
		t.Fatalf("wait for real backend startup: %v", err)
	}
	initial, err := app.GetLibraryWorkspace()
	if err != nil {
		t.Fatalf("read initial lifecycle workspace: %v", err)
	}
	alpha := lifecycleSummaryByName(t, initial, "Alpha")
	beta := lifecycleSummaryByName(t, initial, "Beta")
	if initial.ActiveLibraryID == nil || *initial.ActiveLibraryID != alpha.ID {
		t.Fatalf("fixture active library = %v, want Alpha %q", initial.ActiveLibraryID, alpha.ID)
	}

	bus := uiapp.NewEventBus()
	recorder := &recordingManageLifecycleBackend{
		Backend: uiapp.NewDesktopBackend(app, bus),
		results: make(chan manageLifecycleBackendResult, 3),
	}
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(recorder, bus), 1400, 1200)
	waitForRoot(t, tester)
	completions := make(chan manageAsyncCompletion, 3)
	installedManageState.SetAsyncCompletionHookForTesting(func(operation string, err error) {
		completions <- manageAsyncCompletion{operation: operation, err: err}
	})
	// Navigate profiles without invoking Activate, including after a resize.
	before, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	tester.Resize(440, 620)
	focusRootControl(t, tester, "Manage Library")
	tester.Key(0, ui.KeyEnter)
	focusRootControl(t, tester, "Alpha")
	tester.Key(0, ui.KeyRight)
	betaTab, ok := tester.AccessByRole(ui.RoleTab, "Beta")
	if !ok || !betaTab.Focused || !betaTab.Selected || !tester.HasText("Rename Beta") || tester.HasText("Rename Alpha") {
		t.Fatalf("Right must focus and preview Beta: %+v; %q", betaTab, tester.Texts())
	}
	assertManageActiveTab(t, tester, "Alpha")
	tester.Key(0, ui.KeyEscape)
	if _, open := tester.AccessByRole(ui.RoleDialog, "Manage Library dialog"); open || !tester.Focused("Manage Library") {
		t.Fatal("Escape did not dismiss Manage and return keyboard focus to its opener")
	}
	if after, err := os.ReadFile(configPath); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("previewing Beta changed the on-disk configuration: %v", err)
	}
	assertManageLifecycleWorkspace(t, bus.SessionState().Workspace(), beta.ID, "Beta", alpha.ID, 2)
	tester.Resize(1400, 1200)
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatal(err)
	}
	if tab, ok := tester.AccessByRole(ui.RoleTab, "Alpha"); !ok || !tab.Selected || !tester.HasText("Rename Alpha") {
		t.Fatalf("reopening must preview the active library: %+v", tab)
	}
	if err := tester.Click("Beta"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Rename Beta") || !tester.HasText("Delete Library Beta") {
		t.Fatalf("Manage did not show inactive Beta lifecycle actions: %q", tester.Texts())
	}
	if err := tester.Click("Rename Beta"); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("Beta renamed")
	if err := tester.Click("Save"); err != nil {
		t.Fatal(err)
	}
	renamed := awaitManageLifecycleBackendResult(t, recorder.results, "rename")
	if renamed.err != nil {
		t.Fatalf("real backend rejected inactive-library rename: %v", renamed.err)
	}
	if renamed.rename.LibraryID != beta.ID || renamed.rename.Name != "Beta renamed" {
		t.Fatalf("rename input = %+v; want Beta %q", renamed.rename, "Beta renamed")
	}
	if err := waitManageAsyncCompletion(t, completions, "save-settings"); err != nil {
		t.Fatalf("Manage rename wrapper failed: %v", err)
	}
	assertManageLifecycleWorkspace(t, bus.SessionState().Workspace(), beta.ID, "Beta renamed", alpha.ID, 2)
	waitForRootText(t, tester, "Beta renamed")

	if err := tester.Click("Close manage library"); err != nil {
		t.Fatal(err)
	}
	assertManageLifecycleWorkspace(t, bus.SessionState().Workspace(), beta.ID, "Beta renamed", alpha.ID, 2)
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Beta renamed"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEscape)
	assertManageLifecycleWorkspace(t, bus.SessionState().Workspace(), beta.ID, "Beta renamed", alpha.ID, 2)
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Beta renamed"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Activate"); err != nil {
		t.Fatal(err)
	}
	activated := awaitManageLifecycleBackendResult(t, recorder.results, "activate")
	if activated.err != nil {
		t.Fatalf("real backend rejected library activation: %v", activated.err)
	}
	if activated.activate.LibraryID != beta.ID {
		t.Fatalf("activation input = %+v; want library %q", activated.activate, beta.ID)
	}
	if err := waitManageAsyncCompletion(t, completions, "activate"); err != nil {
		t.Fatalf("Manage activation wrapper failed: %v", err)
	}
	assertManageLifecycleWorkspace(t, bus.SessionState().Workspace(), beta.ID, "Beta renamed", beta.ID, 2)
	// Render the new session snapshot before checking the active tab.
	waitForManageLifecycleTexts(t, tester, []string{"Alpha", "Beta renamed"}, nil)
	assertManageActiveTab(t, tester, "Beta renamed")

	if err := tester.Click("Alpha"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Delete Library Alpha"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Delete Alpha?") {
		t.Fatalf("Manage did not show library deletion confirmation: %q", tester.Texts())
	}
	deleteFiles, found := tester.AccessByRole(ui.RoleCheckBox, "Delete library files")
	if !found || deleteFiles.Checked {
		t.Fatalf("delete-files confirmation = %+v, found=%v; want unchecked", deleteFiles, found)
	}
	if err := tester.Click("Confirm library deletion"); err != nil {
		t.Fatal(err)
	}
	deleted := awaitManageLifecycleBackendResult(t, recorder.results, "delete-library")
	if deleted.err != nil {
		t.Fatalf("real backend rejected inactive-library registration deletion: %v", deleted.err)
	}
	if deleted.delete.LibraryID != alpha.ID || deleted.delete.DeleteFiles {
		t.Fatalf("delete input = %+v; want inactive Alpha %q with DeleteFiles=false", deleted.delete, alpha.ID)
	}
	if err := waitManageAsyncCompletion(t, completions, "delete-library"); err != nil {
		t.Fatalf("Manage delete wrapper failed: %v", err)
	}
	assertManageLifecycleWorkspace(t, bus.SessionState().Workspace(), beta.ID, "Beta renamed", beta.ID, 1)
	waitForManageLifecycleTexts(t, tester, []string{"Beta renamed"}, []string{"Alpha"})
	assertManageLifecycleWorkspace(t, deleted.workspace, beta.ID, "Beta renamed", beta.ID, 1)
}

func assertManageActiveTab(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	tab, ok := tester.AccessByRole(ui.RoleTab, name)
	if !ok || !strings.Contains(tab.Description, "Active library") {
		t.Fatalf("%s was not identified as the active tab: %+v", name, tab)
	}
}

func waitForManageLifecycleTexts(t *testing.T, tester *ui.Tester, present, absent []string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		// Frame first, then evaluate every condition against the same rendered UI.
		tester.Frame()
		ready := true
		for _, text := range present {
			if !tester.HasText(text) {
				ready = false
				break
			}
		}
		if ready {
			for _, text := range absent {
				if tester.HasText(text) {
					ready = false
					break
				}
			}
		}
		if ready {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("Manage UI did not render expected state; want present=%q absent=%q; got %q", present, absent, tester.Texts())
		}
		runtime.Gosched()
	}
}

func awaitManageLifecycleBackendResult(t *testing.T, results <-chan manageLifecycleBackendResult, operation string) manageLifecycleBackendResult {
	t.Helper()
	select {
	case result := <-results:
		if result.operation != operation {
			t.Fatalf("real backend operation = %q, want %q", result.operation, operation)
		}
		return result
	case <-time.After(10 * time.Second):
		t.Fatalf("Manage %s did not reach the real backend", operation)
		return manageLifecycleBackendResult{}
	}
}

func lifecycleSummaryByName(t *testing.T, workspace *models.LibraryWorkspace, name string) *models.LibrarySummary {
	t.Helper()
	if workspace == nil {
		t.Fatal("library workspace is nil")
	}
	for _, entry := range workspace.Libraries {
		if entry.Summary != nil && entry.Summary.Name == name {
			return entry.Summary
		}
	}
	t.Fatalf("library %q was not registered in workspace %+v", name, workspace.Libraries)
	return nil
}

func assertManageLifecycleWorkspace(t *testing.T, workspace *models.LibraryWorkspace, registeredID, registeredName, activeID string, count int) {
	t.Helper()
	if workspace == nil {
		t.Fatal("Manage did not expose a workspace snapshot")
	}
	if workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != activeID {
		t.Fatalf("active library ID = %v, want %q", workspace.ActiveLibraryID, activeID)
	}
	if len(workspace.Libraries) != count {
		t.Fatalf("registered library count = %d, want %d: %+v", len(workspace.Libraries), count, workspace.Libraries)
	}
	for _, entry := range workspace.Libraries {
		if entry.Summary != nil && entry.Summary.ID == registeredID {
			if entry.Summary.Name != registeredName {
				t.Fatalf("registered library name = %q, want %q", entry.Summary.Name, registeredName)
			}
			return
		}
	}
	t.Fatalf("registered library %q missing from %+v", registeredID, workspace.Libraries)
}

func verifyManageLifecycleAfterChild(t *testing.T, root string) {
	t.Helper()
	app := backend.NewAppAt(filepath.Join(root, "app-config", "config.toml"))
	if app.InitErr != nil {
		t.Fatalf("open lifecycle backend after child exit: %v", app.InitErr)
	}
	if err := app.Start(); err != nil {
		t.Fatalf("start fresh lifecycle backend after child exit: %v", err)
	}
	defer app.Library.Wait()
	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelStartup()
	if err := app.Library.Registry.WaitForStartupLoad(startupCtx); err != nil {
		t.Fatalf("wait for reopened lifecycle backend: %v", err)
	}
	workspace, err := app.GetLibraryWorkspace()
	if err != nil {
		t.Fatalf("read persisted lifecycle workspace: %v", err)
	}
	if workspace == nil || workspace.ActiveLibraryID == nil {
		t.Fatalf("reopened lifecycle workspace has no active library: %+v", workspace)
	}
	var beta *models.LibrarySummary
	for _, entry := range workspace.Libraries {
		if entry.Summary == nil {
			t.Fatalf("reopened lifecycle workspace contains unreadable library entry: %+v", entry)
		}
		if entry.Summary.Name == "Alpha" {
			t.Fatalf("deleted Alpha registration remained after reopen: %+v", entry.Summary)
		}
		if entry.Summary.Name == "Beta renamed" {
			beta = entry.Summary
		}
	}
	if len(workspace.Libraries) != 1 || beta == nil {
		t.Fatalf("reopened registered libraries = %+v, want only renamed Beta", workspace.Libraries)
	}
	if *workspace.ActiveLibraryID != beta.ID {
		t.Fatalf("reopened active library ID = %q, want renamed Beta %q", *workspace.ActiveLibraryID, beta.ID)
	}
	assertLifecycleSentinelsRetained(t, root)

	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(app, bus), bus), 1400, 1200)
	waitForRoot(t, tester)
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatal(err)
	}
	waitForManageLifecycleTexts(t, tester, []string{"Beta renamed"}, []string{"Alpha"})
	assertManageActiveTab(t, tester, "Beta renamed")
}

func assertLifecycleSentinelsRetained(t *testing.T, root string) {
	t.Helper()
	for _, sentinel := range []struct {
		path string
		want string
	}{
		{filepath.Join(root, "games", "alpha", "alpha-game-sentinel"), "alpha game bytes\n"},
		{filepath.Join(root, "libraries", "alpha", "alpha-library-sentinel"), "alpha library bytes\n"},
		{filepath.Join(root, "games", "beta", "beta-game-sentinel"), "beta game bytes\n"},
		{filepath.Join(root, "libraries", "beta", "beta-library-sentinel"), "beta library bytes\n"},
	} {
		got, err := os.ReadFile(sentinel.path)
		if err != nil || string(got) != sentinel.want {
			t.Errorf("sentinel %q = %q, err=%v; want original bytes %q", sentinel.path, got, err, sentinel.want)
		}
		if _, err := os.Stat(filepath.Dir(sentinel.path)); err != nil {
			t.Errorf("root directory %q was not retained: %v", filepath.Dir(sentinel.path), err)
		}
	}
}
