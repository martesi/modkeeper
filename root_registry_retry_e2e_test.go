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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	registryRetryRootEnv  = "MODKEEPER_E2E_REGISTRY_RETRY_ROOT"
	registryRetryNonceEnv = "MODKEEPER_E2E_REGISTRY_RETRY_NONCE"
)

func TestHeadlessProductionDesktopRootRegistryRetriesTransientForgeFailure(t *testing.T) {
	root := os.Getenv(registryRetryRootEnv)
	if root == "" {
		root = t.TempDir()
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".registry-retry-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		runRegistryRetryChild(t, root, nonce)
		return
	}
	if !filepath.IsAbs(root) {
		t.Fatalf("Registry retry child root must be absolute, got %q", root)
	}
	marker, err := os.ReadFile(filepath.Join(root, ".registry-retry-sandbox"))
	if err != nil || os.Getenv(registryRetryNonceEnv) == "" || string(marker) != os.Getenv(registryRetryNonceEnv) {
		t.Fatalf("Registry retry child has no parent-owned fixture proof at %q: %v", root, err)
	}
	registryRetryJourneyChild(t, root)
}

func runRegistryRetryChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	testBinary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, testBinary, "-test.run=^TestHeadlessProductionDesktopRootRegistryRetriesTransientForgeFailure$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key != registryRetryRootEnv && key != registryRetryNonceEnv {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, registryRetryRootEnv+"="+root, registryRetryNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Registry retry child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root Registry retry child failed: %v\n%s", err, output)
	}
}

func registryRetryJourneyChild(t *testing.T, root string) {
	t.Helper()
	desktopTaskStateDir = filepath.Join(root, "task-state")
	bus := uiapp.NewEventBus()
	var appBackend uiapp.Backend
	fixture := testkit.NewFixtureAtWithAppSetup(t, filepath.Join(root, "app"), func(fixture *testkit.Fixture) func() {
		appBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return nil
	})

	const searchQuery = "modkeeper transient recovery 781"
	var requestMu sync.Mutex
	var requests []string
	var searchQueries []string
	var failedQueries []string
	failedMatchingSearch := false
	forgeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query().Get("query")
		requestMu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/mods" {
			searchQueries = append(searchQueries, query)
			if query == searchQuery && !failedMatchingSearch {
				failedMatchingSearch = true
				failedQueries = append(failedQueries, query)
				requestMu.Unlock()
				http.Error(w, "temporary fixture outage", http.StatusServiceUnavailable)
				return
			}
		}
		requestMu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mods":
			if query == searchQuery {
				_, _ = fmt.Fprint(w, `{"data":[{"id":781,"guid":"retry-recovery-guid","name":"Retry Recovery Fixture","slug":"retry-recovery-fixture"}],"meta":{"current_page":1,"last_page":1}}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/addons":
			_, _ = fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/mod/781":
			_, _ = fmt.Fprint(w, `{"data":{"id":781,"guid":"retry-recovery-guid","name":"Retry Recovery Fixture","slug":"retry-recovery-fixture","description":"Recovered transient Registry search"}}`)
		case "/mod/781/versions":
			_, _ = fmt.Fprint(w, `{"data":[{"id":78101,"version":"8.1.2","link":"https://fixture.invalid/archive.zip","content_length":12}],"meta":{"current_page":1,"last_page":1}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	var registryState *screens.RegistryState
	defer func() {
		if registryState != nil {
			if err := registryState.WaitForAsyncWorkForTesting(context.Background()); err != nil {
				t.Errorf("Registry UI work did not drain before local Forge fixture shutdown: %v", err)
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
		t.Fatalf("configure local Forge fixture: %v", err)
	}
	if err := fixture.App.Library.WaitForInitialLoad(); err != nil {
		t.Fatalf("wait for real backend startup: %v", err)
	}
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithRegistryHook(b, bus, manage, func(state *screens.RegistryState) {
			registryState = state
		})
	})
	tester := ui.NewTester(RootView(appBackend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	if err := tester.Click("Registry"); err != nil {
		t.Fatalf("open production Registry route: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, "No Registry results") {
		t.Fatalf("initial empty-query search did not complete successfully: UI=%q requests=%v", tester.Texts(), registryRetryRequests(&requestMu, &requests))
	}
	if !containsString(registryRetryQueries(&requestMu, &searchQueries), "") {
		t.Fatalf("local Forge did not receive the initial empty query: queries=%v", registryRetryQueries(&requestMu, &searchQueries))
	}
	initialRequests := registryRetryRequests(&requestMu, &requests)
	for _, want := range []string{"GET /mods", "GET /addons"} {
		if !containsString(initialRequests, want) {
			t.Fatalf("initial empty-query search did not complete against the local Forge service: missing %q in %v", want, initialRequests)
		}
	}
	if err := tester.Click("Search Forge"); err != nil {
		t.Fatalf("focus Registry search: %v; UI=%q", err, tester.Texts())
	}
	tester.Type(searchQuery)
	if !waitForDesktopRootText(t, tester, "Retry Search") {
		t.Fatalf("expected transient Forge error for query %q; UI=%q requests=%v", searchQuery, tester.Texts(), registryRetryRequests(&requestMu, &requests))
	}
	retryButton, hasRetryButton := tester.AccessByRole(ui.RoleButton, "Retry Search")
	if !tester.HasText("Search error") || !tester.HasText("Forge search failed") || !tester.HasText("Forge returned HTTP 503. Retry the search in a moment.") || !hasRetryButton || retryButton.Disabled {
		t.Fatalf("Registry did not show the fresh-search HTTP 503 error and enabled Retry Search control: UI=%q", tester.Texts())
	}
	if !containsString(registryRetryQueries(&requestMu, &failedQueries), searchQuery) {
		t.Fatalf("the target query did not receive the fixture's 503 response: failed queries=%v", registryRetryQueries(&requestMu, &failedQueries))
	}
	if tester.HasText("Retry Recovery Fixture") {
		t.Fatalf("the target result appeared before clicking Retry: UI=%q", tester.Texts())
	}
	if tester.HasText("No Registry results") {
		t.Fatalf("fresh-search failure showed stale empty results: UI=%q", tester.Texts())
	}
	if err := tester.Click("Retry Search"); err != nil {
		t.Fatalf("retry transient Registry search: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, "Retry Recovery Fixture") {
		t.Fatalf("retry did not recover the distinctive result: UI=%q", tester.Texts())
	}
	if tester.HasText("Forge search failed") || tester.HasText("IOError: Forge returned HTTP 503") {
		t.Fatalf("Registry error remained after successful retry: UI=%q", tester.Texts())
	}
	queries := registryRetryQueries(&requestMu, &searchQueries)
	matchingQueries := 0
	for _, query := range queries {
		if query == searchQuery {
			matchingQueries++
		}
	}
	if matchingQueries < 2 {
		t.Fatalf("initial search and retry did not send the same query %q; queries=%v", searchQuery, queries)
	}
	if err := tester.Click("Retry Recovery Fixture"); err != nil {
		t.Fatalf("open recovered Registry result: %v; UI=%q", err, tester.Texts())
	}
	chooseRegistryVersion(t, tester)
	if !waitForDesktopRootText(t, tester, "Recovered transient Registry search") || !waitForDesktopRootText(t, tester, "Install 8.1.2") {
		t.Fatalf("recovered result details and versions did not load: UI=%q requests=%v", tester.Texts(), registryRetryRequests(&requestMu, &requests))
	}
	gotRequests := registryRetryRequests(&requestMu, &requests)
	for _, want := range []string{"GET /mods", "GET /addons", "GET /mod/781", "GET /mod/781/versions"} {
		if !containsString(gotRequests, want) {
			t.Errorf("local Forge service did not receive expected request %q: %v", want, gotRequests)
		}
	}
}

func registryRetryRequests(mu *sync.Mutex, requests *[]string) []string {
	mu.Lock()
	defer mu.Unlock()
	return append([]string(nil), (*requests)...)
}

func registryRetryQueries(mu *sync.Mutex, queries *[]string) []string {
	mu.Lock()
	defer mu.Unlock()
	return append([]string(nil), (*queries)...)
}
