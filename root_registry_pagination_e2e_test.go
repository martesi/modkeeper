//go:build e2e && !server

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const (
	registryPaginationRootEnv           = "MODKEEPER_E2E_REGISTRY_PAGINATION_ROOT"
	registryPaginationNonceEnv          = "MODKEEPER_E2E_REGISTRY_PAGINATION_NONCE"
	registryPaginationQuery             = "modkeeper registry pagination 936"
	registryPaginationSPT               = "4.0.11"
	registryPaginationPrefix            = "Registry Pagination Fixture"
	registryPaginationPerPage           = 20
	registryPaginationAddonCount        = 1
	registryPaginationTwoPageModCount   = 21
	registryPaginationThreePageModCount = 41
)

// This production-root journey provides unique-identity coverage through the
// real desktop backend and a synthetic Forge fixture. It complements the
// duplicate-item fixture test in uiapp/screens/registry_test.go.
func TestHeadlessProductionDesktopRootRegistryUnevenPaginationAndNameSort(t *testing.T) {
	runRegistryPaginationScenario(t, registryPaginationThreePageModCount, paginationStandard)
}

func TestHeadlessProductionDesktopRootRegistryTwoPageCategoryClamping(t *testing.T) {
	runRegistryPaginationScenario(t, registryPaginationTwoPageModCount, paginationStandard)
}

func TestHeadlessProductionDesktopRootRegistryStalePaginationTokenRecovers(t *testing.T) {
	runRegistryPaginationScenario(t, registryPaginationThreePageModCount, paginationStaleToken)
}

func TestHeadlessProductionDesktopRootRegistryRefreshesWarmCacheAfterPageShrink(t *testing.T) {
	runRegistryPaginationScenario(t, registryPaginationThreePageModCount, paginationWarmShrink)
}

type registryPaginationScenario uint8

const (
	paginationStandard registryPaginationScenario = iota
	paginationStaleToken
	paginationWarmShrink
)

func runRegistryPaginationScenario(t *testing.T, modCount int, scenario registryPaginationScenario) {
	t.Helper()
	root := os.Getenv(registryPaginationRootEnv)
	if root == "" {
		root = newPrivateE2ERoot(t, "modkeeper-registry-pagination-")
		if err := preflightRegistryPaginationParent(root); err != nil {
			t.Fatalf("private fixture preflight before marker/environment writes: %v", err)
		}
		proof := make([]byte, 16)
		if _, err := rand.Read(proof); err != nil {
			t.Fatal(err)
		}
		nonce := hex.EncodeToString(proof)
		if err := os.WriteFile(filepath.Join(root, ".registry-pagination-sandbox"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		if err := createRegistryMissingParentEnvironment(root); err != nil {
			t.Fatalf("create isolated Registry pagination child environment: %v", err)
		}
		runRegistryPaginationChild(t, root, nonce, t.Name())
		if err := validateRegistryPaginationMarker(root, nonce); err != nil {
			t.Errorf("parent nonce marker after bounded child: %v", err)
		}
		return
	}
	if err := validateRegistryPaginationSandbox(root, os.Getenv(registryPaginationNonceEnv)); err != nil {
		t.Fatal(err)
	}
	registryPaginationJourneyChild(t, root, modCount, scenario)
}

func runRegistryPaginationChild(t *testing.T, root, nonce, testName string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	testBinary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, testBinary, "-test.run=^"+testName+"$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "MODKEEPER_E2E_") {
			continue
		}
		switch key {
		case "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "TMPDIR", "TMP", "TEMP":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, registryPaginationEnvironment(root)...)
	cmd.Env = append(cmd.Env, registryPaginationRootEnv+"="+root, registryPaginationNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded Registry pagination child exceeded 90 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("production-root Registry pagination child failed: %v\n%s", err, output)
	}
}

func registryPaginationJourneyChild(t *testing.T, root string, modCount int, scenario registryPaginationScenario) {
	t.Helper()
	items := registryPaginationItems(modCount)
	fixtureRoot := filepath.Join(root, "fixture")
	desktopTaskStateDir = filepath.Join(root, "task-state")
	bus := uiapp.NewEventBus()
	backendBus := bus
	var eventRelay *registryPaginationEventRelay
	if scenario == paginationStaleToken {
		backendBus = uiapp.NewEventBus()
		eventRelay = &registryPaginationEventRelay{target: bus}
		backendBus.Observe(eventRelay.forward)
	}
	var appBackend uiapp.Backend
	fixture := testkit.NewFixtureAtWithAppSetup(t, fixtureRoot, func(fixture *testkit.Fixture) func() {
		appBackend = uiapp.NewDesktopBackend(fixture.App, backendBus)
		return nil
	})
	forgeServer, forgeFixture := newRegistryPaginationForgeServer(items)
	var registryState *screens.RegistryState
	defer func() {
		if registryState != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := registryState.WaitForAsyncWorkForTesting(ctx); err != nil {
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
		t.Fatalf("configure real Forge service to use local pagination fixture: %v", err)
	}
	if err := fixture.App.Library.WaitForInitialLoad(); err != nil {
		t.Fatalf("wait for real backend startup: %v", err)
	}
	if err := validateRegistryPaginationActualFixture(root, fixture); err != nil {
		t.Fatalf("actual disposable backend paths after startup: %v", err)
	}
	var searchRecorder *registryPaginationSearchRecorder
	uiapp.RegisterRootScreens(func(b uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithRegistryHook(b, eventBus, manage, func(state *screens.RegistryState) {
			registryState = state
			searchRecorder = &registryPaginationSearchRecorder{Backend: state.Backend}
			state.Backend = searchRecorder
		})
	})
	t.Cleanup(func() { uiapp.RegisterRootScreens(desktopRootScreens) })
	tester := ui.NewTester(RootView(appBackend, bus), 1400, 2400)
	waitForDesktopRootWorkspace(t, tester, bus)
	if err := tester.Click("Registry"); err != nil {
		t.Fatalf("open production Registry route: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, "No Registry results") {
		t.Fatalf("initial empty-query search did not complete: UI=%q requests=%v", tester.Texts(), forgeFixture.snapshot())
	}
	if err := tester.Click("Search Forge"); err != nil {
		t.Fatalf("focus production Registry search: %v; UI=%q", err, tester.Texts())
	}
	tester.Type(registryPaginationQuery)
	if !waitForDesktopRootText(t, tester, items[0].Name) {
		t.Fatalf("first real Forge page did not appear: UI=%q requests=%v", tester.Texts(), forgeFixture.snapshot())
	}
	waitForRegistryPaginationAsync(t, registryState)
	assertRegistryPaginationPage(t, tester, registryState, 1, false, items)
	if err := tester.Click("Sort Registry results"); err != nil {
		t.Fatalf("open production Registry sort menu: %v; UI=%q", err, tester.Texts())
	}
	if err := tester.Click("Name (A–Z)"); err != nil {
		t.Fatalf("choose production Registry name sort: %v; UI=%q", err, tester.Texts())
	}
	if registryState.Sort != "Name" {
		t.Fatalf("Registry sort state = %q after choosing Name (A–Z)", registryState.Sort)
	}
	assertRegistryPaginationPage(t, tester, registryState, 1, true, items)
	switch scenario {
	case paginationStaleToken:
		assertRegistryPaginationStaleABAPaginationAdmissionChange(t, tester, registryState, searchRecorder, appBackend, eventRelay, fixture, forgeServer.URL, forgeFixture, items)
		return
	case paginationWarmShrink:
		assertRegistryPaginationWarmCacheShrink(t, tester, registryState, searchRecorder, forgeFixture)
		return
	}

	seen := make(map[string]bool)
	addRegistryPaginationObservedIdentities(t, seen, registryPaginationVisibleResponseItems(registryState.Results, 1))
	// Name sort applies to each merged page, not to the full result set. Page 2
	// sorts before page 1, while the exhausted add-on request stays on page 1.
	forgeFixture.failNext("mod", 2, http.StatusServiceUnavailable)
	lastModPage := max(1, (modCount+registryPaginationPerPage-1)/registryPaginationPerPage)
	for page := 2; page <= lastModPage; page++ {
		button, ok := tester.AccessByRole(ui.RoleButton, "Next page")
		if !ok || button.Disabled {
			t.Fatalf("Next page must be enabled before moving to page %d: %+v (present=%v)", page, button, ok)
		}
		if err := tester.Click("Next page"); err != nil {
			t.Fatalf("advance production All results to page %d: %v; UI=%q", page, err, tester.Texts())
		}
		expected := registryPaginationItemsForPage(items, page)
		waitForRegistryPaginationAsync(t, registryState)
		tester.Frame()
		if page == 2 {
			if registryState.Error == "" || registryState.Results == nil || !tester.HasText("Retry Search") {
				t.Fatalf("real Forge error did not retain results and retry on page %d: error=%q UI=%q requests=%v", page, registryState.Error, tester.Texts(), forgeFixture.snapshot())
			}
			for _, label := range []string{"Previous page", "Next page"} {
				pager, ok := tester.AccessByRole(ui.RoleButton, label)
				if !ok || !pager.Disabled || pager.Focusable {
					t.Fatalf("pager control %q accepts input after a failed page load: %+v", label, pager)
				}
			}
			if err := tester.Click("Retry Search"); err != nil {
				t.Fatalf("retry production Registry page %d after real Forge error: %v; UI=%q", page, err, tester.Texts())
			}
		} else if registryState.Error != "" || tester.HasText("Retry Search") {
			t.Fatalf("successful production page %d retained an error: error=%q UI=%q", page, registryState.Error, tester.Texts())
		}
		if !waitForDesktopRootText(t, tester, expected[0].Name) {
			t.Fatalf("Registry page %d did not load its first distinct result: UI=%q requests=%v", page, tester.Texts(), forgeFixture.snapshot())
		}
		waitForRegistryPaginationAsync(t, registryState)
		assertRegistryPaginationPage(t, tester, registryState, page, true, items)
		addRegistryPaginationObservedIdentities(t, seen, registryPaginationVisibleResponseItems(registryState.Results, page))
	}
	finalNext, ok := tester.AccessByRole(ui.RoleButton, "Next page")
	if !ok || !finalNext.Disabled {
		t.Fatalf("final Next page must be disabled at page %d of %d: %+v (present=%v); UI=%q", lastModPage, lastModPage, finalNext, ok, tester.Texts())
	}
	assertRegistryPaginationIdentitySet(t, seen, items)
	for page := lastModPage - 1; page >= 1; page-- {
		previous, ok := tester.AccessByRole(ui.RoleButton, "Previous page")
		if !ok || previous.Disabled {
			t.Fatalf("Previous page must be enabled before returning to page %d: %+v (present=%v)", page, previous, ok)
		}
		if err := tester.Click("Previous page"); err != nil {
			t.Fatalf("return production All results to page %d: %v; UI=%q", page, err, tester.Texts())
		}
		expected := registryPaginationItemsForPage(items, page)
		if !waitForDesktopRootText(t, tester, expected[0].Name) {
			t.Fatalf("Registry backward page %d did not load its expected result: UI=%q requests=%v", page, tester.Texts(), forgeFixture.snapshot())
		}
		waitForRegistryPaginationAsync(t, registryState)
		assertRegistryPaginationPage(t, tester, registryState, page, true, items)
	}
	previous, ok := tester.AccessByRole(ui.RoleButton, "Previous page")
	if !ok || !previous.Disabled {
		t.Fatalf("Previous page must be disabled at page 1: %+v (present=%v)", previous, ok)
	}
	searchCalls := searchRecorder.snapshot()
	requests := forgeFixture.snapshot()
	assertRegistryPaginationSearchCalls(t, searchCalls, modCount)
	assertRegistryPaginationRequests(t, requests, modCount)
	assertRegistryPaginationCacheHits(t, searchCalls, requests, modCount)
	assertRegistryPaginationScopeAdmissionChange(t, tester, registryState, searchRecorder, fixture, forgeServer.URL, items)
}

func assertRegistryPaginationPage(t *testing.T, tester *ui.Tester, state *screens.RegistryState, page int, sortedByName bool, items []registryPaginationItem) {
	t.Helper()
	if state.Page != page || state.Results == nil || state.Results.SPTVersion != registryPaginationSPT {
		t.Fatalf("production Registry state = page %d results=%+v; want page %d for SPT %s", state.Page, state.Results, page, registryPaginationSPT)
	}
	modCount := registryPaginationItemCount(items, models.ForgeKindMod)
	addonCount := registryPaginationItemCount(items, models.ForgeKindAddon)
	wantModLastPage := max(1, (modCount+registryPaginationPerPage-1)/registryPaginationPerPage)
	if !tester.HasText(fmt.Sprintf("Page %d of %d", page, wantModLastPage)) {
		t.Fatalf("production All pager did not show page %d of %d: UI=%q", page, wantModLastPage, tester.Texts())
	}
	if state.Error != "" || tester.HasText("Retry Search") || tester.HasText("Forge search failed") {
		t.Fatalf("production Registry retained a search error on successful shared page %d: error=%q UI=%q", page, state.Error, tester.Texts())
	}
	expected := registryPaginationItemsForPage(items, page)
	gotItems := registryPaginationVisibleResponseItems(state.Results, page)
	gotIDs := make([]string, 0, len(gotItems))
	for _, item := range gotItems {
		gotIDs = append(gotIDs, registryPaginationModelIdentity(item))
	}
	wantIDs := make([]string, 0, len(expected))
	for _, item := range expected {
		wantIDs = append(wantIDs, registryPaginationFixtureIdentity(item))
	}
	sort.Strings(gotIDs)
	sort.Strings(wantIDs)
	if strings.Join(gotIDs, "\n") != strings.Join(wantIDs, "\n") {
		t.Fatalf("page %d response identities = %v, want exact fixture identities %v", page, gotIDs, wantIDs)
	}
	if int(lastPage(state.Results.Mods.Pagination.LastPage)) != wantModLastPage || lastPage(state.Results.Addons.Pagination.LastPage) != 1 {
		t.Fatalf("page %d per-kind last pages = mod %d, add-on %d; want mod %d, add-on 1", page, lastPage(state.Results.Mods.Pagination.LastPage), lastPage(state.Results.Addons.Pagination.LastPage), wantModLastPage)
	}
	wantModPage := min(page, max(1, int(lastPage(state.Results.Mods.Pagination.LastPage))))
	wantAddonPage := min(page, max(1, int(lastPage(state.Results.Addons.Pagination.LastPage))))
	if lastPage(state.Results.Mods.Pagination.CurrentPage) != uint32(wantModPage) || lastPage(state.Results.Addons.Pagination.CurrentPage) != uint32(wantAddonPage) {
		t.Fatalf("shared page %d category response pages = mod %d, add-on %d; want mod %d, add-on %d", page, lastPage(state.Results.Mods.Pagination.CurrentPage), lastPage(state.Results.Addons.Pagination.CurrentPage), wantModPage, wantAddonPage)
	}
	if lastPage(state.Results.Mods.Pagination.PerPage) != registryPaginationPerPage || lastPage(state.Results.Addons.Pagination.PerPage) != registryPaginationPerPage || lastPage(state.Results.Mods.Pagination.Total) != uint32(modCount) || lastPage(state.Results.Addons.Pagination.Total) != uint32(addonCount) {
		t.Fatalf("page %d per-kind pagination metadata = mods %+v, add-ons %+v; want per_page=20 and totals %d/%d", page, state.Results.Mods.Pagination, state.Results.Addons.Pagination, modCount, addonCount)
	}
	if page > int(lastPage(state.Results.Addons.Pagination.LastPage)) && len(gotItems) != len(state.Results.Mods.Items) {
		t.Fatalf("exhausted add-on results were not omitted on shared page %d: visible=%d mods=%d", page, len(gotItems), len(state.Results.Mods.Items))
	}
	gotNames := registryPaginationRenderedNames(tester)
	wantNames := registryPaginationExpectedNames(expected, sortedByName)
	if strings.Join(gotNames, "\n") != strings.Join(wantNames, "\n") {
		t.Fatalf("page %d rendered Registry names = %v, want %v (name-sorted=%v)", page, gotNames, wantNames, sortedByName)
	}
}

func registryPaginationRenderedNames(tester *ui.Tester) []string {
	type resultButton struct {
		name string
		x, y float32
	}
	buttons := []resultButton{}
	for _, node := range tester.AccessAll() {
		if node.Role == ui.RoleButton && strings.HasPrefix(node.Name, registryPaginationPrefix) {
			buttons = append(buttons, resultButton{name: node.Name, x: node.Bounds.X, y: node.Bounds.Y})
		}
	}
	sort.Slice(buttons, func(i, j int) bool {
		if buttons[i].y == buttons[j].y {
			return buttons[i].x < buttons[j].x
		}
		return buttons[i].y < buttons[j].y
	})
	names := make([]string, len(buttons))
	for i, button := range buttons {
		names[i] = button.name
	}
	return names
}

func registryPaginationExpectedNames(items []registryPaginationItem, sortedByName bool) []string {
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.Name
	}
	if sortedByName {
		sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	}
	return names
}

func addRegistryPaginationObservedIdentities(t *testing.T, seen map[string]bool, items []models.ForgeSearchItem) {
	t.Helper()
	for _, item := range items {
		identity := registryPaginationModelIdentity(item)
		if seen[identity] {
			t.Errorf("Registry All pagination repeated observed identity %s", identity)
		}
		seen[identity] = true
	}
}

func assertRegistryPaginationIdentitySet(t *testing.T, seen map[string]bool, expected []registryPaginationItem) {
	t.Helper()
	want := make(map[string]bool, len(expected))
	for _, item := range expected {
		want[registryPaginationFixtureIdentity(item)] = true
	}
	if len(seen) != len(want) {
		t.Fatalf("Registry All pagination returned %d unique identities; want %d: got=%v", len(seen), len(want), seen)
	}
	for identity := range want {
		if !seen[identity] {
			t.Errorf("Registry All pagination omitted fixture identity %s", identity)
		}
	}
}
