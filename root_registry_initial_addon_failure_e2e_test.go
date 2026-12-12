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
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	initialRegistryFailureRootEnv  = "MODKEEPER_E2E_REGISTRY_INITIAL_ADDON_FAILURE_ROOT"
	initialRegistryFailureNonceEnv = "MODKEEPER_E2E_REGISTRY_INITIAL_ADDON_FAILURE_NONCE"
	initialRegistryFailureSPT      = "4.0.11"
	initialRegistryFailureSentinel = "parent-owned Registry initial-failure sentinel"
)

func TestHeadlessProductionDesktopRootRegistryRetriesInitialAddonEndpointFailure(t *testing.T) {
	root := os.Getenv(initialRegistryFailureRootEnv)
	if root == "" {
		root = t.TempDir()
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".registry-initial-addon-failure-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		sentinelPath := filepath.Join(root, "parent-sentinel.txt")
		if err := os.WriteFile(sentinelPath, []byte(initialRegistryFailureSentinel), 0600); err != nil {
			t.Fatal(err)
		}
		defer func() {
			info, statErr := os.Lstat(sentinelPath)
			contents, readErr := os.ReadFile(sentinelPath)
			if statErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || readErr != nil || string(contents) != initialRegistryFailureSentinel {
				t.Errorf("parent sentinel after bounded Registry child exit = mode %v, bytes %q, stat %v, read %v; want unchanged regular-file bytes", info, contents, statErr, readErr)
			}
		}()
		runInitialRegistryFailureChild(t, root, nonce)
		return
	}
	if !filepath.IsAbs(root) {
		t.Fatalf("Registry initial-failure child root must be absolute, got %q", root)
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("Registry initial-failure child root must be a real directory at %q: %v", root, err)
	}
	markerPath := filepath.Join(root, ".registry-initial-addon-failure-sandbox")
	markerInfo, err := os.Lstat(markerPath)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("Registry initial-failure nonce marker must be a regular file at %q: %v", markerPath, err)
	}
	marker, err := os.ReadFile(markerPath)
	if err != nil || os.Getenv(initialRegistryFailureNonceEnv) == "" || string(marker) != os.Getenv(initialRegistryFailureNonceEnv) {
		t.Fatalf("Registry initial-failure child has no matching parent-owned nonce at %q: %v", root, err)
	}
	initialRegistryFailureJourneyChild(t, root)
}

func runInitialRegistryFailureChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHeadlessProductionDesktopRootRegistryRetriesInitialAddonEndpointFailure$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case initialRegistryFailureRootEnv, initialRegistryFailureNonceEnv, "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMPDIR", "TMP", "TEMP":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env,
		"HOME="+filepath.Join(root, "home"), "USERPROFILE="+filepath.Join(root, "home"),
		"XDG_CONFIG_HOME="+filepath.Join(root, "config"), "XDG_DATA_HOME="+filepath.Join(root, "data"),
		"XDG_CACHE_HOME="+filepath.Join(root, "cache"), "TMPDIR="+filepath.Join(root, "tmp"),
		"TMP="+filepath.Join(root, "tmp"), "TEMP="+filepath.Join(root, "tmp"),
		initialRegistryFailureRootEnv+"="+root, initialRegistryFailureNonceEnv+"="+nonce,
	)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Registry initial-failure child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root Registry initial-failure child failed: %v\n%s", err, output)
	}
}

type initialRegistryFailureBackend struct {
	uiapp.Backend
	mu    sync.Mutex
	calls []initialRegistrySearchCall
}

func (b *initialRegistryFailureBackend) ForgeSearch(query string, modPage, addonPage, perPage uint32) (*models.ForgeSearchResponse, error) {
	response, err := b.Backend.ForgeSearch(query, modPage, addonPage, perPage)
	b.recordSearch(query, response, err)
	return response, err
}

func (b *initialRegistryFailureBackend) ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	scoped, ok := b.Backend.(interface {
		ForgeSearchForScope(string, uint32, uint32, uint32, string, string, string, string, ...string) (*models.ForgeSearchResponse, bool, error)
	})
	if !ok {
		return nil, false, nil
	}
	response, bound, err := scoped.ForgeSearchForScope(query, modPage, addonPage, perPage, libraryID, sptVersion, endpoint, token, browseSPT...)
	b.recordSearch(query, response, err)
	return response, bound, err
}

func (b *initialRegistryFailureBackend) recordSearch(query string, response *models.ForgeSearchResponse, err error) {
	call := initialRegistrySearchCall{Query: query, ResponseNil: response == nil}
	if err != nil {
		call.Error = err.Error()
	}
	if response != nil {
		call.ModNames = make([]string, 0, len(response.Mods.Items))
		for _, item := range response.Mods.Items {
			call.ModNames = append(call.ModNames, item.Name)
		}
		call.AddonNames = make([]string, 0, len(response.Addons.Items))
		for _, item := range response.Addons.Items {
			call.AddonNames = append(call.AddonNames, item.Name)
		}
	}
	b.mu.Lock()
	b.calls = append(b.calls, call)
	b.mu.Unlock()
}

func (b *initialRegistryFailureBackend) callSnapshot() []initialRegistrySearchCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	calls := append([]initialRegistrySearchCall(nil), b.calls...)
	for i := range calls {
		calls[i].ModNames = append([]string(nil), calls[i].ModNames...)
		calls[i].AddonNames = append([]string(nil), calls[i].AddonNames...)
	}
	return calls
}

type initialRegistrySearchCall struct {
	Query       string
	ResponseNil bool
	ModNames    []string
	AddonNames  []string
	Error       string
}

type initialRegistryFailureRequest struct {
	Method string
	Path   string
	Query  url.Values
	Status int
}

func initialRegistryFailureJourneyChild(t *testing.T, root string) {
	t.Helper()
	// The parent-created t.TempDir is private. Its sentinel is outside the
	// fixture subtree; no concurrent untrusted writer can replace checked paths.
	desktopTaskStateDir = filepath.Join(root, "task-state")
	fixtureRoot := filepath.Join(root, "fixture")
	if err := preflightHiddenSelectionFixture(root, fixtureRoot); err != nil {
		t.Fatalf("fresh Registry fixture path/symlink preflight before setup: %v", err)
	}
	gameRoot := filepath.Join(fixtureRoot, "game")
	deploymentRoot := filepath.Join(gameRoot, ".mod_keeper")
	libraryRoot := filepath.Join(fixtureRoot, "library")
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, gameRoot, deploymentRoot, filepath.Join(deploymentRoot, "mods"), filepath.Join(deploymentRoot, "staging"), filepath.Join(gameRoot, "SPT", "user", "mods"), filepath.Join(gameRoot, "BepInEx", "plugins"), libraryRoot, filepath.Join(fixtureRoot, "config", "config.toml")); err != nil {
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

	fixture := testkit.NewEmptyFixtureAt(t, fixtureRoot)
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID != nil || len(workspace.Libraries) != 0 || len(workspace.ModsByLibraryID) != 0 {
		t.Fatalf("fresh backend workspace = %+v; want no registered or active library", workspace)
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual app/library install and recovery paths after empty backend startup: %v", err)
	}
	if err := requireFreshHiddenSelectionRoot(libraryRoot); err != nil {
		t.Fatalf("actual library root must be fresh before CreateLibrary: %v", err)
	}
	if _, err := fixture.App.CreateLibrary(models.CreateLibraryInput{GameRoot: fixture.Env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatalf("create disposable child-owned library: %v", err)
	}
	workspace = fixture.Workspace()
	if workspace.ActiveLibraryID == nil || len(workspace.Libraries) != 1 || len(workspace.ModsByLibraryID[*workspace.ActiveLibraryID]) != 0 {
		t.Fatalf("fixture workspace after CreateLibrary = %+v; want one empty active library", workspace)
	}
	if err := validateHiddenSelectionInstallPaths(fixtureRoot, fixture.Env.GameRoot, fixture.Env.LibraryRoot, fixture.Env.ModsDir, fixture.Env.StagingDir, fixture.Env.ServerMods, fixture.Env.ClientPlugins, libraryRoot, fixture.ConfigPath); err != nil {
		t.Fatalf("actual app/library install and recovery paths after CreateLibrary: %v", err)
	}
	assertEmptyHiddenSelectionRecoveryRoots(t, libraryRoot)
	if !registryFixtureHasSPTVersion(workspace, *workspace.ActiveLibraryID, initialRegistryFailureSPT) {
		t.Fatalf("fixture active library does not have confirmed SPT %s: %+v", initialRegistryFailureSPT, workspace.Libraries)
	}

	var healthyAddons atomic.Bool
	var requestMu sync.Mutex
	var requests []initialRegistryFailureRequest
	forgeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		request := initialRegistryFailureRequest{Method: r.Method, Path: r.URL.Path, Query: query}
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
			if query.Get("filter[spt_version]") != initialRegistryFailureSPT {
				respond(http.StatusBadRequest, `{"error":"fixture requires production SPT filter"}`)
				return
			}
			respond(http.StatusOK, `{"data":[{"id":9901,"guid":"initial-failure-mod-guid","name":"Initial Failure Mod","slug":"initial-failure-mod"}],"meta":{"current_page":1,"last_page":1}}`)
		case "/addons":
			if !healthyAddons.Load() {
				respond(http.StatusServiceUnavailable, `{"error":"fixture add-on service unavailable"}`)
				return
			}
			respond(http.StatusOK, `{"data":[{"id":9902,"name":"Recovered Add-on","slug":"recovered-addon","is_detached":true}],"meta":{"current_page":1,"last_page":1}}`)
		default:
			respond(http.StatusNotFound, `{"error":"not found"}`)
		}
	}))
	var registryState *screens.RegistryState
	defer func() {
		if registryState != nil {
			if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
				t.Errorf("Registry async work did not drain before local Forge fixture shutdown: %v", err)
			}
		}
		forgeServer.Close()
	}()
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = forgeServer.URL
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatalf("configure real Forge service to use local fixture: %v", err)
	}
	if err := fixture.App.Library.WaitForInitialLoad(); err != nil {
		t.Fatalf("wait for real backend startup: %v", err)
	}
	bus := uiapp.NewEventBus()
	observedBackend := &initialRegistryFailureBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus)}
	uiapp.RegisterRootScreens(func(b uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithRegistryHook(b, eventBus, manage, func(state *screens.RegistryState) { registryState = state })
	})
	tester := ui.NewTester(RootView(observedBackend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	if err := tester.Click("Registry"); err != nil {
		t.Fatalf("open production Registry route: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, "Forge search failed") {
		t.Fatalf("initial empty-query add-on failure did not reach the error state: UI=%q requests=%+v", tester.Texts(), initialRegistryFailureRequests(&requestMu, &requests))
	}
	if !tester.HasText("Forge returned HTTP 503. Retry the search in a moment.") {
		t.Fatalf("initial error does not identify the failed local Forge endpoint: UI=%q", tester.Texts())
	}
	retry, retryFound := tester.AccessByRole(ui.RoleButton, "Retry Search")
	if !retryFound || retry.Disabled {
		t.Fatalf("initial search error did not expose an enabled Retry Search button: found=%t retry=%+v UI=%q", retryFound, retry, tester.Texts())
	}
	if registryState == nil {
		t.Fatal("production Registry state was not observed")
	}
	if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
		t.Fatalf("drain initial failed Registry search before changing fixture health: %v", err)
	}
	if tester.HasText("Initial Failure Mod") || tester.HasText("Recovered Add-on") || tester.HasText("No Registry results") {
		t.Fatalf("initial failed search exposed a partial result or unrelated empty state: UI=%q", tester.Texts())
	}
	if registryState == nil || registryState.Query != "" {
		t.Fatalf("initial Registry query = state %p query %q, want empty query", registryState, initialRegistryFailureQuery(registryState))
	}
	initialCalls := observedBackend.callSnapshot()
	if len(initialCalls) != 1 || initialCalls[0].Query != "" || !initialCalls[0].ResponseNil || initialCalls[0].Error != "IOError: Forge returned HTTP 503" || len(initialCalls[0].ModNames) != 0 || len(initialCalls[0].AddonNames) != 0 {
		t.Fatalf("initial forwarded ForgeSearch completion = %+v, want empty query, nil response, and actual HTTP 503 error", initialCalls)
	}
	initialRequests := initialRegistryFailureRequests(&requestMu, &requests)
	if err := assertInitialRegistryFailureRequests(initialRequests, false); err != nil {
		t.Fatalf("initial Forge response ledger: %v; requests=%+v", err, initialRequests)
	}

	healthyAddons.Store(true)
	if err := tester.Click("Retry Search"); err != nil {
		t.Fatalf("retry the initial Registry search: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, "Initial Failure Mod") || !waitForDesktopRootText(t, tester, "Recovered Add-on") {
		t.Fatalf("retry did not render both real local Forge result sets: UI=%q requests=%+v", tester.Texts(), initialRegistryFailureRequests(&requestMu, &requests))
	}
	if tester.HasText("Forge search failed") || tester.HasText("Retry Search") {
		t.Fatalf("initial search error remained after successful retry: UI=%q", tester.Texts())
	}
	if registryState.Query != "" {
		t.Fatalf("Registry query after retry = %q, want the same empty query", registryState.Query)
	}
	if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
		t.Fatalf("drain completed Registry search work: %v", err)
	}
	allCalls := observedBackend.callSnapshot()
	if len(allCalls) != 2 || allCalls[0].Query != "" || allCalls[1].Query != "" {
		t.Fatalf("forwarded ForgeSearch calls after Retry Search = %+v, want exactly two identical empty queries", allCalls)
	}
	retriedCall := allCalls[1]
	if retriedCall.ResponseNil || retriedCall.Error != "" || len(retriedCall.ModNames) != 1 || retriedCall.ModNames[0] != "Initial Failure Mod" || len(retriedCall.AddonNames) != 1 || retriedCall.AddonNames[0] != "Recovered Add-on" {
		t.Fatalf("retried forwarded ForgeSearch completion = %+v, want both actual result sets and no error", retriedCall)
	}
	allRequests := initialRegistryFailureRequests(&requestMu, &requests)
	if err := assertInitialRegistryFailureRequests(allRequests, true); err != nil {
		t.Fatalf("retried Forge response ledger: %v; requests=%+v", err, allRequests)
	}
	if attempts := bus.SessionState().TaskAttempts(); len(attempts) != 0 {
		t.Fatalf("read-only Registry retry unexpectedly admitted backend tasks: %+v", attempts)
	}
}

func registryFixtureHasSPTVersion(workspace *models.LibraryWorkspace, libraryID, want string) bool {
	for _, library := range workspace.Libraries {
		if library.Summary != nil && library.Summary.ID == libraryID && library.Summary.SPTVersion != nil {
			return *library.Summary.SPTVersion == want
		}
	}
	return false
}

func initialRegistryFailureQuery(state *screens.RegistryState) string {
	if state == nil {
		return "<unobserved>"
	}
	return state.Query
}

func initialRegistryFailureRequests(mu *sync.Mutex, requests *[]initialRegistryFailureRequest) []initialRegistryFailureRequest {
	mu.Lock()
	defer mu.Unlock()
	return append([]initialRegistryFailureRequest(nil), (*requests)...)
}

func assertInitialRegistryFailureRequests(requests []initialRegistryFailureRequest, includeRecovery bool) error {
	want := []struct {
		path   string
		status int
	}{
		{path: "/mods", status: http.StatusOK},
		{path: "/addons", status: http.StatusServiceUnavailable},
	}
	if includeRecovery {
		want = append(want, struct {
			path   string
			status int
		}{path: "/addons", status: http.StatusOK})
	}
	if len(requests) != len(want) {
		return fmt.Errorf("local Forge request sequence length=%d, want %d", len(requests), len(want))
	}
	for i, request := range requests {
		if request.Method != http.MethodGet {
			return fmt.Errorf("unexpected request method %q", request.Method)
		}
		if request.Query.Has("query") {
			return fmt.Errorf("empty search query was unexpectedly transmitted as %q to %s", request.Query.Get("query"), request.Path)
		}
		if request.Path != want[i].path || request.Status != want[i].status {
			return fmt.Errorf("request %d = %s %s status %d, want GET %s status %d", i+1, request.Method, request.Path, request.Status, want[i].path, want[i].status)
		}
		switch request.Path {
		case "/mods":
			if request.Query.Get("filter[spt_version]") != initialRegistryFailureSPT {
				return fmt.Errorf("mods filter[spt_version]=%q, want %q", request.Query.Get("filter[spt_version]"), initialRegistryFailureSPT)
			}
		case "/addons":
			if request.Query.Get("include") != "mod" {
				return fmt.Errorf("add-ons include=%q, want mod", request.Query.Get("include"))
			}
		}
	}
	return nil
}
