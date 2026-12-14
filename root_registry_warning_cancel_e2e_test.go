//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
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
	registryWarningCancelRootEnv  = "MODKEEPER_E2E_REGISTRY_WARNING_CANCEL_ROOT"
	registryWarningCancelNonceEnv = "MODKEEPER_E2E_REGISTRY_WARNING_CANCEL_NONCE"
	registryWarningCancelQuery    = "modkeeper incompatible warning cancel 941"
	registryWarningCancelSPT      = "4.0.11"
	registryWarningCancelSentinel = "parent-owned Registry warning-cancel sentinel"
)

func TestHeadlessProductionDesktopRootRegistryCancelsIncompatibleVersionWarning(t *testing.T) {
	root := os.Getenv(registryWarningCancelRootEnv)
	if root == "" {
		root = t.TempDir()
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".registry-warning-cancel-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		sentinelPath := filepath.Join(root, "parent-sentinel.txt")
		if err := os.WriteFile(sentinelPath, []byte(registryWarningCancelSentinel), 0600); err != nil {
			t.Fatal(err)
		}
		defer func() {
			info, statErr := os.Lstat(sentinelPath)
			contents, err := os.ReadFile(sentinelPath)
			if statErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || err != nil || string(contents) != registryWarningCancelSentinel {
				t.Errorf("parent sentinel after bounded child exit = mode %v, bytes %q, stat %v, read %v; want unchanged regular-file bytes", info, contents, statErr, err)
			}
		}()
		runRegistryWarningCancelChild(t, root, nonce)
		return
	}
	if !filepath.IsAbs(root) {
		t.Fatalf("Registry warning-cancel child root must be absolute, got %q", root)
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("Registry warning-cancel root must be an existing real directory at %q: %v", root, err)
	}
	markerPath := filepath.Join(root, ".registry-warning-cancel-sandbox")
	markerInfo, err := os.Lstat(markerPath)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("Registry warning-cancel nonce marker must be a regular file at %q: %v", markerPath, err)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || os.Getenv(registryWarningCancelNonceEnv) == "" || string(marker) != os.Getenv(registryWarningCancelNonceEnv) {
		t.Fatalf("Registry warning-cancel child has no matching parent-owned fixture nonce at %q: %v", root, err)
	}
	registryWarningCancelJourneyChild(t, root)
}

func runRegistryWarningCancelChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopRootRegistryCancelsIncompatibleVersionWarning$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case registryWarningCancelRootEnv, registryWarningCancelNonceEnv, "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMPDIR", "TMP", "TEMP":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env,
		"HOME="+filepath.Join(root, "home"), "USERPROFILE="+filepath.Join(root, "home"),
		"XDG_CONFIG_HOME="+filepath.Join(root, "config"), "XDG_DATA_HOME="+filepath.Join(root, "data"),
		"XDG_CACHE_HOME="+filepath.Join(root, "cache"), "TMPDIR="+filepath.Join(root, "tmp"),
		"TMP="+filepath.Join(root, "tmp"), "TEMP="+filepath.Join(root, "tmp"),
		registryWarningCancelRootEnv+"="+root, registryWarningCancelNonceEnv+"="+nonce,
	)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Registry warning-cancel child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root Registry warning-cancel child failed: %v\n%s", err, output)
	}
}

type registryInstallSubmissionCounter struct {
	uiapp.Backend
	mu              sync.Mutex
	forgeDownloads  int
	archiveInstalls int
}

func (b *registryInstallSubmissionCounter) ForgeDownloadVersion(input models.ForgeDownloadVersionInput) (*models.OperationAccepted, error) {
	b.mu.Lock()
	b.forgeDownloads++
	b.mu.Unlock()
	return b.Backend.ForgeDownloadVersion(input)
}

func (b *registryInstallSubmissionCounter) InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	b.mu.Lock()
	b.archiveInstalls++
	b.mu.Unlock()
	return b.Backend.InstallModArchives(input)
}

func (b *registryInstallSubmissionCounter) ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	scoped, ok := b.Backend.(interface {
		ForgeSearchForScope(string, uint32, uint32, uint32, string, string, string, string, ...string) (*models.ForgeSearchResponse, bool, error)
	})
	if !ok {
		return nil, false, nil
	}
	return scoped.ForgeSearchForScope(query, modPage, addonPage, perPage, libraryID, sptVersion, endpoint, token, browseSPT...)
}

func (b *registryInstallSubmissionCounter) counts() (forgeDownloads, archiveInstalls int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.forgeDownloads, b.archiveInstalls
}

type registryWarningCancelRequest struct {
	Method string
	Path   string
	Query  url.Values
}

func registryWarningCancelJourneyChild(t *testing.T, root string) {
	t.Helper()
	fixtureRoot := filepath.Join(root, "fixture")
	if err := preflightHiddenSelectionFixture(root, fixtureRoot); err != nil {
		t.Fatalf("fixture path/symlink preflight before backend setup: %v", err)
	}
	// Match testenv.NewAt's game/deployment paths and testkit's external library
	// and config paths before either helper creates directories or starts App.
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"), filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"), filepath.Join(gameRoot, "BepInEx", "plugins"), filepath.Join(fixtureRoot, "library"), filepath.Join(fixtureRoot, "config", "config.toml")); err != nil {
		t.Fatalf("predicted app/library install and recovery paths before backend writes: %v", err)
	}
	for label, path := range map[string]string{
		"task state": filepath.Join(root, "task-state"),
		"home":       filepath.Join(root, "home"), "config home": filepath.Join(root, "config"),
		"data home": filepath.Join(root, "data"), "cache home": filepath.Join(root, "cache"), "temporary directory": filepath.Join(root, "tmp"),
	} {
		if err := requireHiddenSelectionPathWithin(root, path); err != nil {
			t.Fatalf("%s isolation path preflight: %v", label, err)
		}
		if err := requireFreshHiddenSelectionRoot(path); err != nil {
			t.Fatalf("%s isolation path must be fresh: %v", label, err)
		}
	}
	desktopTaskStateDir = filepath.Join(root, "task-state")
	fixture := testkit.NewEmptyFixtureAt(t, fixtureRoot)
	libraryRoot := filepath.Join(fixtureRoot, "library")
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 || len(workspace.ModsByLibraryID) != 0 {
		t.Fatalf("fresh child backend workspace = %+v; want no registered or active library", workspace)
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual app/library install and recovery paths after empty backend startup: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(libraryRoot); err != nil {
		t.Fatalf("actual library root must remain fresh before CreateLibrary: %v", err)
	}
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatalf("create disposable child-owned library: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 || len(workspace.ModsByLibraryID[*workspace.ActiveLibraryID]) != 0 {
		t.Fatalf("fresh fixture workspace after library creation = %+v; want one empty active library", workspace)
	}
	var fixtureSPTVersion string
	for _, library := range workspace.Libraries {
		if library.Summary != nil && library.Summary.ID == *workspace.ActiveLibraryID && library.Summary.SPTVersion != nil {
			fixtureSPTVersion = *library.Summary.SPTVersion
		}
	}
	if fixtureSPTVersion != "4.0.11" {
		t.Fatalf("fixture active SPT version = %q, want confirmed testenv version 4.0.11", fixtureSPTVersion)
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual app/library install and recovery paths after CreateLibrary: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)

	var requestMu sync.Mutex
	var requests []registryWarningCancelRequest
	archiveRequests := 0
	forgeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestMu.Lock()
		query := r.URL.Query()
		requests = append(requests, registryWarningCancelRequest{Method: r.Method, Path: r.URL.Path, Query: query})
		if r.URL.Path == "/archive.zip" {
			archiveRequests++
		}
		requestMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mods":
			if query.Get("filter[spt_version]") != registryWarningCancelSPT {
				http.Error(w, "fixture requires production SPT filter", http.StatusBadRequest)
				return
			}
			if query.Get("query") == registryWarningCancelQuery {
				_, _ = fmt.Fprint(w, `{"data":[{"id":941,"guid":"warning-cancel-guid","name":"Warning Cancel Fixture","slug":"warning-cancel-fixture"}],"meta":{"current_page":1,"last_page":1}}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/addons":
			_, _ = fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/mod/941":
			_, _ = fmt.Fprint(w, `{"data":{"id":941,"guid":"warning-cancel-guid","name":"Warning Cancel Fixture","slug":"warning-cancel-fixture","description":"Local incompatible-version cancel journey"}}`)
		case "/mod/941/versions":
			if query.Get("filter[spt_version]") != registryWarningCancelSPT {
				http.Error(w, "fixture requires production SPT version filter", http.StatusBadRequest)
				return
			}
			// Deliberately return an upstream version constraint that conflicts
			// with the requested SPT filter. This is adversarial fault injection
			// for the UI warning/cancel path, not a claim about normal Forge data.
			_, _ = fmt.Fprintf(w, `{"data":[{"id":94101,"version":"4.2.0","link":%q,"content_length":1,"spt_version_constraint":"^4.0.0"},{"id":94102,"version":"9.1.0","link":%q,"content_length":1,"spt_version_constraint":">=9.0.0"}],"meta":{"current_page":1,"last_page":1}}`, forgeServerURLArchive(r), forgeServerURLArchive(r))
		case "/archive.zip":
			http.Error(w, "archive download must not occur in warning-cancel journey", http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	defer forgeServer.Close()
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = forgeServer.URL
	settings.WarnIncompatibleForgeInstall = true
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatalf("configure local Forge endpoint and incompatible-version warning: %v", err)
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
	tester := ui.NewTester(RootView(countedBackend, bus), 1200, 800)
	defer func() {
		if registryState != nil {
			if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
				t.Errorf("Registry async work did not drain before local Forge fixture shutdown: %v", err)
			}
		}
	}()
	waitForDesktopRootWorkspace(t, tester, bus)
	if err := tester.Click("Registry"); err != nil {
		t.Fatalf("open production Registry route: %v; UI=%q", err, tester.Texts())
	}
	if err := tester.Click("Search Forge"); err != nil {
		t.Fatalf("focus Registry search: %v; UI=%q", err, tester.Texts())
	}
	tester.Type(registryWarningCancelQuery)
	if !waitForDesktopRootText(t, tester, "Warning Cancel Fixture") {
		t.Fatalf("local Forge search result did not appear: UI=%q requests=%v", tester.Texts(), registryWarningCancelRequests(&requestMu, &requests))
	}
	if err := tester.Click("Warning Cancel Fixture"); err != nil {
		t.Fatalf("open local Forge result: %v; UI=%q", err, tester.Texts())
	}
	chooseRegistryVersion(t, tester)
	if !waitForDesktopRootText(t, tester, "Local incompatible-version cancel journey") || !waitForDesktopRootText(t, tester, "Install 4.2.0") || !waitForDesktopRootText(t, tester, "Install 9.1.0") {
		t.Fatalf("real Registry details and both versions did not load: UI=%q requests=%v", tester.Texts(), registryWarningCancelRequests(&requestMu, &requests))
	}
	if err := tester.Click("Compatible versions only"); err != nil {
		t.Fatalf("enable compatible-only version filter: %v; UI=%q", err, tester.Texts())
	}
	if !tester.HasText("Install 4.2.0") || tester.HasText("Install 9.1.0") {
		t.Fatalf("compatible-only filter did not retain only the ^4.0.0 version: UI=%q", tester.Texts())
	}
	if err := tester.Click("Compatible versions only"); err != nil {
		t.Fatalf("disable compatible-only version filter: %v; UI=%q", err, tester.Texts())
	}
	if registryState == nil {
		t.Fatal("production Registry state was not observed")
	}
	if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
		t.Fatalf("drain Registry work before warning interaction: %v", err)
	}
	workspaceBeforeWarning := fixture.Workspace()
	if workspaceBeforeWarning.ActiveLibraryID == nil || len(workspaceBeforeWarning.ModsByLibraryID[*workspaceBeforeWarning.ActiveLibraryID]) != 0 {
		t.Fatalf("workspace immediately before warning is not the expected empty active library: %+v", workspaceBeforeWarning)
	}
	if err := tester.Click("Install 9.1.0"); err != nil {
		t.Fatalf("select incompatible version: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, "This version may not support your SPT version. Install anyway?") {
		t.Fatalf("incompatible-version warning did not appear: UI=%q", tester.Texts())
	}
	if err := tester.Click("Cancel"); err != nil {
		t.Fatalf("cancel incompatible-version warning: %v; UI=%q", err, tester.Texts())
	}
	if tester.HasText("This version may not support your SPT version. Install anyway?") || tester.HasText("Install anyway") {
		t.Fatalf("Cancel left the incompatible-version warning active: UI=%q", tester.Texts())
	}
	if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
		t.Fatalf("drain Registry async work: %v", err)
	}
	forgeDownloads, archiveInstalls := countedBackend.counts()
	requestMu.Lock()
	archiveCount := archiveRequests
	requestSnapshot := append([]registryWarningCancelRequest(nil), requests...)
	requestMu.Unlock()
	if forgeDownloads != 0 || archiveInstalls != 0 {
		t.Fatalf("Cancel submitted install commands: ForgeDownloadVersion=%d InstallModArchives=%d", forgeDownloads, archiveInstalls)
	}
	if archiveCount != 0 {
		t.Fatalf("Cancel triggered %d Forge archive requests: %v", archiveCount, requestSnapshot)
	}
	for _, want := range []struct {
		path   string
		params map[string]string
	}{
		{path: "/mods", params: map[string]string{"query": registryWarningCancelQuery, "filter[spt_version]": registryWarningCancelSPT}},
		{path: "/addons", params: map[string]string{"query": registryWarningCancelQuery}},
		{path: "/mod/941"},
		{path: "/mod/941/versions", params: map[string]string{"filter[spt_version]": registryWarningCancelSPT}},
	} {
		if !registryWarningCancelHasRequest(requestSnapshot, http.MethodGet, want.path, want.params) {
			t.Errorf("local Forge fixture did not observe expected real Registry request GET %s params=%v: %+v", want.path, want.params, requestSnapshot)
		}
	}
	finalWorkspace := fixture.Workspace()
	if !reflect.DeepEqual(registryWarningCancelComparableWorkspace(workspaceBeforeWarning), registryWarningCancelComparableWorkspace(finalWorkspace)) {
		t.Fatalf("Cancel changed the backend workspace (excluding only read-generated WorkspaceRevision): before=%+v after=%+v", workspaceBeforeWarning, finalWorkspace)
	}
	if attempts := bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("Cancel unexpectedly admitted backend task attempts: %+v", attempts)
	}
}

func forgeServerURLArchive(r *http.Request) string {
	return "http://" + r.Host + "/archive.zip"
}

func registryWarningCancelRequests(mu *sync.Mutex, requests *[]registryWarningCancelRequest) []registryWarningCancelRequest {
	mu.Lock()
	defer mu.Unlock()
	return append([]registryWarningCancelRequest(nil), (*requests)...)
}

func registryWarningCancelHasRequest(requests []registryWarningCancelRequest, method, path string, params map[string]string) bool {
	for _, request := range requests {
		if request.Method != method || request.Path != path {
			continue
		}
		matches := true
		for key, want := range params {
			if request.Query.Get(key) != want {
				matches = false
				break
			}
		}
		if matches {
			return true
		}
	}
	return false
}

func registryWarningCancelComparableWorkspace(workspace *models.LibraryWorkspace) *models.LibraryWorkspace {
	if workspace == nil {
		return nil
	}
	copy := *workspace
	// Workspace() increments this read-generated counter on every capture; all
	// durable and user-visible workspace fields remain in the exact comparison.
	copy.WorkspaceRevision = 0
	return &copy
}
