package backend

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/backend/deployment"
	"github.com/martes/modkeeper/backend/linker"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/spt"
	"github.com/martes/modkeeper/backend/testenv"
)

func TestSharedDirectorySymlinkAppSync(t *testing.T) {
	testSharedDirectorySymlinkAppSync(t)
}

func testSharedDirectorySymlinkAppSync(t *testing.T) {
	t.Helper()
	env := testenv.New(t)
	libraryRoot := filepath.Join(env.Root, "shared-directory-library")
	configPath := filepath.Join(env.Root, "config.toml")
	rules, err := spt.Discover(env.GameRoot)
	if err != nil {
		t.Fatal(err)
	}
	layout := deployment.Layout{GameRoot: env.GameRoot, LibraryRoot: libraryRoot, Rules: rules}
	t.Cleanup(func() {
		if err := deployment.ReleaseLibraryPins(layout); err != nil {
			t.Error(err)
		}
	})
	const (
		gameDir   = "EscapeFromTarkov_Data/Managed"
		clientDir = "BepInEx/plugins/SharedFixture"
		serverDir = "SPT/user/mods/SharedFixture"
	)
	originals := map[string]string{
		gameDir + "/game-owned.dll":  "original game data",
		clientDir + "/generated.cfg": "locally generated settings",
		serverDir + "/save.json":     "untracked saved data",
	}
	payloads := map[string]string{
		gameDir + "/mod-owned.dll": "managed game-data payload",
		clientDir + "/client.dll":  "managed client payload",
		serverDir + "/server.dll":  "managed server payload",
	}
	testenv.WriteTree(t, env.GameRoot, originals)
	dirIDs := map[string]os.FileInfo{}
	for _, rel := range []string{"EscapeFromTarkov_Data", gameDir, clientDir, serverDir} {
		info, err := os.Lstat(filepath.Join(env.GameRoot, rel))
		if err != nil || !info.IsDir() {
			t.Fatalf("create initial directory %s: %v", rel, err)
		}
		dirIDs[rel] = info
	}

	open := func() *App {
		t.Helper()
		app := NewAppAt(configPath)
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		if err := app.Library.WaitForInitialLoad(); err != nil {
			t.Fatal(err)
		}
		return app
	}
	app := open()
	workspace, err := app.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &libraryRoot})
	if err != nil || workspace == nil || workspace.ActiveLibraryID == nil {
		t.Fatalf("create disposable library = %+v, %v", workspace, err)
	}
	id := *workspace.ActiveLibraryID
	archive := filepath.Join(env.Root, "shared-fixture.zip")
	writeSharedSymlinkFixtureArchive(t, archive, payloads)
	result, err := app.InstallModArchives(models.InstallModArchivesInput{
		TaskID: "install-shared", LibraryID: id, ArchivePaths: []string{archive},
	})
	if err != nil || result == nil || !result.Accepted {
		t.Fatalf("install shared fixture = %+v, %v", result, err)
	}
	app.Library.Wait()
	workspace, err = app.GetLibraryWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	mods := workspace.ModsByLibraryID[id]
	if len(mods) != 1 {
		t.Fatalf("expected one installed fixture: %+v", mods)
	}
	modIDs := []string{mods[0].ID}
	if _, err := app.BulkUpdateMods(models.BulkUpdateModsInput{LibraryID: id, ModIDs: modIDs, Action: models.BulkActionEnable}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SetDeploymentPolicy(models.SetDeploymentPolicyInput{
		LibraryID: id, TargetRuntime: models.TargetWindows, DeploymentMethod: models.DeploymentMethodLink,
	}); err != nil {
		t.Fatal(err)
	}

	sync := func(app *App, taskID string) {
		t.Helper()
		var terminal *models.WorkspaceEvent
		app.Library.SetEventSenders(nil, func(event models.WorkspaceEvent) error {
			if event.Type == models.WorkspaceEventSyncCompleted && event.TaskID == taskID {
				terminal = &event
			}
			return nil
		})
		accepted, err := app.SyncMods(models.SyncModsInput{TaskID: taskID, LibraryID: id})
		if err != nil || accepted == nil || !accepted.Accepted {
			t.Fatalf("%s acceptance = %+v, %v", taskID, accepted, err)
		}
		app.Library.Wait()
		if terminal == nil || terminal.Status != models.SyncSuccess || terminal.Cause != "" {
			t.Fatalf("%s terminal event = %+v", taskID, terminal)
		}
		if failures, ok := terminal.Failures.([]models.ModFailure); !ok || len(failures) != 0 {
			t.Fatalf("%s mod failures = %#v", taskID, terminal.Failures)
		}
	}
	assertTree := func(deployed bool) {
		t.Helper()
		for rel, before := range dirIDs {
			path := filepath.Join(env.GameRoot, rel)
			info, err := os.Lstat(path)
			if err != nil || !info.IsDir() || !os.SameFile(before, info) {
				t.Fatalf("shared directory %s was not preserved as the original real directory: %v", rel, err)
			}
		}
		read := func(path, want string) {
			t.Helper()
			if got, err := os.ReadFile(path); err != nil || string(got) != want {
				t.Fatalf("read %s = %q, %v, want %q", path, got, err, want)
			}
		}
		for rel, want := range originals {
			read(filepath.Join(env.GameRoot, rel), want)
		}
		for rel, want := range payloads {
			target, source := filepath.Join(env.GameRoot, rel), filepath.Join(libraryRoot, "mods", mods[0].ID, rel)
			read(source, want)
			if !deployed {
				if _, err := os.Lstat(target); !os.IsNotExist(err) {
					t.Fatalf("expected undeployed %s to be absent, got %v", rel, err)
				}
				continue
			}
			if info, err := os.Lstat(target); err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("%s is not a file symlink: %v, %v", rel, info, err)
			}
			if info, err := os.Stat(target); err != nil || !info.Mode().IsRegular() {
				t.Fatalf("%s does not resolve to a regular file: %v, %v", rel, info, err)
			}
			resolved, err := filepath.EvalSymlinks(target)
			if err != nil {
				t.Fatal(err)
			}
			gotInfo, err := os.Stat(resolved)
			if err != nil {
				t.Fatal(err)
			}
			sourceInfo, err := os.Stat(source)
			if err != nil || !os.SameFile(gotInfo, sourceInfo) {
				t.Fatalf("%s links to %s instead of %s (%v)", rel, resolved, source, err)
			}
			read(target, want)
		}
		state, err := deployment.LoadState(layout)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]int{}
		for _, artifact := range state.Artifacts {
			rel := filepath.ToSlash(artifact.Target)
			if _, wanted := payloads[rel]; wanted {
				got[rel]++
				if want := filepath.Join("mods", mods[0].ID, rel); artifact.Kind != linker.Symlink || filepath.Clean(artifact.Source) != want {
					t.Fatalf("tracked artifact = %+v, want a file symlink from %s", artifact, want)
				}
			} else if _, shared := dirIDs[rel]; shared {
				t.Fatalf("shared directory recorded as a managed artifact: %s", rel)
			}
		}
		if deployed {
			for rel := range payloads {
				if got[rel] != 1 {
					t.Fatalf("expected exactly one artifact for %s, got %d", rel, got[rel])
				}
			}
		} else if len(state.Artifacts) != 0 {
			t.Fatalf("undeployment left tracked artifacts: %v", state.Artifacts)
		}
		if len(state.CreatedDirs) != 0 {
			t.Fatalf("pre-existing shared directories were adopted: %v", state.CreatedDirs)
		}
	}

	sync(app, "sync-shared")
	assertTree(true)
	stateBefore, err := os.ReadFile(layout.Paths().Deployment)
	if err != nil {
		t.Fatal(err)
	}
	sync(app, "resync-shared")
	assertTree(true)

	// Drop process-local deployment ownership before reopening the app, so
	// the next Sync must rely on persisted state and ownership receipts.
	if err := deployment.ReleaseLibraryPins(layout); err != nil {
		t.Fatal(err)
	}
	reopened := open()
	sync(reopened, "reopen-sync-shared")
	assertTree(true)
	stateAfter, err := os.ReadFile(layout.Paths().Deployment)
	if err != nil || string(stateBefore) != string(stateAfter) {
		t.Fatalf("unchanged Sync rewrote the recorded deployment: %v", err)
	}
	if _, err := reopened.PurgeDeployment(id); err != nil {
		t.Fatal(err)
	}
	assertTree(false)
	sync(reopened, "rebuild-shared-after-purge")
	assertTree(true)

	if _, err := reopened.BulkUpdateMods(models.BulkUpdateModsInput{LibraryID: id, ModIDs: modIDs, Action: models.BulkActionDisable}); err != nil {
		t.Fatal(err)
	}
	sync(reopened, "undeploy-shared")
	assertTree(false)
}

func writeSharedSymlinkFixtureArchive(t *testing.T, path string, files map[string]string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	for path, content := range files {
		entry, err := archive.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
