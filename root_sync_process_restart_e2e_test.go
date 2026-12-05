//go:build e2e && !server

package main

import (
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
	case "post-mutation-interrupt":
		productionRootSyncPostMutationInterruptChild(t)
		return
	case "post-mutation-retry":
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
	var gameRoot string
	libraryMatches := 0
	for _, entry := range workspace.Libraries {
		if entry.Summary != nil && entry.Summary.ID == libraryID {
			libraryMatches++
			libraryRoot = entry.Summary.LibraryRoot
			gameRoot = entry.Summary.GameRoot
		}
	}
	if libraryMatches != 1 || libraryRoot == "" || gameRoot == "" {
		t.Fatalf("active library %q has %d summaries or empty roots in workspace %+v", libraryID, libraryMatches, workspace.Libraries)
	}
	for label, path := range map[string]string{"library root": libraryRoot, "game root": gameRoot} {
		if !productionRootSyncPathWithin(root, path) {
			t.Fatalf("%s %q is outside disposable sandbox %q", label, path, root)
		}
	}
	var sourcePath string
	var modID string
	modMatches := 0
	for _, mod := range workspace.ModsByLibraryID[libraryID] {
		if mod.Name == "process-restart" {
			modMatches++
			modID = mod.ID
			if mod.InstalledPath != nil && *mod.InstalledPath != "" {
				installedPath := *mod.InstalledPath
				if !productionRootSyncPathWithin(root, installedPath) {
					t.Fatalf("installed mod path %q is outside disposable sandbox %q", installedPath, root)
				}
				sourcePath = filepath.Join(installedPath, "SPT", "user", "mods", "process-restart", "content.txt")
			}
		}
	}
	if modMatches != 1 || sourcePath == "" {
		t.Fatalf("expected one installed test mod with a nonempty path; matches=%d mods=%+v", modMatches, workspace.ModsByLibraryID[libraryID])
	}
	if contents, err := os.ReadFile(sourcePath); err != nil || string(contents) != "test archive" {
		t.Fatalf("initial library source bytes = %q, %v", contents, err)
	}
	hookDir := filepath.Join(root, "sync-hook")
	if err := os.MkdirAll(hookDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookDir, "pause-at"), []byte("pre-publication"), 0600); err != nil {
		t.Fatal(err)
	}

	child := startProductionRootSyncChild(t, root, nonce, "interrupt", hookDir)
	if !waitForProductionRootSyncMarker(filepath.Join(hookDir, "reached"), 15*time.Second) {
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

	target := "SPT/user/mods/process-restart/content.txt"
	token := assertProductionRootSyncInterruptedIntent(t, libraryRoot, gameRoot, []string{"SPT/user/mods/process-restart", target}, target)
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
	writeProductionRootSyncProof(t, root, libraryID)
	output, err := runProductionRootSyncChild(root, nonce, "retry", "")
	if err != nil {
		t.Fatalf("replacement production root Sync process: %v\n%s", err, output)
	}
	assertProductionRootSyncRetryState(t, libraryRoot, gameRoot, token, []string{target})
	if contents, err := os.ReadFile(deployed); err != nil || string(contents) != "test archive" {
		t.Fatalf("recovered deployed bytes = %q, %v", contents, err)
	}
	if contents, err := os.ReadFile(sourcePath); err != nil || string(contents) != "test archive" {
		t.Fatalf("library source bytes = %q, %v", contents, err)
	}
	if contents, err := os.ReadFile(unrelatedSentinel); err != nil || string(contents) != "leave this deployment alone" {
		t.Fatalf("unrelated deployed sentinel = %q, %v", contents, err)
	}

	// Seed a real deployed target, then persist the mod as disabled. The next
	// production-root Sync must remove the target before it saves deployment state.
	if _, err := fixture.App.SyncMods(models.SyncModsInput{TaskID: "seed-post-mutation", LibraryID: libraryID}); err != nil {
		t.Fatal(err)
	}
	fixture.App.Library.Wait()
	if _, err := os.Lstat(deployed); err != nil {
		t.Fatalf("seed deployment did not publish target before disable: %v", err)
	}
	if _, err := fixture.App.BulkUpdateMods(models.BulkUpdateModsInput{
		LibraryID: libraryID, ModIDs: []string{modID}, Action: models.BulkActionDisable,
	}); err != nil {
		t.Fatal(err)
	}
	workspace = fixture.Workspace()
	confirmedDisabled := false
	for _, mod := range workspace.ModsByLibraryID[libraryID] {
		if mod.ID == modID {
			confirmedDisabled = !mod.IsEnabled
		}
	}
	if !confirmedDisabled {
		t.Fatal("disabled mod state was not persisted before removal journey")
	}
	if err := os.Remove(filepath.Join(hookDir, "reached")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookDir, "pause-at"), []byte("pre-state-save"), 0600); err != nil {
		t.Fatal(err)
	}
	child = startProductionRootSyncChild(t, root, nonce, "post-mutation-interrupt", hookDir)
	if !waitForProductionRootSyncMarker(filepath.Join(hookDir, "reached"), 15*time.Second) {
		_ = child.cmd.Process.Kill()
		waitErr := child.cmd.Wait()
		output := child.output.String()
		child.cmd.Process = nil
		t.Fatalf("production root Sync did not reach post-mutation/pre-save boundary (wait=%v):\n%s", waitErr, output)
	}
	if _, err := os.Lstat(deployed); !os.IsNotExist(err) {
		_ = child.cmd.Process.Kill()
		_ = child.cmd.Wait()
		child.cmd.Process = nil
		t.Fatalf("post-mutation boundary reached before target removal (stat: %v)", err)
	}
	if err := child.cmd.Process.Kill(); err != nil {
		t.Fatalf("forcibly kill post-mutation Sync process: %v\n%s", err, child.output.String())
	}
	if err := child.cmd.Wait(); err == nil {
		t.Fatalf("post-mutation Sync process exited cleanly; expected forced termination:\n%s", child.output.String())
	}
	child.cmd.Process = nil
	removeToken := assertProductionRootSyncInterruptedIntent(t, libraryRoot, gameRoot, []string{"SPT/user/mods/process-restart", target}, "")
	if _, err := toml.DecodeFile(filepath.Join(libraryRoot, "manifest.toml"), &manifest); err != nil || !manifest.IsDirty {
		t.Fatalf("post-mutation interrupted manifest dirty=%t err=%v; want dirty", manifest.IsDirty, err)
	}
	if contents, err := os.ReadFile(sourcePath); err != nil || string(contents) != "test archive" {
		t.Fatalf("source bytes after interrupted removal = %q, %v", contents, err)
	}
	if contents, err := os.ReadFile(unrelatedSentinel); err != nil || string(contents) != "leave this deployment alone" {
		t.Fatalf("sentinel after interrupted removal = %q, %v", contents, err)
	}
	writeProductionRootSyncProof(t, root, libraryID)
	output, err = runProductionRootSyncChild(root, nonce, "post-mutation-retry", "")
	if err != nil {
		t.Fatalf("post-mutation replacement production root Sync: %v\n%s", err, output)
	}
	assertProductionRootSyncRetryState(t, libraryRoot, gameRoot, removeToken, nil)
	if _, err := os.Lstat(deployed); !os.IsNotExist(err) {
		t.Fatalf("retry recreated disabled target (stat: %v)", err)
	}
	if contents, err := os.ReadFile(sourcePath); err != nil || string(contents) != "test archive" {
		t.Fatalf("disabled mod source bytes = %q, %v", contents, err)
	}
	if contents, err := os.ReadFile(unrelatedSentinel); err != nil || string(contents) != "leave this deployment alone" {
		t.Fatalf("post-mutation unrelated sentinel = %q, %v", contents, err)
	}
}

type productionRootSyncChild struct {
	cmd    *exec.Cmd
	output synchronizedBuffer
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
	deadline := time.NewTimer(20 * time.Second)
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

func productionRootSyncPostMutationInterruptChild(t *testing.T) {
	root := os.Getenv(rootSyncRestartRootEnv)
	app := openProductionRootSyncApp(t, root)
	tester := newProductionRootSyncTester(t, app)
	if err := tester.Click("Sync"); err != nil {
		t.Fatal(err)
	}
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	for {
		tester.Frame()
		if _, err := os.Stat(filepath.Join(os.Getenv(rootSyncRestartHookEnv), "reached")); err == nil {
			select {}
		}
		select {
		case <-deadline.C:
			t.Fatal("real production root Sync did not reach post-mutation pre-state-save hook")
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
	var expected struct{ LibraryID string }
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
	results := map[string]models.WorkspaceEvent{}
	terminals := map[string]bool{}
	var gotResult, gotTerminal bool
	deadline := time.NewTimer(20 * time.Second)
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
				if value.TaskID == "" {
					t.Fatal("replacement Sync progress had an empty task ID")
				}
				if value.Stage == models.TaskStageTaskCompleted {
					terminals[value.TaskID] = true
				}
				if taskID == "" {
					taskID = value.TaskID
					progress = append(progress, value)
					gotTerminal = terminals[taskID]
					if result, ok := results[taskID]; ok {
						if result.Status != models.SyncSuccess {
							t.Fatalf("replacement Sync result = %q", result.Status)
						}
						gotResult = true
					}
					continue
				}
				if value.TaskID == taskID {
					progress = append(progress, value)
					if value.Stage == models.TaskStageTaskCompleted {
						gotTerminal = true
					}
				}
			}
			if event.Kind == uiapp.EventWorkspace {
				var value models.WorkspaceEvent
				if err := json.Unmarshal(event.Data, &value); err != nil {
					t.Fatal(err)
				}
				if value.Type == models.WorkspaceEventSyncCompleted && value.LibraryID == expected.LibraryID {
					results[value.TaskID] = value
					if taskID == "" {
						continue
					}
					if value.TaskID != taskID {
						continue
					}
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

func writeProductionRootSyncProof(t *testing.T, root, libraryID string) {
	t.Helper()
	data, err := json.Marshal(struct{ LibraryID string }{libraryID})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "restart-proof"), data, 0600); err != nil {
		t.Fatal(err)
	}
}
