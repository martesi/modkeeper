package uiapp_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestRootManageCreatesFreshLibraryFromRealPicker(t *testing.T) {
	if os.Getenv("MODKEEPER_NATIVE_MANAGE_CHILD") != "1" {
		runIsolatedManageJourney(t)
		return
	}
	validateManageSandbox(t)
	createFreshLibraryFromManage(t)
}

func TestManageChildMarkerRequiresDisposableParentSandbox(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRootManageCreatesFreshLibraryFromRealPicker$", "-test.count=1")
	cmd.Dir = t.TempDir()
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key == "MODKEEPER_NATIVE_MANAGE_CHILD" || key == "MODKEEPER_NATIVE_MANAGE_ROOT" || key == "MODKEEPER_NATIVE_MANAGE_NONCE" {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "MODKEEPER_NATIVE_MANAGE_CHILD=1")
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("sandbox-marker guard exceeded its 10 second bound: %v\n%s", ctx.Err(), output)
	}
	if err == nil || !strings.Contains(string(output), "child marker requires a parent-created disposable sandbox") {
		t.Fatalf("inherited child marker did not fail closed before accessing HOME: err=%v output=%s", err, output)
	}
}

func runIsolatedManageJourney(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(proof)
	if err := os.WriteFile(filepath.Join(root, ".native-manage-sandbox"), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"home", "config", "data", "cache", "tmp"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRootManageCreatesFreshLibraryFromRealPicker$", "-test.count=1")
	cmd.Dir = root
	cmd.Env = isolatedJourneyEnvironment(root, nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("isolated Manage journey exceeded its 60 second bound: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("isolated Manage journey failed: %v\n%s", err, output)
	}
}

func isolatedJourneyEnvironment(root, nonce string) []string {
	environment := make([]string, 0, len(os.Environ())+8)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMPDIR", "TMP", "TEMP", "MODKEEPER_NATIVE_MANAGE_CHILD", "MODKEEPER_NATIVE_MANAGE_ROOT", "MODKEEPER_NATIVE_MANAGE_NONCE":
			continue
		}
		environment = append(environment, entry)
	}
	return append(environment,
		"HOME="+filepath.Join(root, "home"),
		"USERPROFILE="+filepath.Join(root, "home"),
		"XDG_CONFIG_HOME="+filepath.Join(root, "config"),
		"XDG_DATA_HOME="+filepath.Join(root, "data"),
		"XDG_CACHE_HOME="+filepath.Join(root, "cache"),
		"TMPDIR="+filepath.Join(root, "tmp"),
		"TMP="+filepath.Join(root, "tmp"),
		"TEMP="+filepath.Join(root, "tmp"),
		"MODKEEPER_NATIVE_MANAGE_CHILD=1",
		"MODKEEPER_NATIVE_MANAGE_ROOT="+root,
		"MODKEEPER_NATIVE_MANAGE_NONCE="+nonce,
	)
}

func validateManageSandbox(t *testing.T) {
	t.Helper()
	root := os.Getenv("MODKEEPER_NATIVE_MANAGE_ROOT")
	if root == "" {
		t.Fatal("child marker requires a parent-created disposable sandbox; refusing to use inherited home paths")
	}
	marker, err := os.ReadFile(filepath.Join(root, ".native-manage-sandbox"))
	nonce := os.Getenv("MODKEEPER_NATIVE_MANAGE_NONCE")
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("child marker has no parent-created sandbox proof at %q: %v", root, err)
	}
	paths := map[string]string{
		"HOME":            filepath.Join(root, "home"),
		"USERPROFILE":     filepath.Join(root, "home"),
		"XDG_CONFIG_HOME": filepath.Join(root, "config"),
		"XDG_DATA_HOME":   filepath.Join(root, "data"),
		"XDG_CACHE_HOME":  filepath.Join(root, "cache"),
		"TMPDIR":          filepath.Join(root, "tmp"),
		"TMP":             filepath.Join(root, "tmp"),
		"TEMP":            filepath.Join(root, "tmp"),
	}
	for key, expected := range paths {
		got := os.Getenv(key)
		if got != expected {
			t.Fatalf("child %s=%q, want disposable path %q", key, got, expected)
		}
		relative, err := filepath.Rel(root, got)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
			t.Fatalf("child %s path %q escapes disposable root %q", key, got, root)
		}
	}
}

func createFreshLibraryFromManage(t *testing.T) {
	fixtureRoot := filepath.Join(os.Getenv("MODKEEPER_NATIVE_MANAGE_ROOT"), "fixture")
	fixture := testkit.NewFixtureAt(t, fixtureRoot)
	startupCtx, startupCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer startupCancel()
	if err := fixture.App.Library.Registry.WaitForStartupLoad(startupCtx); err != nil {
		t.Fatalf("wait for backend startup readiness: %v", err)
	}
	home, err := fixture.App.HomeDirectory()
	if err != nil || home != os.Getenv("HOME") {
		t.Fatalf("isolated HOME mismatch: backend=%q env=%q err=%v", home, os.Getenv("HOME"), err)
	}
	gameRoot := filepath.Join(os.Getenv("HOME"), "fresh-game")
	for _, file := range []string{"SPT/SPT.Server.exe", "SPT/user/sptRegistry/registry.json", "EscapeFromTarkov.exe"} {
		path := filepath.Join(gameRoot, file)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		content := []byte("fixture")
		if filepath.Base(path) == "registry.json" {
			content = []byte(`{"SPT_Version":"SPT 4.0.11 - 278e72"}`)
		}
		if err := os.WriteFile(path, content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	bus := uiapp.NewEventBus()
	backend := &recordingCreateBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus), results: make(chan createBackendResult, 1)}
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(backend, bus), 1200, 800)
	waitForRoot(t, tester)
	completions := make(chan manageAsyncCompletion, 16)
	installedManageState.SetAsyncCompletionHookForTesting(func(operation string, err error) {
		completions <- manageAsyncCompletion{operation: operation, err: err}
	})
	if bus.SessionState().Workspace() == nil {
		t.Fatal("root showed its ready screen without a workspace snapshot")
	}
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Add library"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Browse game path"); err != nil {
		t.Fatal(err)
	}
	if err := waitManageAsyncCompletion(t, completions, "home-browse"); err != nil {
		t.Fatalf("home browse wrapper failed: %v", err)
	}
	waitForRootText(t, tester, "Choose a game directory: "+home)
	waitForRootText(t, tester, "Directory path")
	if err := tester.Click("Directory path"); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type(home)
	if err := tester.Click("Go to path"); err != nil {
		t.Fatal(err)
	}
	if err := waitManageAsyncCompletion(t, completions, "browse"); err != nil {
		t.Fatalf("path browse wrapper failed: %v", err)
	}
	waitForRootText(t, tester, "Open directory fresh-game")
	if err := tester.Click("Open directory fresh-game"); err != nil {
		t.Fatal(err)
	}
	if err := waitManageAsyncCompletion(t, completions, "browse"); err != nil {
		t.Fatalf("directory navigation wrapper failed: %v", err)
	}
	waitForRootText(t, tester, "Open directory SPT")
	if err := tester.Click("Select this directory"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Library name"); err != nil {
		t.Fatal(err)
	}
	tester.Type("Fresh picker library")
	if installedManageState.GameRoot != gameRoot {
		t.Fatalf("picker selected %q, want %q", installedManageState.GameRoot, gameRoot)
	}
	if err := tester.Click("Create library"); err != nil {
		t.Fatal(err)
	}
	var created createBackendResult
	select {
	case created = <-backend.results:
	case <-time.After(5 * time.Second):
		t.Fatal("Manage Create did not reach the real desktop backend")
	}
	completionErr := waitManageAsyncCompletion(t, completions, "create")
	if created.err != nil {
		t.Fatalf("single real Manage Create action failed, without retry: %v (wrapper completion error: %v)", created.err, completionErr)
	}
	if completionErr != nil {
		t.Fatalf("Manage Create wrapper returned an error: %v", completionErr)
	}
	if backend.calls.Load() != 1 {
		t.Fatalf("real Manage Create backend calls = %d, want exactly one", backend.calls.Load())
	}
	if created.workspace == nil {
		t.Fatal("real Manage Create returned no workspace")
	}
	if created.input.GameRoot != gameRoot || created.input.Name == nil || *created.input.Name != "Fresh picker library" {
		t.Fatalf("single UI Create input = %+v; want path %q and entered name", created.input, gameRoot)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		current := bus.SessionState().Workspace()
		if current != nil {
			for _, entry := range current.Libraries {
				if entry.Summary != nil && entry.Summary.GameRoot == gameRoot && entry.Summary.Name == "Fresh picker library" &&
					tester.HasText("Fresh picker library") && tester.HasText(gameRoot) && !tester.HasText("Create a library") {
					return
				}
			}
		}
		runtime.Gosched()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("real Manage Create did not complete in the root session; backend=%+v session=%+v texts=%q", created.workspace.Libraries, bus.SessionState().Workspace(), tester.Texts())
}

type createBackendResult struct {
	input     models.CreateLibraryInput
	workspace *models.LibraryWorkspace
	err       error
}

type manageAsyncCompletion struct {
	operation string
	err       error
}

func waitManageAsyncCompletion(t *testing.T, completions <-chan manageAsyncCompletion, operation string) error {
	t.Helper()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case completion := <-completions:
		if completion.operation != operation {
			t.Fatalf("Manage async completion operation = %q, want %q", completion.operation, operation)
		}
		return completion.err
	case <-timer.C:
		t.Fatalf("timed out waiting for Manage %s wrapper completion", operation)
		return nil
	}
}

type recordingCreateBackend struct {
	uiapp.Backend
	results chan createBackendResult
	calls   atomic.Int32
}

func (b *recordingCreateBackend) CreateLibrary(input models.CreateLibraryInput) (*models.LibraryWorkspace, error) {
	b.calls.Add(1)
	workspace, err := b.Backend.CreateLibrary(input)
	b.results <- createBackendResult{input: input, workspace: workspace, err: err}
	return workspace, err
}
