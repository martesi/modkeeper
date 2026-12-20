//go:build windows

package backend

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/deployment"
	"github.com/martes/modkeeper/backend/models"
)

const (
	windowsLinkHelperEnv = "MODKEEPER_WINDOWS_LINK_HELPER"
	windowsLinkRootEnv   = "MODKEEPER_WINDOWS_LINK_ROOT"
	windowsLinkNonceEnv  = "MODKEEPER_WINDOWS_LINK_NONCE"
	windowsLinkFileEnv   = "MODKEEPER_WINDOWS_LINK_FILE"
	windowsLinkSourceEnv = "MODKEEPER_WINDOWS_LINK_SOURCE"
	windowsLinkDirEnv    = "MODKEEPER_WINDOWS_LINK_DIR"
	windowsLinkDirSrcEnv = "MODKEEPER_WINDOWS_LINK_DIR_SOURCE"
	windowsLinkSentinel  = "parent-owned native Windows link proof sentinel"
	windowsLinkFileBytes = "native Windows file-link payload"
	windowsLinkDirBytes  = "native Windows directory-link payload"
)

func TestWindowsLinkConsumerProof(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Fatal("this proof must run on the real native Windows host")
	}

	tempBase := os.TempDir()
	if err := windowsRequireNoReparseThrough(tempBase); err != nil {
		t.Fatalf("inspect native temp-root ancestors before fixture creation: %v", err)
	}
	tempBase, err := filepath.Abs(tempBase)
	if err != nil {
		t.Fatalf("resolve native temp root before fixture creation: %v", err)
	}
	t.Run("preexisting_shared_directories", testSharedDirectorySymlinkAppSync)

	proof := make([]byte, 24)
	if _, err := rand.Read(proof); err != nil {
		t.Fatalf("generate fixture ownership nonce before creation: %v", err)
	}
	nonce := hex.EncodeToString(proof)
	root, err := os.MkdirTemp(tempBase, "modkeeper-windows-link-proof-")
	if err != nil {
		t.Fatalf("create private Windows fixture root: %v", err)
	}
	if err := windowsRequireOwnedRoot(root, nonce, false); err != nil {
		t.Fatalf("validate newly created private Windows fixture root: %v", err)
	}
	marker := filepath.Join(root, ".windows-link-proof-nonce")
	sentinel := filepath.Join(root, "parent-sentinel.txt")
	gameRoot := filepath.Join(root, "game")
	libraryRoot := filepath.Join(gameRoot, ".mod_keeper")
	configPath := filepath.Join(root, "config", "Modkeeper", "config.toml")
	archiveRoot := filepath.Join(root, "archives")
	layout := deployment.Layout{LibraryRoot: libraryRoot, GameRoot: gameRoot}
	fixtureReady := false
	proofCompleted := false
	syncCompleted := false
	markerReady := false
	sentinelReady := false
	t.Cleanup(func() {
		if markerReady {
			if err := windowsRequireOwnedRoot(root, nonce, true); err != nil {
				t.Errorf("refuse fixture cleanup because root ownership proof failed: %v", err)
				return
			}
		} else if err := windowsRequireOwnedRoot(root, nonce, false); err != nil {
			t.Errorf("refuse initial fixture cleanup because created root is not a real directory: %v", err)
			return
		}
		if sentinelReady {
			if err := windowsAssertSentinel(sentinel); err != nil {
				t.Errorf("refuse fixture cleanup because parent sentinel changed: %v", err)
				return
			}
		}
		if fixtureReady && !proofCompleted {
			t.Logf("preserving nonce-owned Windows fixture for recovery review: %s", root)
			return
		}
		if fixtureReady {
			checkRecovery := windowsAssertEmptyRecoveryInputs
			if syncCompleted {
				checkRecovery = windowsAssertCompletedSyncRecoveryState
			}
			if err := checkRecovery(layout); err != nil {
				t.Errorf("preserve private fixture because recovery inputs remain: %v", err)
				return
			}
			if err := deployment.ReleaseLibraryPins(layout); err != nil {
				t.Errorf("preserve private fixture because deployment pins could not be released: %v", err)
				return
			}
			if err := checkRecovery(layout); err != nil {
				t.Errorf("preserve private fixture because recovery state changed while releasing pins: %v", err)
				return
			}
		}
		if err := os.RemoveAll(root); err != nil {
			t.Errorf("remove only nonce-validated private fixture after all child processes exited: %v", err)
		}
	})
	for _, path := range []string{marker, sentinel, gameRoot, libraryRoot, configPath, archiveRoot} {
		if err := windowsRequireFreshOwnedPath(root, path); err != nil {
			t.Fatalf("fixture path preflight for %q before writes: %v", path, err)
		}
	}
	if err := os.WriteFile(marker, []byte(nonce), 0600); err != nil {
		t.Fatalf("write parent-owned nonce marker: %v", err)
	}
	markerReady = true
	if err := os.WriteFile(sentinel, []byte(windowsLinkSentinel), 0600); err != nil {
		t.Fatalf("write parent-owned sentinel: %v", err)
	}
	sentinelReady = true

	for _, path := range []string{
		filepath.Join(gameRoot, "SPT", "user", "sptRegistry"),
		filepath.Join(gameRoot, "BepInEx"),
		archiveRoot,
		filepath.Dir(configPath),
	} {
		if err := windowsRequireOwnedPathAncestors(root, path); err != nil {
			t.Fatalf("fixture directory containment before creation %q: %v", path, err)
		}
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatalf("create fixture directory %q: %v", path, err)
		}
	}
	for path, data := range map[string][]byte{
		filepath.Join(gameRoot, "SPT", "SPT.Server.exe"):                       []byte("private SPT server fixture"),
		filepath.Join(gameRoot, "SPT", "user", "sptRegistry", "registry.json"): []byte(`{"SPT_Version":"SPT 4.0.11 - 278e72"}`),
		filepath.Join(gameRoot, "EscapeFromTarkov.exe"):                        []byte("private game fixture"),
	} {
		if err := windowsRequireFreshOwnedPath(root, path); err != nil {
			t.Fatalf("game fixture file preflight for %q: %v", path, err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatalf("write private game fixture file %q: %v", path, err)
		}
	}
	if err := windowsRequireOwnedRoot(root, nonce, true); err != nil {
		t.Fatalf("revalidate fixture before real backend construction: %v", err)
	}
	if err := windowsRequireNoReparseTree(root); err != nil {
		t.Fatalf("reject reparse points anywhere in private fixture before backend construction: %v", err)
	}
	if err := windowsRequireFreshOwnedPath(root, configPath); err != nil {
		t.Fatalf("config path preflight before real backend construction: %v", err)
	}
	if err := windowsRequireFreshOwnedPath(root, libraryRoot); err != nil {
		t.Fatalf("library path preflight before real backend construction: %v", err)
	}

	app := NewAppAt(configPath)
	if app.InitErr != nil {
		t.Fatalf("construct real backend at private config path: %v", app.InitErr)
	}
	if app.Library.Store.Config.AppState.ActiveLibraryID != nil || len(app.Library.Store.Config.KnownLibraries) != 0 {
		t.Fatalf("fresh real backend config unexpectedly contains a library: %+v", app.Library.Store.Config)
	}
	if err := windowsRequireNoReparseTree(root); err != nil {
		t.Fatalf("validate fixture paths immediately before initial Start: %v", err)
	}
	if err := app.Start(); err != nil {
		t.Fatalf("start real backend with no active library or recovery path: %v", err)
	}
	workspace, err := app.GetLibraryWorkspace()
	if err != nil || workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 {
		t.Fatalf("fresh real backend workspace = %+v, %v; want empty", workspace, err)
	}
	if err := windowsRequireFreshOwnedPath(root, libraryRoot); err != nil {
		t.Fatalf("library path preflight before real CreateLibrary API: %v", err)
	}
	if err := windowsRequireNoReparseTree(root); err != nil {
		t.Fatalf("validate exact empty-backend fixture before initial Start: %v", err)
	}
	fixtureReady = true
	created, err := app.CreateLibrary(models.CreateLibraryInput{GameRoot: gameRoot, LibraryRoot: &libraryRoot})
	if err != nil {
		t.Fatalf("real CreateLibrary API: %v", err)
	}
	if created.ActiveLibraryID == nil || len(created.Libraries) != 1 || created.Libraries[0].Summary == nil {
		t.Fatalf("real CreateLibrary workspace = %+v", created)
	}
	libraryID := *created.ActiveLibraryID
	if got := created.Libraries[0].Summary.LibraryRoot; !windowsSamePath(got, libraryRoot) {
		t.Fatalf("created library root = %q, want exact private root %q", got, libraryRoot)
	}
	if err := windowsAssertOwnedLibraryRoots(root, nonce, configPath, gameRoot, libraryRoot); err != nil {
		t.Fatalf("validate exact real backend roots after CreateLibrary: %v", err)
	}
	if err := windowsAssertEmptyRecoveryInputs(layout); err != nil {
		t.Fatalf("new library recovery inputs are not empty: %v", err)
	}
	if err := windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot, layout, false); err != nil {
		t.Fatalf("preflight real library before reading manifest for escape regression: %v", err)
	}
	windowsAssertRejectsEscapingOwnedManifest(t, root, nonce, libraryRoot, gameRoot, layout, mustReadOwnedManifest(t, libraryRoot))
	windowsAssertEmptyJunctionRejected(t, root, nonce, layout)
	if err := windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot, layout, false); err != nil {
		t.Fatalf("validate complete real library fixture before archive writes: %v", err)
	}

	archives := []string{
		filepath.Join(archiveRoot, "shared-alpha.zip"),
		filepath.Join(archiveRoot, "shared-beta.zip"),
		filepath.Join(archiveRoot, "unique-directory.zip"),
	}
	archiveEntries := []map[string]string{
		{"BepInEx/plugins/Shared/alpha.dll": windowsLinkFileBytes},
		{"BepInEx/plugins/Shared/beta.dll": "second shared file-link claimant"},
		{"BepInEx/plugins/Unique/Nested/gamma.dll": windowsLinkDirBytes},
	}
	if err := windowsRequireOrdinaryDirectory(archiveRoot); err != nil {
		t.Fatalf("archive root must be an owned ordinary directory before writes: %v", err)
	}
	for i, archivePath := range archives {
		if err := windowsRequireFreshOwnedPath(root, archivePath); err != nil {
			t.Fatalf("archive path preflight for %q: %v", archivePath, err)
		}
		if err := windowsWriteModArchive(archivePath, archiveEntries[i]); err != nil {
			t.Fatalf("write owned test archive %q: %v", archivePath, err)
		}
	}
	if err := windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot, layout, false); err != nil {
		t.Fatalf("refuse archive install because owned roots or recovery inputs are unsafe: %v", err)
	}
	if err := windowsRequireOrdinaryDirectory(archiveRoot); err != nil {
		t.Fatalf("archive root is not an owned ordinary directory: %v", err)
	}
	for _, archivePath := range archives {
		if err := windowsRequireRegularFile(archivePath); err != nil {
			t.Fatalf("archive is not an owned regular file %q: %v", archivePath, err)
		}
	}
	accepted, err := app.InstallModArchives(models.InstallModArchivesInput{
		TaskID: "windows-link-fixture-install", LibraryID: libraryID, ArchivePaths: archives,
	})
	if err != nil || accepted == nil || !accepted.Accepted {
		t.Fatalf("real InstallModArchives acceptance = %+v, %v", accepted, err)
	}
	app.Library.Wait()
	workspace, err = app.GetLibraryWorkspace()
	if err != nil {
		t.Fatalf("read workspace after real archive install: %v", err)
	}
	installed := workspace.ModsByLibraryID[libraryID]
	if len(installed) != len(archives) {
		t.Fatalf("real archive install created %d mods, want %d: %+v", len(installed), len(archives), installed)
	}
	for _, mod := range installed {
		if !mod.IsEnabled {
			if err := windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot, layout, false); err != nil {
				t.Fatalf("refuse mod-enable operation with unsafe library paths: %v", err)
			}
			if _, err := app.BulkUpdateMods(models.BulkUpdateModsInput{
				LibraryID: libraryID, ModIDs: []string{mod.ID}, Action: models.BulkActionEnable,
			}); err != nil {
				t.Fatalf("enable installed real mod %q: %v", mod.ID, err)
			}
		}
	}
	workspace, err = app.GetLibraryWorkspace()
	if err != nil {
		t.Fatalf("read enabled fixture workspace: %v", err)
	}
	installed = workspace.ModsByLibraryID[libraryID]
	if len(installed) != len(archives) {
		t.Fatalf("enabled workspace mods = %d, want %d", len(installed), len(archives))
	}
	for _, mod := range installed {
		if !mod.IsEnabled {
			t.Fatalf("fixture mod %q is not enabled before Sync", mod.ID)
		}
	}
	if err := windowsAssertEmptyRecoveryInputs(layout); err != nil {
		t.Fatalf("install left recovery inputs before policy change: %v", err)
	}
	if err := windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot, layout, false); err != nil {
		t.Fatalf("revalidate all owned paths before policy save: %v", err)
	}

	policyInput := models.SetDeploymentPolicyInput{
		LibraryID: libraryID, TargetRuntime: models.TargetWindows, DeploymentMethod: models.DeploymentMethodLink,
	}
	updated, err := app.SetDeploymentPolicy(policyInput)
	if err != nil {
		t.Fatalf("real Windows/link deployment-policy API on native Windows host: %v", err)
	}
	windowsAssertWorkspacePolicy(t, updated, libraryID, libraryRoot, gameRoot)
	manifestPath := filepath.Join(libraryRoot, "manifest.toml")
	if err := windowsRequireRegularFile(manifestPath); err != nil {
		t.Fatalf("policy manifest must be an owned regular file before reading: %v", err)
	}
	policyBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read saved policy manifest: %v", err)
	}
	windowsAssertPersistedPolicy(t, policyBytes)
	if err := windowsAssertEmptyRecoveryInputs(layout); err != nil {
		t.Fatalf("policy save left recovery inputs before service reopen: %v", err)
	}
	if err := windowsAssertNoDeploymentState(layout); err != nil {
		t.Fatalf("unexpected deployment state before real service reopen: %v", err)
	}
	if err := windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot, layout, false); err != nil {
		t.Fatalf("policy save left unsafe paths before service reopen: %v", err)
	}
	if err := windowsRequireRegularFile(configPath); err != nil {
		t.Fatalf("persisted config must be an owned regular file before reading: %v", err)
	}
	configBytes, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read exact private app config before service reopen: %v", err)
	}
	if err := windowsAssertOwnedLibraryRoots(root, nonce, configPath, gameRoot, libraryRoot); err != nil {
		t.Fatalf("revalidate all exact roots before real service reopen: %v", err)
	}
	if err := windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot, layout, false); err != nil {
		t.Fatalf("refuse real service reopen because exact roots or recovery inputs are unsafe: %v", err)
	}

	reopened := NewAppAt(configPath)
	if reopened.InitErr != nil {
		t.Fatalf("construct reopened real backend at exact private config: %v", reopened.InitErr)
	}
	if reopened.Library.Store.Config.AppState.ActiveLibraryID == nil || *reopened.Library.Store.Config.AppState.ActiveLibraryID != libraryID {
		t.Fatalf("persisted active library before Start = %v, want %q", reopened.Library.Store.Config.AppState.ActiveLibraryID, libraryID)
	}
	if len(reopened.Library.Store.Config.KnownLibraries) != 1 {
		t.Fatalf("persisted config has %d known libraries before Start, want only the owned fixture library", len(reopened.Library.Store.Config.KnownLibraries))
	}
	persistedLibrary := reopened.Library.Store.Config.FindLibrary(libraryID)
	if persistedLibrary == nil || !windowsSamePath(persistedLibrary.LibraryRoot, libraryRoot) {
		t.Fatalf("persisted active library root before Start = %+v, want exact owned root %q", persistedLibrary, libraryRoot)
	}
	if err := windowsAssertEmptyRecoveryInputs(layout); err != nil {
		t.Fatalf("refuse real service reopen because recovery inputs are not empty: %v", err)
	}
	if err := windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot, layout, false); err != nil {
		t.Fatalf("revalidate exact preflight immediately before Start: %v", err)
	}
	sink := &windowsLinkProofSink{syncCompleted: make(chan models.WorkspaceEvent, 1)}
	reopened.Sink = sink
	if err := reopened.Start(); err != nil {
		t.Fatalf("Start reopened real backend after empty-recovery preflight: %v", err)
	}
	if err := reopened.Library.WaitForInitialLoad(); err != nil {
		t.Fatalf("wait for real service startup recovery: %v", err)
	}
	if err := windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot, layout, false); err != nil {
		t.Fatalf("reopened backend changed paths or recovery state before reads: %v", err)
	}
	reopenedWorkspace, err := reopened.GetLibraryWorkspace()
	if err != nil {
		t.Fatalf("read reopened real workspace: %v", err)
	}
	windowsAssertWorkspacePolicy(t, reopenedWorkspace, libraryID, libraryRoot, gameRoot)
	if err := windowsRequireRegularFile(manifestPath); err != nil {
		t.Fatalf("manifest after Start must remain an owned regular file: %v", err)
	}
	manifestAfterStart, err := os.ReadFile(manifestPath)
	if err != nil || !bytes.Equal(manifestAfterStart, policyBytes) {
		t.Fatalf("startup changed saved policy manifest: readErr=%v before=%q after=%q", err, policyBytes, manifestAfterStart)
	}
	configAfterStart, err := os.ReadFile(configPath)
	if err != nil || !bytes.Equal(configAfterStart, configBytes) {
		t.Fatalf("startup changed exact private config: readErr=%v before=%q after=%q", err, configBytes, configAfterStart)
	}
	if err := windowsAssertEmptyRecoveryInputs(layout); err != nil {
		t.Fatalf("safe empty-input startup unexpectedly changed recovery inputs: %v", err)
	}
	if err := windowsPreflightOwnedLibrary(root, nonce, configPath, gameRoot, libraryRoot, layout, false); err != nil {
		t.Fatalf("revalidate real paths and empty recovery state before Sync: %v", err)
	}

	accepted, err = reopened.SyncMods(models.SyncModsInput{TaskID: "windows-native-link-sync", LibraryID: libraryID})
	if err != nil || accepted == nil || !accepted.Accepted {
		t.Fatalf("real SyncMods acceptance = %+v, %v", accepted, err)
	}
	reopened.Library.Wait()
	syncResult := waitWindowsLinkSync(t, sink.syncCompleted)
	if syncResult.Status != models.SyncSuccess || syncResult.Cause != "" {
		t.Fatalf("real Sync terminal status/cause = %q/%q, want success/no cause", syncResult.Status, syncResult.Cause)
	}
	if failures, ok := syncResult.Failures.([]models.ModFailure); !ok || len(failures) != 0 {
		t.Fatalf("real Sync failures = %#v, want none", syncResult.Failures)
	}
	syncCompleted = true
	if err := windowsAssertCompletedSyncRecoveryState(layout); err != nil {
		t.Fatalf("real Sync completion journal or remaining recovery state is invalid: %v", err)
	}
	if err := windowsAssertOwnedLibraryRoots(root, nonce, configPath, gameRoot, libraryRoot); err != nil {
		t.Fatalf("revalidate all exact roots before link inspection: %v", err)
	}
	if err := windowsRequireNoReparseTree(filepath.Join(libraryRoot, "mods")); err != nil {
		t.Fatalf("installed source mods contain an unexpected reparse point: %v", err)
	}

	sharedModID := windowsFindSourceMod(t, libraryRoot, "BepInEx/plugins/Shared/alpha.dll", windowsLinkFileBytes)
	uniqueModID := windowsFindSourceMod(t, libraryRoot, "BepInEx/plugins/Unique/Nested/gamma.dll", windowsLinkDirBytes)
	fileLink := filepath.Join(gameRoot, "BepInEx", "plugins", "Shared", "alpha.dll")
	directoryLink := filepath.Join(gameRoot, "BepInEx", "plugins", "Unique")
	fileSource := filepath.Join(libraryRoot, "mods", sharedModID, "BepInEx", "plugins", "Shared", "alpha.dll")
	directorySource := filepath.Join(libraryRoot, "mods", uniqueModID, "BepInEx", "plugins", "Unique")
	windowsAssertLink(t, fileLink, fileSource, false)
	windowsAssertLink(t, directoryLink, directorySource, true)
	windowsAssertDeploymentArtifacts(t, layout, fileLink, fileSource, directoryLink, directorySource)
	if err := windowsAssertSentinel(sentinel); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWindowsLinkConsumerReadHelper$", "-test.count=1")
	command.Dir = root
	command.Env = windowsLinkHelperEnvironment(os.Environ(), map[string]string{
		windowsLinkHelperEnv: "1",
		windowsLinkRootEnv:   root,
		windowsLinkNonceEnv:  nonce,
		windowsLinkFileEnv:   fileLink,
		windowsLinkSourceEnv: fileSource,
		windowsLinkDirEnv:    directoryLink,
		windowsLinkDirSrcEnv: directorySource,
	})
	output, helperErr := command.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded native Windows link-reader child timed out after reaping: %v\n%s", ctx.Err(), output)
	}
	if helperErr != nil {
		t.Fatalf("separate native Windows process could not read through both deployed links: %v\n%s", helperErr, output)
	}
	if err := windowsAssertSentinel(sentinel); err != nil {
		t.Fatalf("parent sentinel after reaped link-reader process: %v", err)
	}
	if err := deployment.ReleaseLibraryPins(layout); err != nil {
		t.Fatalf("release only this private library's process-live deployment pins: %v", err)
	}
	if err := windowsAssertCompletedSyncRecoveryState(layout); err != nil {
		t.Fatalf("completed authenticated Sync journal did not remain valid after pin release: %v", err)
	}
	proofCompleted = true
}

func mustReadOwnedManifest(t *testing.T, libraryRoot string) []byte {
	t.Helper()
	path := filepath.Join(libraryRoot, "manifest.toml")
	if err := windowsRequireRegularFile(path); err != nil {
		t.Fatalf("manifest before adversarial path regression: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read owned manifest before adversarial path regression: %v", err)
	}
	return data
}

func TestWindowsLinkConsumerReadHelper(t *testing.T) {
	if os.Getenv(windowsLinkHelperEnv) != "1" {
		return
	}
	root := os.Getenv(windowsLinkRootEnv)
	nonce := os.Getenv(windowsLinkNonceEnv)
	if err := windowsRequireOwnedRoot(root, nonce, true); err != nil {
		t.Fatalf("child root/nonce proof: %v", err)
	}
	fileLink, fileSource := os.Getenv(windowsLinkFileEnv), os.Getenv(windowsLinkSourceEnv)
	directoryLink, directorySource := os.Getenv(windowsLinkDirEnv), os.Getenv(windowsLinkDirSrcEnv)
	if err := windowsRequireOwnedPathAncestors(root, fileLink); err != nil {
		t.Fatalf("file link parent path is not contained and non-reparse: %v", err)
	}
	if err := windowsRequireOwnedPathAncestors(root, directoryLink); err != nil {
		t.Fatalf("directory link parent path is not contained and non-reparse: %v", err)
	}
	if err := windowsRequireOwnedPathAncestors(root, fileSource); err != nil {
		t.Fatalf("file-link source path is not contained and non-reparse: %v", err)
	}
	if err := windowsRequireOwnedPathAncestors(root, directorySource); err != nil {
		t.Fatalf("directory-link source path is not contained and non-reparse: %v", err)
	}
	windowsAssertLink(t, fileLink, fileSource, false)
	windowsAssertLink(t, directoryLink, directorySource, true)
	if got, err := os.ReadFile(fileLink); err != nil || string(got) != windowsLinkFileBytes {
		t.Fatalf("child read through actual file symlink = %q, %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(directoryLink, "Nested", "gamma.dll")); err != nil || string(got) != windowsLinkDirBytes {
		t.Fatalf("child read through actual directory symlink = %q, %v", got, err)
	}
}
