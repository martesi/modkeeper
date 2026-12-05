//go:build e2e && !server

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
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
	"github.com/martes/modkeeper/backend/deployment"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	rootSyncRestartChildEnv = "MODKEEPER_E2E_ROOT_SYNC_RESTART_CHILD"
	rootSyncRestartRootEnv  = "MODKEEPER_E2E_ROOT_SYNC_RESTART_ROOT"
	rootSyncRestartNonceEnv = "MODKEEPER_E2E_ROOT_SYNC_RESTART_NONCE"
	rootSyncRestartHookEnv  = "MODKEEPER_E2E_SYNC_HOOK_DIR"
)

// TestHeadlessProductionDesktopRootSyncRecoversAfterProcessKill uses the
// actual desktop screen composition and real desktop backend in both children.
// Its parent owns the fixture and checks durable state between processes.
func TestHeadlessProductionDesktopRootSyncRecoversAfterProcessKill(t *testing.T) {
	switch os.Getenv(rootSyncRestartChildEnv) {
	case "interrupt":
		productionRootSyncInterruptChild(t)
		return
	case "retry":
		productionRootSyncRetryChild(t)
		return
	}

	root := t.TempDir()
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(proof)
	if err := os.WriteFile(filepath.Join(root, ".root-sync-process-restart-sandbox"), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"home", "config", "data", "cache", "tmp", "task-state"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatalf("create disposable child directory %s: %v", dir, err)
		}
	}
	fixture := testkit.NewFixtureAt(t, filepath.Join(root, "fixture"))
	archive := fixture.WriteArchive("process-restart", "content.txt")
	fixture.InstallArchives(archive)
	unrelatedSentinel := filepath.Join(fixture.Env.ServerMods, "unrelated-sentinel", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(unrelatedSentinel), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unrelatedSentinel, []byte("leave this deployment alone"), 0600); err != nil {
		t.Fatal(err)
	}
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	libraryID := *workspace.ActiveLibraryID
	var libraryRoot string
	for _, entry := range workspace.Libraries {
		if entry.Summary != nil && entry.Summary.ID == libraryID {
			libraryRoot = entry.Summary.LibraryRoot
			break
		}
	}
	if libraryRoot == "" {
		t.Fatalf("active library %q has no root in workspace %+v", libraryID, workspace.Libraries)
	}
	var sourcePath string
	for _, mod := range workspace.ModsByLibraryID[libraryID] {
		if mod.Name == "process-restart" && mod.InstalledPath != nil {
			sourcePath = filepath.Join(*mod.InstalledPath, "SPT", "user", "mods", "process-restart", "content.txt")
			break
		}
	}
	if sourcePath == "" {
		t.Fatalf("installed test mod has no source path in workspace: %+v", workspace.ModsByLibraryID[libraryID])
	}
	hookDir := filepath.Join(root, "sync-hook")
	if err := os.MkdirAll(hookDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookDir, "pause-at"), []byte("pre-publication"), 0600); err != nil {
		t.Fatal(err)
	}

	child := startProductionRootSyncChild(t, root, nonce, "interrupt", hookDir)
	if !waitForProductionRootSyncMarker(filepath.Join(hookDir, "reached"), 10*time.Second) {
		_ = child.cmd.Process.Kill()
		waitErr := child.cmd.Wait()
		output := child.output.String()
		child.cmd.Process = nil
		t.Fatalf("production root Sync did not reach pre-publication boundary (wait=%v):\n%s", waitErr, output)
	}
	if err := child.cmd.Process.Kill(); err != nil {
		t.Fatalf("forcibly kill interrupted Sync process: %v\n%s", err, child.output.String())
	}
	if err := child.cmd.Wait(); err == nil {
		t.Fatalf("interrupted Sync process exited cleanly; expected forced termination:\n%s", child.output.String())
	}
	child.cmd.Process = nil

	intentPath := deployment.Layout{LibraryRoot: libraryRoot}.Paths().SyncIntent
	token := assertProductionRootSyncInterruptedIntent(t, intentPath)
	var manifest struct {
		IsDirty bool `toml:"isDirty"`
	}
	if _, err := toml.DecodeFile(filepath.Join(libraryRoot, "manifest.toml"), &manifest); err != nil {
		t.Fatalf("read interrupted manifest: %v", err)
	}
	if !manifest.IsDirty {
		t.Fatal("interrupted Sync did not preserve dirty manifest")
	}
	deployed := filepath.Join(fixture.Env.ServerMods, "process-restart", "content.txt")
	if _, err := os.Lstat(deployed); !os.IsNotExist(err) {
		t.Fatalf("pre-publication interruption published destination data (stat: %v)", err)
	}
	writeProductionRootSyncProof(t, root, token, libraryID)
	output, err := runProductionRootSyncChild(root, nonce, "retry", "")
	if err != nil {
		t.Fatalf("replacement production root Sync process: %v\n%s", err, output)
	}
	assertProductionRootSyncIntentCompleted(t, intentPath, token)
	if contents, err := os.ReadFile(deployed); err != nil || string(contents) != "test archive" {
		t.Fatalf("recovered deployed bytes = %q, %v", contents, err)
	}
	if contents, err := os.ReadFile(sourcePath); err != nil || string(contents) != "test archive" {
		t.Fatalf("library source bytes = %q, %v", contents, err)
	}
	if contents, err := os.ReadFile(unrelatedSentinel); err != nil || string(contents) != "leave this deployment alone" {
		t.Fatalf("unrelated deployed sentinel = %q, %v", contents, err)
	}
}

type productionRootSyncChild struct {
	cmd    *exec.Cmd
	output bytes.Buffer
}

func startProductionRootSyncChild(t *testing.T, root, nonce, mode, hookDir string) *productionRootSyncChild {
	t.Helper()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "-test.run=^TestHeadlessProductionDesktopRootSyncRecoversAfterProcessKill$", "-test.count=1")
	child := &productionRootSyncChild{cmd: cmd}
	cmd.Stdout, cmd.Stderr = &child.output, &child.output
	cmd.Dir = root
	cmd.Env = productionRootSyncEnvironment(root, nonce, mode, hookDir)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s production root Sync child: %v\n%s", mode, err, child.output.String())
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return child
}

func runProductionRootSyncChild(root, nonce, mode, hookDir string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopRootSyncRecoversAfterProcessKill$", "-test.count=1")
	cmd.Dir = root
	cmd.Env = productionRootSyncEnvironment(root, nonce, mode, hookDir)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return output, fmt.Errorf("replacement process exceeded 30 second bound: %w", ctx.Err())
	}
	return output, err
}

func productionRootSyncEnvironment(root, nonce, mode, hookDir string) []string {
	env := make([]string, 0, len(os.Environ())+12)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case rootSyncRestartChildEnv, rootSyncRestartRootEnv, rootSyncRestartNonceEnv, rootSyncRestartHookEnv,
			"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMPDIR", "TMP", "TEMP":
			continue
		}
		env = append(env, entry)
	}
	home := filepath.Join(root, "home")
	env = append(env,
		"HOME="+home, "USERPROFILE="+home,
		"XDG_CONFIG_HOME="+filepath.Join(root, "config"),
		"XDG_DATA_HOME="+filepath.Join(root, "data"),
		"XDG_CACHE_HOME="+filepath.Join(root, "cache"),
		"TMPDIR="+filepath.Join(root, "tmp"), "TMP="+filepath.Join(root, "tmp"), "TEMP="+filepath.Join(root, "tmp"),
		rootSyncRestartChildEnv+"="+mode, rootSyncRestartRootEnv+"="+root, rootSyncRestartNonceEnv+"="+nonce,
	)
	if hookDir != "" {
		env = append(env, rootSyncRestartHookEnv+"="+hookDir)
	}
	return env
}

func productionRootSyncInterruptChild(t *testing.T) {
	root := os.Getenv(rootSyncRestartRootEnv)
	app := openProductionRootSyncApp(t, root)
	tester := newProductionRootSyncTester(t, app)
	if err := tester.Click("Sync"); err != nil {
		t.Fatal(err)
	}
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for {
		tester.Frame()
		if _, err := os.Stat(filepath.Join(os.Getenv(rootSyncRestartHookEnv), "reached")); err == nil {
			select {}
		}
		select {
		case <-deadline.C:
			t.Fatal("real production root Sync did not reach the parent-controlled hook")
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func productionRootSyncRetryChild(t *testing.T) {
	root := os.Getenv(rootSyncRestartRootEnv)
	proof, err := os.ReadFile(filepath.Join(root, "restart-proof"))
	if err != nil {
		t.Fatal(err)
	}
	var expected struct{ Token, LibraryID string }
	if err := json.Unmarshal(proof, &expected); err != nil {
		t.Fatal(err)
	}
	app := openProductionRootSyncApp(t, root)
	tester := newProductionRootSyncTester(t, app)
	subscription := app.bus.Subscribe()
	defer subscription.Close()
	if err := tester.Click("Sync"); err != nil {
		t.Fatal(err)
	}
	taskID := ""
	var progress []models.TaskProgressEvent
	var gotResult, gotTerminal bool
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	for !gotResult || !gotTerminal {
		tester.Frame()
		select {
		case event := <-subscription.Events():
			if event.Kind == uiapp.EventProgress {
				var value models.TaskProgressEvent
				if err := json.Unmarshal(event.Data, &value); err != nil {
					t.Fatal(err)
				}
				if value.Operation != models.TaskOperationSync || value.LibraryID != expected.LibraryID {
					continue
				}
				if taskID == "" {
					taskID = value.TaskID
				}
				if value.TaskID == taskID {
					progress = append(progress, value)
					gotTerminal = value.Stage == models.TaskStageTaskCompleted
				}
			}
			if event.Kind == uiapp.EventWorkspace {
				var value models.WorkspaceEvent
				if err := json.Unmarshal(event.Data, &value); err != nil {
					t.Fatal(err)
				}
				if taskID != "" && value.Type == models.WorkspaceEventSyncCompleted && value.TaskID == taskID {
					if value.Status != models.SyncSuccess {
						t.Fatalf("replacement Sync result = %q", value.Status)
					}
					gotResult = true
				}
			}
		case <-deadline.C:
			t.Fatalf("replacement production root Sync did not complete; progress=%+v", progress)
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}
	if len(progress) < 3 {
		t.Fatalf("replacement root emitted too few real Sync progress events: %+v", progress)
	}
}

type productionRootSyncApp struct {
	app       *backend.App
	bus       *uiapp.EventBus
	uiBackend uiapp.Backend
}

func openProductionRootSyncApp(t *testing.T, root string) productionRootSyncApp {
	t.Helper()
	if root == "" {
		t.Fatal("Sync child has no parent-owned fixture root")
	}
	if !filepath.IsAbs(root) {
		t.Fatalf("Sync child root must be absolute, got %q", root)
	}
	marker, err := os.ReadFile(filepath.Join(root, ".root-sync-process-restart-sandbox"))
	if err != nil || os.Getenv(rootSyncRestartNonceEnv) == "" || string(marker) != os.Getenv(rootSyncRestartNonceEnv) {
		t.Fatalf("Sync child has no parent-owned disposable sandbox proof: %v", err)
	}
	app := backend.NewAppAt(filepath.Join(root, "fixture", "config", "config.toml"))
	if app.InitErr != nil {
		t.Fatal(app.InitErr)
	}
	bus := uiapp.NewEventBus()
	uiBackend := uiapp.NewDesktopBackend(app, bus)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	if err := app.Library.WaitForInitialLoad(); err != nil {
		t.Fatal(err)
	}
	desktopTaskStateDir = filepath.Join(root, "task-state")
	return productionRootSyncApp{app: app, bus: bus, uiBackend: uiBackend}
}

func newProductionRootSyncTester(t *testing.T, app productionRootSyncApp) *ui.Tester {
	t.Helper()
	uiapp.RegisterRootScreens(desktopRootScreens)
	tester := ui.NewTester(RootView(app.uiBackend, app.bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, app.bus)
	return tester
}

func waitForProductionRootSyncMarker(path string, timeout time.Duration) bool {
	deadline := time.NewTimer(timeout)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer deadline.Stop()
	defer ticker.Stop()
	for {
		if _, err := os.Stat(path); err == nil {
			return true
		} else if !os.IsNotExist(err) {
			return false
		}
		select {
		case <-deadline.C:
			return false
		case <-ticker.C:
		}
	}
}

func assertProductionRootSyncInterruptedIntent(t *testing.T, path string) string {
	t.Helper()
	var journal struct {
		Records []struct {
			Token     string `toml:"token"`
			Completed bool   `toml:"completed"`
			Targets   []struct {
				Path string `toml:"path"`
			} `toml:"targets"`
		} `toml:"records"`
	}
	if _, err := toml.DecodeFile(path, &journal); err != nil {
		t.Fatalf("read interrupted Sync intent: %v", err)
	}
	var token string
	for _, record := range journal.Records {
		if record.Token == "" || record.Completed || len(record.Targets) == 0 {
			t.Fatalf("unexpected interrupted Sync intent record: %+v", record)
		}
		for _, target := range record.Targets {
			if strings.Contains(filepath.ToSlash(target.Path), "/process-restart/") {
				token = record.Token
			}
		}
	}
	if token == "" {
		t.Fatalf("interrupted Sync intent did not describe the test target: %+v", journal.Records)
	}
	return token
}

func writeProductionRootSyncProof(t *testing.T, root, token, libraryID string) {
	t.Helper()
	data, err := json.Marshal(struct{ Token, LibraryID string }{token, libraryID})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "restart-proof"), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func assertProductionRootSyncIntentCompleted(t *testing.T, path, token string) {
	t.Helper()
	var journal struct {
		Records []struct {
			Token     string `toml:"token"`
			Completed bool   `toml:"completed"`
		} `toml:"records"`
	}
	if _, err := toml.DecodeFile(path, &journal); err != nil {
		t.Fatal(err)
	}
	for _, record := range journal.Records {
		if record.Token == token && record.Completed {
			return
		}
	}
	t.Fatalf("retry did not complete original Sync token %q: %+v", token, journal.Records)
}
