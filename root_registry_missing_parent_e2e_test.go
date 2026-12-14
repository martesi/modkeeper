//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	registryMissingParentRootEnv                   = "MODKEEPER_E2E_REGISTRY_MISSING_PARENT_ROOT"
	registryMissingParentNonceEnv                  = "MODKEEPER_E2E_REGISTRY_MISSING_PARENT_NONCE"
	registryMissingParentSPT                       = "4.0.11"
	registryMissingParentAddonID                   = 941
	registryMissingParentVersionID                 = 94101
	registryMissingParentParentID                  = 401
	registryMissingParentAddonPath                 = "/addon/941"
	registryMissingParentVersionsPath              = "/addon/941/versions"
	registryMissingParentParentPath                = "/mod/401"
	registryMissingParentParentVersionsPath        = "/mod/401/versions"
	registryMissingParentArchivePath               = "/archive.zip"
	registryMissingParentDecoyPath                 = "/mod/402"
	registryMissingParentDecoyVersionsPath         = "/mod/402/versions"
	registryMissingParentSentinel                  = "parent-owned Registry missing-parent sentinel"
	registryMissingParentAddonName                 = "Missing Parent Add-on"
	registryMissingParentAddonGUID                 = "missing-parent-addon.guid"
	registryMissingParentParentName                = "Required Parent Mod"
	registryMissingParentParentGUID                = "parent.guid"
	registryMissingParentConstraint                = "^1.0.0"
	registryMissingParentVersionSPTConstraint      = "^4.0.0"
	registryMissingParentDecoyID                   = 402
	registryMissingParentDecoyVersionID            = 40201
	registryMissingParentParentVersionIncompatible = 40101
	registryMissingParentParentVersionCompatible   = 40102
	registryMissingParentDecoyGUID                 = "decoy.parent.guid"
	registryMissingParentDecoyVersion              = "9.9.9"
	registryMissingParentDecoyVersionSPTConstraint = "^4.0.0"
	registryMissingParentDecoyArchiveName          = "Required Parent Mod"
)

func TestHeadlessProductionDesktopRootRegistryBlocksAddonWithoutParent(t *testing.T) {
	root := os.Getenv(registryMissingParentRootEnv)
	if root == "" {
		root = newPrivateE2ERoot(t, "registry-missing-parent-")
		fixtureRoot := filepath.Join(root, "fixture")
		if err := preflightHiddenSelectionFixture(root, fixtureRoot); err != nil {
			t.Fatalf("fresh Registry fixture path/symlink preflight before setup: %v", err)
		}
		gameRoot := filepath.Join(fixtureRoot, "game")
		deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
		libraryRoot := filepath.Join(fixtureRoot, "library")
		if err := validateHiddenSelectionInstallPaths(fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"), filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"), filepath.Join(gameRoot, "BepInEx", "plugins"), libraryRoot, filepath.Join(fixtureRoot, "config", "config.toml")); err != nil {
			t.Fatalf("predicted app/library install and recovery paths before setup: %v", err)
		}
		if err := preflightRegistryMissingParentOwnedPaths(root); err != nil {
			t.Fatalf("private Registry child and environment path preflight: %v", err)
		}

		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".registry-missing-parent-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		sentinelPath := filepath.Join(root, "parent-sentinel.txt")
		if err := os.WriteFile(sentinelPath, []byte(registryMissingParentSentinel), 0600); err != nil {
			t.Fatal(err)
		}
		defer assertRegistryMissingParentSentinel(t, root)
		if err := createRegistryMissingParentEnvironment(root); err != nil {
			t.Fatalf("create isolated Registry child environment after preflight: %v", err)
		}
		runRegistryMissingParentChild(t, root, nonce)
		return
	}
	if !filepath.IsAbs(root) {
		t.Fatalf("Registry missing-parent child root must be absolute, got %q", root)
	}
	if err := validateRegistryMissingParentRoot(root); err != nil {
		t.Fatal(err)
	}
	markerPath := filepath.Join(root, ".registry-missing-parent-sandbox")
	markerInfo, err := os.Lstat(markerPath)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("Registry missing-parent nonce marker must be a regular file at %q: %v", markerPath, err)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || os.Getenv(registryMissingParentNonceEnv) == "" || string(marker) != os.Getenv(registryMissingParentNonceEnv) {
		t.Fatalf("Registry missing-parent child has no matching parent-owned nonce at %q: %v", root, err)
	}
	assertRegistryMissingParentSentinel(t, root)
	registryMissingParentJourneyChild(t, root)
}

func preflightRegistryMissingParentOwnedPaths(root string) error {
	paths := registryMissingParentEnvironmentPaths(root)
	paths["task state"] = filepath.Join(root, "task-state")
	paths["nonce marker"] = filepath.Join(root, ".registry-missing-parent-sandbox")
	paths["parent sentinel"] = filepath.Join(root, "parent-sentinel.txt")
	for label, path := range paths {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
	}
	return nil
}

func registryMissingParentEnvironmentPaths(root string) map[string]string {
	return map[string]string{
		"home":                filepath.Join(root, "home"),
		"config home":         filepath.Join(root, "config"),
		"data home":           filepath.Join(root, "data"),
		"cache home":          filepath.Join(root, "cache"),
		"state home":          filepath.Join(root, "state"),
		"runtime directory":   filepath.Join(root, "runtime"),
		"temporary directory": filepath.Join(root, "tmp"),
	}
}

func createRegistryMissingParentEnvironment(root string) error {
	for _, path := range registryMissingParentEnvironmentPaths(root) {
		if err := os.Mkdir(path, 0700); err != nil {
			return err
		}
	}
	return nil
}

func runRegistryMissingParentChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopRootRegistryBlocksAddonWithoutParent$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case registryMissingParentRootEnv, registryMissingParentNonceEnv, "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "TMPDIR", "TMP", "TEMP":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env,
		"HOME="+filepath.Join(root, "home"), "USERPROFILE="+filepath.Join(root, "home"),
		"XDG_CONFIG_HOME="+filepath.Join(root, "config"), "XDG_DATA_HOME="+filepath.Join(root, "data"),
		"XDG_CACHE_HOME="+filepath.Join(root, "cache"), "XDG_STATE_HOME="+filepath.Join(root, "state"),
		"XDG_RUNTIME_DIR="+filepath.Join(root, "runtime"), "TMPDIR="+filepath.Join(root, "tmp"),
		"TMP="+filepath.Join(root, "tmp"), "TEMP="+filepath.Join(root, "tmp"),
		registryMissingParentRootEnv+"="+root, registryMissingParentNonceEnv+"="+nonce,
	)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Registry missing-parent child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root Registry missing-parent child failed: %v\n%s", err, output)
	}
}

func registryMissingParentJourneyChild(t *testing.T, root string) {
	t.Helper()
	fixtureRoot := filepath.Join(root, "fixture")
	if err := preflightHiddenSelectionFixture(root, fixtureRoot); err != nil {
		t.Fatalf("fixture path/symlink preflight before backend setup: %v", err)
	}
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	configPath := filepath.Join(fixtureRoot, "config", "config.toml")
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"), filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"), filepath.Join(gameRoot, "BepInEx", "plugins"), libraryRoot, configPath); err != nil {
		t.Fatalf("predicted app/library install and recovery paths before backend writes: %v", err)
	}
	for label, path := range registryMissingParentEnvironmentPaths(root) {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			t.Fatalf("%s isolation path preflight: %v", label, err)
		}
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("%s must be an isolated real directory at %q: %v", label, path, err)
		}
	}
	if err := requireHiddenSelectionPathWithin(root, filepath.Join(root, "task-state")); err != nil {
		t.Fatalf("task state isolation path preflight: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(filepath.Join(root, "task-state")); err != nil {
		t.Fatalf("task state root must be fresh before production root setup: %v", err)
	}
	assertRegistryMissingParentSentinel(t, root)
	previousTaskStateDir := desktopTaskStateDir
	desktopTaskStateDir = filepath.Join(root, "task-state")
	t.Cleanup(func() { desktopTaskStateDir = previousTaskStateDir })

	fixture := testkit.NewEmptyFixtureAt(t, fixtureRoot)
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual app/library install and recovery paths after empty backend startup: %v", err)
	}
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 || len(workspace.ModsByLibraryID) != 0 {
		t.Fatalf("fresh backend workspace = %+v; want no registered or active library", workspace)
	}
	if err := requireFreshHiddenSelectionRoot(libraryRoot); err != nil {
		t.Fatalf("actual external library root must be fresh before CreateLibrary: %v", err)
	}
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatalf("create disposable child-owned library: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 || len(workspace.ModsByLibraryID[*workspace.ActiveLibraryID]) != 0 {
		t.Fatalf("fixture workspace after CreateLibrary = %+v; want one empty active library", workspace)
	}
	if !registryFixtureHasSPTVersion(workspace, *workspace.ActiveLibraryID, registryMissingParentSPT) {
		t.Fatalf("fixture active library does not have confirmed SPT %s: %+v", registryMissingParentSPT, workspace.Libraries)
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual app/library install and recovery paths after CreateLibrary: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)

	var requestMu sync.Mutex
	var requests []registryMissingParentRequest
	archiveRequests := 0
	var forgeServer *httptest.Server
	forgeServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := registryMissingParentRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query()}
		if request.Path == registryMissingParentArchivePath {
			requestMu.Lock()
			archiveRequests++
			requestMu.Unlock()
		}
		respond := func(status int, body string) {
			request.Status = status
			requestMu.Lock()
			requests = append(requests, request)
			requestMu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = fmt.Fprint(w, body)
		}
		switch r.URL.Path {
		case "/mods":
			if request.Query.Get("filter[spt_version]") != registryMissingParentSPT {
				respond(http.StatusBadRequest, `{"error":"fixture requires production SPT filter"}`)
				return
			}
			respond(http.StatusOK, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/addons":
			if request.Query.Get("include") != "mod" {
				respond(http.StatusBadRequest, `{"error":"fixture requires production parent include"}`)
				return
			}
			respond(http.StatusOK, fmt.Sprintf(`{"data":[{"id":%d,"guid":%q,"name":%q,"slug":"missing-parent-addon","mod_id":%d,"mod":{"id":%d,"guid":%q,"name":%q,"detail_url":%q},"mod_version_constraint":%q,"is_detached":false}],"meta":{"current_page":1,"last_page":1}}`, registryMissingParentAddonID, registryMissingParentAddonGUID, registryMissingParentAddonName, registryMissingParentParentID, registryMissingParentParentID, registryMissingParentParentGUID, registryMissingParentParentName, forgeServer.URL+"/mod/"+fmt.Sprint(registryMissingParentParentID), registryMissingParentConstraint))
		case registryMissingParentAddonPath:
			respond(http.StatusOK, fmt.Sprintf(`{"data":{"id":%d,"guid":%q,"name":%q,"slug":"missing-parent-addon","description":"Production Registry missing-parent journey","mod_id":%d,"mod":{"id":%d,"guid":%q,"name":%q,"detail_url":%q},"mod_version_constraint":%q,"is_detached":false}}`, registryMissingParentAddonID, registryMissingParentAddonGUID, registryMissingParentAddonName, registryMissingParentParentID, registryMissingParentParentID, registryMissingParentParentGUID, registryMissingParentParentName, forgeServer.URL+"/mod/"+fmt.Sprint(registryMissingParentParentID), registryMissingParentConstraint))
		case registryMissingParentVersionsPath:
			respond(http.StatusOK, fmt.Sprintf(`{"data":[{"id":%d,"version":"1.0.0","link":%q,"content_length":1,"spt_version_constraint":"%s"}],"meta":{"current_page":1,"last_page":1}}`, registryMissingParentVersionID, forgeServer.URL+registryMissingParentArchivePath, registryMissingParentVersionSPTConstraint))
		case registryMissingParentDecoyPath:
			respond(http.StatusOK, fmt.Sprintf(`{"data":{"id":%d,"guid":%q,"name":%q,"slug":"wrong-parent-identity","description":"Installed decoy with same name and wrong Forge identity"}}`, registryMissingParentDecoyID, registryMissingParentDecoyGUID, registryMissingParentParentName))
		case registryMissingParentDecoyVersionsPath:
			respond(http.StatusOK, fmt.Sprintf(`{"data":[{"id":%d,"version":%q,"link":%q,"content_length":1,"spt_version_constraint":%q}],"meta":{"current_page":1,"last_page":1}}`, registryMissingParentDecoyVersionID, registryMissingParentDecoyVersion, forgeServer.URL+registryMissingParentArchivePath, registryMissingParentDecoyVersionSPTConstraint))
		case registryMissingParentParentPath:
			respond(http.StatusOK, fmt.Sprintf(`{"data":{"id":%d,"guid":%q,"name":%q,"slug":"required-parent"}}`, registryMissingParentParentID, registryMissingParentParentGUID, registryMissingParentParentName))
		case registryMissingParentParentVersionsPath:
			respond(http.StatusOK, fmt.Sprintf(`{"data":[{"id":%d,"version":"0.9.0","link":%q,"content_length":1,"spt_version_constraint":"%s"},{"id":%d,"version":"1.2.0","link":%q,"content_length":1,"spt_version_constraint":"%s"}],"meta":{"current_page":1,"last_page":1}}`, registryMissingParentParentVersionIncompatible, forgeServer.URL+registryMissingParentArchivePath, registryMissingParentVersionSPTConstraint, registryMissingParentParentVersionCompatible, forgeServer.URL+registryMissingParentArchivePath, registryMissingParentVersionSPTConstraint))
		case registryMissingParentArchivePath:
			respond(http.StatusForbidden, `{"error":"archive download is not part of this read-only journey"}`)
		default:
			respond(http.StatusNotFound, `{"error":"not found"}`)
		}
	}))
	defer forgeServer.Close()
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = forgeServer.URL
	settings.WarnIncompatibleForgeInstall = false
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatalf("configure real Forge service to use local fixture: %v", err)
	}
	if err := fixture.App.Library.WaitForInitialLoad(); err != nil {
		t.Fatalf("wait for real backend startup: %v", err)
	}

	archivePath := filepath.Join(fixtureRoot, registryMissingParentDecoyArchiveName+".zip")
	if err := requireHiddenSelectionPathWithin(fixtureRoot, archivePath); err != nil {
		t.Fatalf("decoy archive path escapes the private fixture: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(archivePath); err != nil {
		t.Fatalf("decoy archive must not replace an existing fixture file: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("active library disappeared before the bounded fixture archive install")
	}
	libraryID := *workspace.ActiveLibraryID
	if !registryFixtureHasSPTVersion(workspace, libraryID, registryMissingParentSPT) {
		t.Fatalf("active SPT changed before installing the decoy archive")
	}
	archivePath = fixture.WriteArchive(registryMissingParentDecoyArchiveName, "payload.txt")
	if err := requireHiddenSelectionPathWithin(fixtureRoot, archivePath); err != nil {
		t.Fatalf("written decoy archive escaped the private fixture: %v", err)
	}
	fixture.InstallArchives(archivePath)
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != libraryID {
		t.Fatalf("active library after bounded fixture archive install = %v, want %q", workspace.ActiveLibraryID, libraryID)
	}
	decoyMods := workspace.ModsByLibraryID[*workspace.ActiveLibraryID]
	if len(decoyMods) != 1 {
		t.Fatalf("installed decoy count = %d; want one real archive-installed mod: %+v", len(decoyMods), decoyMods)
	}
	decoy := decoyMods[0]
	if decoy.Name != registryMissingParentParentName || decoy.Source == nil || *decoy.Source != models.ModSourceLocal || decoy.ForgeID != nil || decoy.ForgeGUID != nil || decoy.ForgeKind != nil || decoy.ForgeVersionID != nil || decoy.Version != nil {
		t.Fatalf("archive-installed decoy before metadata match = %+v; want same-name local mod without Forge identity", decoy)
	}
	if decoy.InstalledPath == nil {
		t.Fatalf("archive-installed decoy has no real installed path: %+v", decoy)
	}
	decoyPayload := filepath.Join(*decoy.InstalledPath, "SPT", "user", "mods", registryMissingParentDecoyArchiveName, "payload.txt")
	if err := requireHiddenSelectionPathWithin(fixtureRoot, decoyPayload); err != nil {
		t.Fatalf("decoy payload escaped the private fixture: %v", err)
	}
	if payload, err := os.ReadFile(decoyPayload); err != nil || string(payload) != "test archive" {
		t.Fatalf("real archive-installed decoy payload = %q, %v", payload, err)
	}
	if _, err := fixture.App.ForgeMatchInstalledMod(models.ForgeMatchInstalledModInput{
		LibraryID: libraryID, InstalledModID: decoy.ID,
		Kind: models.ForgeKindMod, ItemID: registryMissingParentDecoyID, VersionID: registryMissingParentDecoyVersionID,
	}); err != nil {
		t.Fatalf("assign the decoy's wrong local Forge identity through the real backend: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != libraryID {
		t.Fatalf("active library after decoy metadata match = %v, want %q", workspace.ActiveLibraryID, libraryID)
	}
	if err := validateRegistryMissingParentDecoyWorkspace(workspace, libraryID, decoy.ID); err != nil {
		t.Fatalf("read-only live workspace check for installed wrong-identity parent decoy: %v", err)
	}
	if err := assertRegistryMissingParentPersistedDecoy(fixtureRoot, libraryRoot, decoy.ID); err != nil {
		t.Fatalf("read-only persisted identity check before journey snapshot: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	seedRequests := registryMissingParentRequests(&requestMu, &requests)
	if err := assertRegistryMissingParentRequestLedger(seedRequests, map[string]int{
		registryMissingParentDecoyPath: 1, registryMissingParentDecoyVersionsPath: 1,
	}); err != nil {
		t.Fatalf("local Forge metadata ledger for fixture decoy: %v; requests=%+v", err, seedRequests)
	}
	requestMu.Lock()
	requests = nil
	archiveRequests = 0
	requestMu.Unlock()

	bus := uiapp.NewEventBus()
	countedBackend := &registryInstallSubmissionCounter{Backend: uiapp.NewDesktopBackend(fixture.App, bus)}
	var registryState *screens.RegistryState
	uiapp.RegisterRootScreens(func(b uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithRegistryHook(b, eventBus, manage, func(state *screens.RegistryState) { registryState = state })
	})
	t.Cleanup(func() { uiapp.RegisterRootScreens(desktopRootScreens) })
	tester := ui.NewTester(RootView(countedBackend, bus), 1200, 800)
	defer func() {
		if registryState != nil {
			if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
				t.Errorf("Registry async work did not drain before local Forge fixture shutdown: %v", err)
			}
		}
	}()
	waitForDesktopRootWorkspace(t, tester, bus)
	if registryState == nil {
		t.Fatal("production Registry state was not observed")
	}
	workspaceBefore := registryMissingParentComparableWorkspace(fixture.Workspace())
	filesBefore := registryMissingParentFilesystemSnapshot(t, map[string]string{
		"fixture": fixtureRoot, "game": fixture.Env.GameRoot, "library": libraryRoot,
		"seed archive": archivePath,
		"config":       fixture.ConfigPath, "task state": desktopTaskStateDir,
	})

	if err := tester.Click("Registry"); err != nil {
		t.Fatalf("open production Registry route: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, registryMissingParentAddonName) {
		t.Fatalf("local Forge add-on did not appear in production Registry search: UI=%q requests=%+v", tester.Texts(), registryMissingParentRequests(&requestMu, &requests))
	}
	if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
		t.Fatalf("drain real Registry search before opening add-on: %v", err)
	}
	if err := validateRegistryMissingParentSearchState(registryState); err != nil {
		t.Fatalf("local Forge response does not identify exactly the expected add-on: %v", err)
	}
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	if err := validateRegistryMissingParentResultAccess(tester.AccessAll(), viewport); err != nil {
		t.Fatalf("exact add-on result is not uniquely visible in Registry results: %v; nodes=%+v", err, tester.AccessAll())
	}
	if err := tester.Click(registryMissingParentAddonName); err != nil {
		t.Fatalf("open missing-parent add-on details: %v; UI=%q", err, tester.Texts())
	}
	chooseRegistryVersion(t, tester)
	if !waitForDesktopRootText(t, tester, "Production Registry missing-parent journey") || !waitForDesktopRootText(t, tester, "Install 1.0.0") {
		t.Fatalf("local Forge add-on detail and version did not load: UI=%q requests=%+v", tester.Texts(), registryMissingParentRequests(&requestMu, &requests))
	}
	if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
		t.Fatalf("drain Registry detail and version requests: %v", err)
	}
	if err := validateRegistryMissingParentBackendState(registryState, decoy.ID); err != nil {
		t.Fatalf("production Registry state does not bind the selected add-on and version IDs to the local Forge response: %v", err)
	}
	// MyGo exposes the parent status and disabled install control; this UI does
	// not expose the legacy Wails parent-resolution dialog.
	if err := validateRegistryMissingParentDetailAccess(tester.AccessAll(), viewport, "Required parent is not installed", true); err != nil {
		t.Fatalf("exact missing-parent status and disabled install button are not associated with the selected inspector/version row: %v; nodes=%+v", err, tester.AccessAll())
	}
	if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
		t.Fatalf("drain Registry work before checking read-only effects: %v", err)
	}

	forgeDownloadSubmissions, archiveInstallSubmissions := countedBackend.counts()
	if forgeDownloadSubmissions != 0 || archiveInstallSubmissions != 0 {
		t.Fatalf("passive missing-parent detail submitted install commands: ForgeDownloadVersion=%d InstallModArchives=%d", forgeDownloadSubmissions, archiveInstallSubmissions)
	}
	if attempts := bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("read-only missing-parent journey admitted backend task attempts: %+v", attempts)
	}
	requestSnapshot := registryMissingParentRequests(&requestMu, &requests)
	requestMu.Lock()
	archiveRequestCount := archiveRequests
	requestMu.Unlock()
	if archiveRequestCount != 0 {
		t.Fatalf("passive missing-parent detail requested %d Forge archives", archiveRequestCount)
	}
	if err := assertRegistryMissingParentRequestLedger(requestSnapshot, map[string]int{
		"/mods": 1, "/addons": 1,
		registryMissingParentAddonPath: 1, registryMissingParentVersionsPath: 1,
	}); err != nil {
		t.Fatalf("local Forge read-only request ledger: %v; requests=%+v", err, requestSnapshot)
	}
	workspaceAfter := registryMissingParentComparableWorkspace(fixture.Workspace())
	if !reflect.DeepEqual(workspaceBefore, workspaceAfter) {
		t.Fatalf("missing-parent Registry journey changed the backend workspace: before=%+v after=%+v", workspaceBefore, workspaceAfter)
	}
	filesAfter := registryMissingParentFilesystemSnapshot(t, map[string]string{
		"fixture": fixtureRoot, "game": fixture.Env.GameRoot, "library": libraryRoot,
		"seed archive": archivePath,
		"config":       fixture.ConfigPath, "task state": desktopTaskStateDir,
	})
	if !reflect.DeepEqual(filesBefore, filesAfter) {
		t.Fatalf("missing-parent Registry journey changed library, install, deployment, config, or task-state files: before=%v after=%v", filesBefore, filesAfter)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	continueRegistryMissingParentParentVersionJourney(t, registryMissingParentParentVersionJourney{
		fixture: fixture, fixtureRoot: fixtureRoot, libraryRoot: libraryRoot,
		gameRoot: gameRoot, libraryID: libraryID, installedModID: decoy.ID,
		archivePath: archivePath, payloadPath: decoyPayload,
		requestMu: &requestMu, requests: &requests, archiveRequests: &archiveRequests,
		countedBackend: countedBackend, bus: bus, registryState: registryState,
		tester: tester, viewport: viewport,
	})
}
