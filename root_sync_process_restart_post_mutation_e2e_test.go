//go:build e2e && !server

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func runProductionRootSyncPostMutationJourney(t *testing.T, fixture *testkit.Fixture, root, nonce, hookDir, libraryID, libraryRoot, gameRoot, modID, sourcePath, unrelatedSentinel string) {
	t.Helper()
	target := "SPT/user/mods/process-restart/content.txt"
	deployed := filepath.Join(fixture.Env.ServerMods, "process-restart", "content.txt")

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
	workspace := fixture.Workspace()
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
	child := startProductionRootSyncChild(t, root, nonce, "post-mutation-interrupt", hookDir)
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
	var manifest struct {
		IsDirty bool `toml:"isDirty"`
	}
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
	output, err := runProductionRootSyncChild(root, nonce, "post-mutation-retry", "")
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
