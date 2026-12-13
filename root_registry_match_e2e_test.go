//go:build e2e && !server

package main

import (
	"context"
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
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	registryMatchRootEnv  = "MODKEEPER_E2E_REGISTRY_MATCH_ROOT"
	registryMatchNonceEnv = "MODKEEPER_E2E_REGISTRY_MATCH_NONCE"
)

func TestHeadlessProductionDesktopRootRegistryMatchesLocalInstall(t *testing.T) {
	root := os.Getenv(registryMatchRootEnv)
	if root == "" {
		root = t.TempDir()
		nonce := fmt.Sprintf("%d", time.Now().UnixNano())
		if err := os.WriteFile(filepath.Join(root, ".registry-match-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		runRegistryMatchChild(t, root, nonce)
		return
	}
	marker, err := os.ReadFile(filepath.Join(root, ".registry-match-sandbox"))
	if err != nil || os.Getenv(registryMatchNonceEnv) == "" || string(marker) != os.Getenv(registryMatchNonceEnv) {
		t.Fatalf("Registry match child has no parent-owned fixture proof: %v", err)
	}
	registryMatchJourneyChild(t, root)
}

func runRegistryMatchChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	testBinary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, testBinary, "-test.run=^TestHeadlessProductionDesktopRootRegistryMatchesLocalInstall$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key != registryMatchRootEnv && key != registryMatchNonceEnv {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, registryMatchRootEnv+"="+root, registryMatchNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Registry match child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root Registry match child failed: %v\n%s", err, output)
	}
}

func registryMatchJourneyChild(t *testing.T, root string) {
	t.Helper()
	desktopTaskStateDir = filepath.Join(root, "task-state")
	bus := uiapp.NewEventBus()
	var appBackend uiapp.Backend
	matchCompletions := make(chan error, 1)
	fixture := testkit.NewFixtureAtWithAppSetup(t, filepath.Join(root, "app"), func(fixture *testkit.Fixture) func() {
		appBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return bus.Observe(func(event uiapp.Event) {
			testkit.RecordBusEvent(fixture.Events, event.Kind, event.Sequence, event.Data, func(err error) {
				t.Errorf("record production Registry match event: %v", err)
			})
		})
	})
	archive := fixture.WriteArchive("local-forge-match", "payload.txt")
	archiveBytesBefore, err := os.ReadFile(archive)
	if err != nil {
		t.Fatalf("read original local archive: %v", err)
	}
	fixture.InstallArchives(archive)
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("Registry match fixture has no active library")
	}
	libraryID := *workspace.ActiveLibraryID
	mods := workspace.ModsByLibraryID[libraryID]
	if len(mods) != 1 {
		t.Fatalf("initial local install count = %d, want one: %+v", len(mods), mods)
	}
	local := mods[0]
	if local.Source == nil || *local.Source != models.ModSourceLocal || local.ForgeID != nil || local.ForgeGUID != nil || local.ForgeKind != nil || local.ForgeVersionID != nil || local.Version != nil {
		t.Fatalf("initial installation is not an unlinked local mod: %+v", local)
	}
	if local.InstalledPath == nil {
		t.Fatal("initial local install has no installed path")
	}
	installedRoot := filepath.Join(*local.InstalledPath, "SPT", "user", "mods", "local-forge-match")
	payloadPath := filepath.Join(installedRoot, "payload.txt")
	payloadBytesBefore, err := os.ReadFile(payloadPath)
	if err != nil {
		t.Fatalf("read original installed payload: %v", err)
	}
	sentinelPath := filepath.Join(installedRoot, "match-sentinel.txt")
	const sentinel = "local payload must not change"
	if err := os.WriteFile(sentinelPath, []byte(sentinel), 0600); err != nil {
		t.Fatalf("write local install sentinel: %v", err)
	}

	var requestMu sync.Mutex
	var requests []string
	var searchQueries []string
	const searchQuery = "modkeeper local match exact 51"
	var forgeServer *httptest.Server
	forgeServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestMu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		requestMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mods":
			query := r.URL.Query().Get("query")
			requestMu.Lock()
			searchQueries = append(searchQueries, query)
			requestMu.Unlock()
			if query == searchQuery {
				_, _ = fmt.Fprint(w, `{"data":[{"id":51,"guid":"local-match-guid","name":"Local Match Fixture","slug":"local-match-fixture"}],"meta":{"current_page":1,"last_page":1}}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/addons":
			_, _ = fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/mod/51":
			_, _ = fmt.Fprint(w, `{"data":{"id":51,"guid":"local-match-guid","name":"Local Match Fixture","slug":"local-match-fixture","description":"Match existing local install"}}`)
		case "/mod/51/versions":
			_, _ = fmt.Fprintf(w, `{"data":[{"id":5101,"version":"2.4.6","link":%q,"content_length":128,"spt_version_constraint":"^4.0.0"}],"meta":{"current_page":1,"last_page":1}}`, forgeServer.URL+"/archive.zip")
		case "/archive.zip":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	var registryState *screens.RegistryState
	defer func() {
		if registryState != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			waitErr := registryState.WaitForAsyncWorkForTesting(ctx)
			cancel()
			if waitErr != nil {
				t.Errorf("Registry UI work did not drain before fixture cleanup: %v", waitErr)
				forgeServer.Close()
				ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := registryState.WaitForAsyncWorkForTesting(ctx); err != nil {
					t.Errorf("Registry UI work remained active after closing its owned Forge fixture: %v", err)
				}
				return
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
		t.Fatalf("configure local Forge metadata fixture: %v", err)
	}
	if err := fixture.App.Library.WaitForInitialLoad(); err != nil {
		t.Fatalf("wait for real backend startup: %v", err)
	}
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithRegistryHook(b, bus, manage, func(state *screens.RegistryState) {
			registryState = state
			state.SetMatchCompletionHookForTesting(func(err error) {
				select {
				case matchCompletions <- err:
				default:
				}
			})
		})
	})
	tester := ui.NewTester(RootView(appBackend, bus), 1200, 800)
	waitForDesktopRootWorkspace(t, tester, bus)
	if err := tester.Click("Registry"); err != nil {
		t.Fatalf("open production Registry route: %v; UI=%q", err, tester.Texts())
	}
	if err := tester.Click("Search Forge"); err != nil {
		t.Fatalf("focus Registry search: %v; UI=%q", err, tester.Texts())
	}
	tester.Type(searchQuery)
	if !waitForDesktopRootText(t, tester, "Local Match Fixture") {
		t.Fatalf("local Forge result missing for query %q; UI=%q requests=%v", searchQuery, tester.Texts(), registryMatchRequests(&requestMu, &requests))
	}
	queries := registryMatchSearchQueries(&requestMu, &searchQueries)
	if !containsString(queries, searchQuery) {
		t.Fatalf("Forge fixture did not receive exact search query %q before item selection; queries=%v", searchQuery, queries)
	}
	if err := tester.Click("Local Match Fixture"); err != nil {
		t.Fatalf("open local Forge detail: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, "Match existing local install") || !waitForDesktopRootText(t, tester, "Match") {
		t.Fatalf("Forge detail/version did not load: UI=%q", tester.Texts())
	}
	matchTrigger := locales.RegistryDetailMatchVersion("2.4.6")
	confirm := locales.RegistryDetailMatchConfirm()
	if err := tester.Click(matchTrigger); err != nil {
		t.Fatalf("open Match popover: %v; UI=%q", err, tester.Texts())
	}
	if action, ok := tester.AccessByRole(ui.RoleButton, confirm); !ok || !action.Disabled {
		t.Fatal("Match confirmation must be disabled before selection")
	}
	if err := tester.Click(local.Name); err != nil {
		t.Fatalf("select exact local mod %q: %v; UI=%q", local.Name, err, tester.Texts())
	}
	if picked := registryMatchMod(t, fixture.Workspace(), libraryID, local.ID); picked.ForgeID != nil {
		t.Fatal("choosing a mod unexpectedly saved a Forge match")
	}
	tester.Key(0, ui.KeyEscape)
	if _, ok := tester.AccessByRole(ui.RoleButton, confirm); ok {
		t.Fatal("Escape did not close Match popover")
	}
	if err := tester.Click(matchTrigger); err != nil {
		t.Fatal(err)
	}
	if action, ok := tester.AccessByRole(ui.RoleButton, confirm); !ok || !action.Disabled {
		t.Fatal("Reopened Match popover did not reset the selection")
	}
	if err := tester.Click(local.Name); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click(confirm); err != nil {
		t.Fatalf("match local install through production Registry UI: %v; UI=%q", err, tester.Texts())
	}
	select {
	case err := <-matchCompletions:
		if err != nil {
			t.Fatalf("production Registry match wrapper failed: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("production Registry match wrapper did not complete: UI=%q", tester.Texts())
	}
	if !waitForRegistryMatchRendered(t, tester, "v2.4.6", matchTrigger) {
		t.Fatalf("completed Forge match did not render version, Installed badge, and disabled Match: UI=%q", tester.Texts())
	}
	matched := registryMatchMod(t, fixture.Workspace(), libraryID, local.ID)
	assertRegistryMatchMetadata(t, matched, local.ID)
	assertRegistryMatchFilesUnchanged(t, archive, archiveBytesBefore, payloadPath, payloadBytesBefore, sentinelPath, sentinel)
	if tester.HasText("Installed") == false {
		t.Errorf("matched Forge version did not show Installed badge: UI=%q", tester.Texts())
	}
	if _, found := tester.Find(locales.RegistryDetailVersionGroup("2.4.6")); !found {
		t.Errorf("matched version row missing: UI=%q", tester.Texts())
	}
	matchButton, found := tester.AccessByRole(ui.RoleButton, matchTrigger)
	if !found || !matchButton.Disabled {
		t.Errorf("matched version Match button not disabled (found=%t button=%+v)", found, matchButton)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := registryState.WaitForAsyncWorkForTesting(ctx); err != nil {
		cancel()
		t.Fatalf("Registry UI requests/actions did not drain before fresh backend reopen: %v", err)
	}
	cancel()
	fixture.Reload()
	reopened := registryMatchMod(t, fixture.Workspace(), libraryID, local.ID)
	assertRegistryMatchMetadata(t, reopened, local.ID)
	assertRegistryMatchFilesUnchanged(t, archive, archiveBytesBefore, payloadPath, payloadBytesBefore, sentinelPath, sentinel)
	for _, want := range []string{"GET /mods", "GET /addons", "GET /mod/51", "GET /mod/51/versions"} {
		if !containsString(registryMatchRequests(&requestMu, &requests), want) {
			t.Errorf("local Forge service did not receive metadata request %q; requests=%v", want, registryMatchRequests(&requestMu, &requests))
		}
	}
	if containsString(registryMatchRequests(&requestMu, &requests), "GET /archive.zip") {
		t.Errorf("matching existing install unexpectedly downloaded an archive: requests=%v", registryMatchRequests(&requestMu, &requests))
	}
}

func waitForRegistryMatchRendered(t *testing.T, tester *ui.Tester, versionText, matchTrigger string) bool {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		button, found := tester.AccessByRole(ui.RoleButton, matchTrigger)
		if tester.HasText(versionText) && tester.HasText("Installed") && found && button.Disabled {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func assertRegistryMatchFilesUnchanged(t *testing.T, archive string, archiveBefore []byte, payloadPath string, payloadBefore []byte, sentinelPath, sentinel string) {
	t.Helper()
	archiveAfter, err := os.ReadFile(archive)
	if err != nil || string(archiveAfter) != string(archiveBefore) {
		t.Errorf("original local archive changed: %v", err)
	}
	payloadAfter, err := os.ReadFile(payloadPath)
	if err != nil || string(payloadAfter) != string(payloadBefore) {
		t.Errorf("original installed payload changed: %v", err)
	}
	sentinelAfter, err := os.ReadFile(sentinelPath)
	if err != nil || string(sentinelAfter) != sentinel {
		t.Errorf("separate installed sentinel changed: %q, %v", sentinelAfter, err)
	}
}

func registryMatchMod(t *testing.T, workspace *models.LibraryWorkspace, libraryID, modID string) models.ModSummary {
	t.Helper()
	for _, mod := range workspace.ModsByLibraryID[libraryID] {
		if mod.ID == modID {
			return mod
		}
	}
	t.Fatalf("local mod %q missing after Forge match in library %q", modID, libraryID)
	return models.ModSummary{}
}

func assertRegistryMatchMetadata(t *testing.T, mod models.ModSummary, modID string) {
	t.Helper()
	if mod.ID != modID || mod.Source == nil || *mod.Source != models.ModSourceForge || mod.ForgeID == nil || *mod.ForgeID != 51 || mod.ForgeGUID == nil || *mod.ForgeGUID != "local-match-guid" || mod.ForgeKind == nil || *mod.ForgeKind != models.ForgeKindMod || mod.ForgeVersionID == nil || *mod.ForgeVersionID != 5101 || mod.Version == nil || *mod.Version != "2.4.6" {
		t.Fatalf("matched local mod metadata = %+v; want retained mod ID and Forge item 51/GUID/kind/version 5101/2.4.6", mod)
	}
}

func registryMatchRequests(mu *sync.Mutex, requests *[]string) []string {
	mu.Lock()
	defer mu.Unlock()
	return append([]string(nil), (*requests)...)
}

func registryMatchSearchQueries(mu *sync.Mutex, queries *[]string) []string {
	mu.Lock()
	defer mu.Unlock()
	return append([]string(nil), (*queries)...)
}
