//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	registryMissingParentRootEnv      = "MODKEEPER_E2E_REGISTRY_MISSING_PARENT_ROOT"
	registryMissingParentNonceEnv     = "MODKEEPER_E2E_REGISTRY_MISSING_PARENT_NONCE"
	registryMissingParentSPT          = "4.0.11"
	registryMissingParentAddonID      = 941
	registryMissingParentVersionID    = 94101
	registryMissingParentParentID     = 401
	registryMissingParentAddonPath    = "/addon/941"
	registryMissingParentVersionsPath = "/addon/941/versions"
	registryMissingParentArchivePath  = "/archive.zip"
	registryMissingParentSentinel     = "parent-owned Registry missing-parent sentinel"
	registryMissingParentAddonName    = "Missing Parent Add-on"
	registryMissingParentParentName   = "Required Parent Mod"
	registryMissingParentConstraint   = "^1.0.0"
)

func TestHeadlessProductionDesktopRootRegistryBlocksAddonWithoutParent(t *testing.T) {
	root := os.Getenv(registryMissingParentRootEnv)
	if root == "" {
		root = t.TempDir()
		rootInfo, err := os.Lstat(root)
		if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 || rootInfo.Mode().Perm()&0077 != 0 {
			t.Fatalf("Registry missing-parent root must be a private real directory at %q: %v", root, err)
		}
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
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 || rootInfo.Mode().Perm()&0077 != 0 {
		t.Fatalf("Registry missing-parent root must be a private real directory at %q: %v", root, err)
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

type registryMissingParentRequest struct {
	Method string
	Path   string
	Query  url.Values
	Status int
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
			respond(http.StatusOK, fmt.Sprintf(`{"data":[{"id":%d,"name":%q,"slug":"missing-parent-addon","mod_id":%d,"mod":{"id":%d,"guid":"parent.guid","name":%q,"detail_url":%q},"mod_version_constraint":%q,"is_detached":false}],"meta":{"current_page":1,"last_page":1}}`, registryMissingParentAddonID, registryMissingParentAddonName, registryMissingParentParentID, registryMissingParentParentID, registryMissingParentParentName, forgeServer.URL+"/mod/"+fmt.Sprint(registryMissingParentParentID), registryMissingParentConstraint))
		case registryMissingParentAddonPath:
			respond(http.StatusOK, fmt.Sprintf(`{"data":{"id":%d,"name":%q,"slug":"missing-parent-addon","description":"Production Registry missing-parent journey","mod_id":%d,"mod":{"id":%d,"guid":"parent.guid","name":%q,"detail_url":%q},"mod_version_constraint":%q,"is_detached":false}}`, registryMissingParentAddonID, registryMissingParentAddonName, registryMissingParentParentID, registryMissingParentParentID, registryMissingParentParentName, forgeServer.URL+"/mod/"+fmt.Sprint(registryMissingParentParentID), registryMissingParentConstraint))
		case registryMissingParentVersionsPath:
			respond(http.StatusOK, fmt.Sprintf(`{"data":[{"id":%d,"version":"1.0.0","link":%q,"content_length":1,"spt_version_constraint":"%s"}],"meta":{"current_page":1,"last_page":1}}`, registryMissingParentVersionID, forgeServer.URL+registryMissingParentArchivePath, registryMissingParentSPT))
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
		"game": fixture.Env.GameRoot, "library": libraryRoot,
		"config": fixture.ConfigPath, "task state": desktopTaskStateDir,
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
	if err := tester.Click(registryMissingParentAddonName); err != nil {
		t.Fatalf("open missing-parent add-on details: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, "Production Registry missing-parent journey") || !waitForDesktopRootText(t, tester, "Install 1.0.0") {
		t.Fatalf("local Forge add-on detail and version did not load: UI=%q requests=%+v", tester.Texts(), registryMissingParentRequests(&requestMu, &requests))
	}
	if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
		t.Fatalf("drain Registry detail and version requests: %v", err)
	}
	for _, want := range []string{
		"Parent Mod Requirement",
		"Required parent is not installed",
		"Requires: " + registryMissingParentParentName + " (" + registryMissingParentConstraint + ")",
		"Extends " + registryMissingParentParentName,
	} {
		if !tester.HasText(want) {
			t.Errorf("production Registry detail is missing %q: UI=%q", want, tester.Texts())
		}
	}
	// The MyGo detail exposes a disabled Install control, not the legacy Wails
	// parent-resolution dialog. Verify only the current production controls.
	install, found := tester.AccessByRole(ui.RoleButton, "Install 1.0.0")
	if !found || !install.Disabled {
		t.Fatalf("missing-parent add-on Install control = %+v (found=%t); want a visible disabled button", install, found)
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
	if err := assertRegistryMissingParentRequestLedger(requestSnapshot); err != nil {
		t.Fatalf("local Forge read-only request ledger: %v; requests=%+v", err, requestSnapshot)
	}
	workspaceAfter := registryMissingParentComparableWorkspace(fixture.Workspace())
	if !reflect.DeepEqual(workspaceBefore, workspaceAfter) {
		t.Fatalf("missing-parent Registry journey changed the backend workspace: before=%+v after=%+v", workspaceBefore, workspaceAfter)
	}
	filesAfter := registryMissingParentFilesystemSnapshot(t, map[string]string{
		"game": fixture.Env.GameRoot, "library": libraryRoot,
		"config": fixture.ConfigPath, "task state": desktopTaskStateDir,
	})
	if !reflect.DeepEqual(filesBefore, filesAfter) {
		t.Fatalf("missing-parent Registry journey changed library, install, deployment, config, or task-state files: before=%v after=%v", filesBefore, filesAfter)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
}

func registryMissingParentRequests(mu *sync.Mutex, requests *[]registryMissingParentRequest) []registryMissingParentRequest {
	mu.Lock()
	defer mu.Unlock()
	return append([]registryMissingParentRequest(nil), (*requests)...)
}

func assertRegistryMissingParentRequestLedger(requests []registryMissingParentRequest) error {
	seen := make(map[string]bool)
	for _, request := range requests {
		if request.Method != http.MethodGet {
			return fmt.Errorf("unexpected Forge method %q for %s", request.Method, request.Path)
		}
		if request.Status != http.StatusOK {
			return fmt.Errorf("Forge request %s %s returned %d", request.Method, request.Path, request.Status)
		}
		seen[request.Path] = true
		switch request.Path {
		case "/mods":
			if request.Query.Get("filter[spt_version]") != registryMissingParentSPT || request.Query.Has("query") {
				return fmt.Errorf("mods request query=%v, want empty-query browse for SPT %s", request.Query, registryMissingParentSPT)
			}
		case "/addons":
			if request.Query.Get("include") != "mod" || request.Query.Has("query") {
				return fmt.Errorf("addons request query=%v, want parent include and empty-query browse", request.Query)
			}
		case registryMissingParentAddonPath:
			if request.Query.Get("include") != "mod" {
				return fmt.Errorf("add-on detail query=%v, want parent include", request.Query)
			}
		case registryMissingParentVersionsPath:
			if request.Query.Get("filter[spt_version]") != registryMissingParentSPT || request.Query.Get("include") != "dependencies" {
				return fmt.Errorf("add-on versions query=%v, want SPT filter and dependency include", request.Query)
			}
		default:
			return fmt.Errorf("unexpected passive Forge request %s %s", request.Method, request.Path)
		}
	}
	for _, path := range []string{"/mods", "/addons", registryMissingParentAddonPath, registryMissingParentVersionsPath} {
		if !seen[path] {
			return fmt.Errorf("missing real Forge request GET %s", path)
		}
	}
	return nil
}

func registryMissingParentComparableWorkspace(workspace *models.LibraryWorkspace) *models.LibraryWorkspace {
	if workspace == nil {
		return nil
	}
	copy := *workspace
	// Workspace() increments this read-generated counter on every capture; all
	// durable and user-visible fields remain in the exact comparison.
	copy.WorkspaceRevision = 0
	return &copy
}

func registryMissingParentFilesystemSnapshot(t *testing.T, roots map[string]string) map[string]string {
	t.Helper()
	snapshot := make(map[string]string)
	for label, root := range roots {
		if _, err := os.Lstat(root); os.IsNotExist(err) {
			snapshot[label] = "absent"
			continue
		} else if err != nil {
			t.Fatalf("inspect %s snapshot root %q: %v", label, root, err)
		}
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			info, err := os.Lstat(path)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			value := info.Mode().String()
			switch {
			case info.Mode()&os.ModeSymlink != 0:
				target, err := os.Readlink(path)
				if err != nil {
					return err
				}
				value += ":" + target
			case info.Mode().IsRegular():
				contents, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				value += fmt.Sprintf(":%d:%x", info.Size(), sha256.Sum256(contents))
			case !info.IsDir():
				value += fmt.Sprintf(":%d", info.Size())
			}
			snapshot[label+":"+rel] = value
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s snapshot root %q: %v", label, root, err)
		}
	}
	return snapshot
}

func assertRegistryMissingParentSentinel(t *testing.T, root string) {
	t.Helper()
	path := filepath.Join(root, "parent-sentinel.txt")
	info, statErr := os.Lstat(path)
	contents, readErr := os.ReadFile(path)
	if statErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || readErr != nil || string(contents) != registryMissingParentSentinel {
		t.Errorf("parent sentinel after bounded Registry child = mode %v, bytes %q, stat %v, read %v; want unchanged regular-file bytes", info, contents, statErr, readErr)
	}
}
