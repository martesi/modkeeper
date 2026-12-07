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
	registryPaginationRootEnv    = "MODKEEPER_E2E_REGISTRY_PAGINATION_ROOT"
	registryPaginationNonceEnv   = "MODKEEPER_E2E_REGISTRY_PAGINATION_NONCE"
	registryPaginationQuery      = "modkeeper registry pagination 936"
	registryPaginationSPT        = "4.0.11"
	registryPaginationPrefix     = "Registry Pagination Fixture"
	registryPaginationPerPage    = 20
	registryPaginationModCount   = 41
	registryPaginationAddonCount = 1
)

// This production-root journey provides unique-identity coverage through the
// real desktop backend and a synthetic Forge fixture. It complements the
// duplicate-item fixture test in uiapp/screens/registry_test.go.
func TestHeadlessProductionDesktopRootRegistryUnevenPaginationAndNameSort(t *testing.T) {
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
		runRegistryPaginationChild(t, root, nonce)
		if err := validateRegistryPaginationMarker(root, nonce); err != nil {
			t.Errorf("parent nonce marker after bounded child: %v", err)
		}
		return
	}
	if err := validateRegistryPaginationSandbox(t, root, os.Getenv(registryPaginationNonceEnv)); err != nil {
		t.Fatal(err)
	}
	registryPaginationJourneyChild(t, root)
}

func runRegistryPaginationChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	testBinary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, testBinary, "-test.run=^TestHeadlessProductionDesktopRootRegistryUnevenPaginationAndNameSort$", "-test.count=1")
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

func registryPaginationJourneyChild(t *testing.T, root string) {
	t.Helper()
	fixtureRoot := filepath.Join(root, "fixture")
	desktopTaskStateDir = filepath.Join(root, "task-state")
	bus := uiapp.NewEventBus()
	var appBackend uiapp.Backend
	fixture := testkit.NewFixtureAtWithAppSetup(t, fixtureRoot, func(fixture *testkit.Fixture) func() {
		appBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return nil
	})
	forgeServer, forgeFixture := newRegistryPaginationForgeServer()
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
	if !waitForDesktopRootText(t, tester, registryPaginationPrefix+" Mod 41") {
		t.Fatalf("first real Forge page did not appear: UI=%q requests=%v", tester.Texts(), forgeFixture.snapshot())
	}
	waitForRegistryPaginationAsync(t, registryState)
	assertRegistryPaginationPage(t, tester, registryState, 1, false)
	if err := tester.Click("Sort Registry results"); err != nil {
		t.Fatalf("open production Registry sort menu: %v; UI=%q", err, tester.Texts())
	}
	if err := tester.Click("Name (A–Z)"); err != nil {
		t.Fatalf("choose production Registry name sort: %v; UI=%q", err, tester.Texts())
	}
	if registryState.Sort != "Name" {
		t.Fatalf("Registry sort state = %q after choosing Name (A–Z)", registryState.Sort)
	}
	assertRegistryPaginationPage(t, tester, registryState, 1, true)

	seen := make(map[string]bool)
	addRegistryPaginationObservedIdentities(t, seen, registryPaginationResponseItems(registryState.Results))
	// Name sort applies to each merged page, not to the full result set: page 2
	// sorts before page 1's mod names, but neither page changes its Forge cursor.
	for page := 2; page <= 3; page++ {
		button, ok := tester.AccessByRole(ui.RoleButton, "Next page")
		if !ok || button.Disabled {
			t.Fatalf("Next page must be enabled before moving to page %d: %+v (present=%v)", page, button, ok)
		}
		if err := tester.Click("Next page"); err != nil {
			t.Fatalf("advance production All results to page %d: %v; UI=%q", page, err, tester.Texts())
		}
		expected := registryPaginationItemsForPage(registryPaginationItems(), page)
		if !waitForDesktopRootText(t, tester, expected[0].Name) {
			t.Fatalf("Registry page %d did not load its first distinct result: UI=%q requests=%v", page, tester.Texts(), forgeFixture.snapshot())
		}
		waitForRegistryPaginationAsync(t, registryState)
		assertRegistryPaginationPage(t, tester, registryState, page, true)
		addRegistryPaginationObservedIdentities(t, seen, registryPaginationResponseItems(registryState.Results))
	}
	finalNext, ok := tester.AccessByRole(ui.RoleButton, "Next page")
	if !ok || !finalNext.Disabled {
		t.Fatalf("final Next page must be disabled at page 3 of 3: %+v (present=%v); UI=%q", finalNext, ok, tester.Texts())
	}
	assertRegistryPaginationIdentitySet(t, seen, registryPaginationItems())
	for page := 2; page >= 1; page-- {
		previous, ok := tester.AccessByRole(ui.RoleButton, "Previous page")
		if !ok || previous.Disabled {
			t.Fatalf("Previous page must be enabled before returning to page %d: %+v (present=%v)", page, previous, ok)
		}
		if err := tester.Click("Previous page"); err != nil {
			t.Fatalf("return production All results to page %d: %v; UI=%q", page, err, tester.Texts())
		}
		expected := registryPaginationItemsForPage(registryPaginationItems(), page)
		if !waitForDesktopRootText(t, tester, expected[0].Name) {
			t.Fatalf("Registry backward page %d did not load its expected result: UI=%q requests=%v", page, tester.Texts(), forgeFixture.snapshot())
		}
		waitForRegistryPaginationAsync(t, registryState)
		assertRegistryPaginationPage(t, tester, registryState, page, true)
	}
	previous, ok := tester.AccessByRole(ui.RoleButton, "Previous page")
	if !ok || !previous.Disabled {
		t.Fatalf("Previous page must be disabled at page 1: %+v (present=%v)", previous, ok)
	}
	searchCalls := searchRecorder.snapshot()
	requests := forgeFixture.snapshot()
	assertRegistryPaginationSearchCalls(t, searchCalls)
	assertRegistryPaginationRequests(t, requests)
	assertRegistryPaginationCacheHits(t, searchCalls, requests)
}

func waitForRegistryPaginationAsync(t *testing.T, state *screens.RegistryState) {
	t.Helper()
	if state == nil {
		t.Fatal("production Registry state was not captured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := state.WaitForAsyncWorkForTesting(ctx); err != nil {
		t.Fatalf("wait for production Registry requests: %v", err)
	}
}

func assertRegistryPaginationPage(t *testing.T, tester *ui.Tester, state *screens.RegistryState, page int, sortedByName bool) {
	t.Helper()
	if state.Page != page || state.Results == nil || state.Results.SPTVersion != registryPaginationSPT {
		t.Fatalf("production Registry state = page %d results=%+v; want page %d for SPT %s", state.Page, state.Results, page, registryPaginationSPT)
	}
	if !tester.HasText(fmt.Sprintf("Page %d of 3", page)) {
		t.Fatalf("production All pager did not show page %d of 3: UI=%q", page, tester.Texts())
	}
	expected := registryPaginationItemsForPage(registryPaginationItems(), page)
	gotItems := registryPaginationResponseItems(state.Results)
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
	if lastPage(state.Results.Mods.Pagination.LastPage) != 3 || lastPage(state.Results.Addons.Pagination.LastPage) != 1 {
		t.Fatalf("page %d per-kind last pages = mod %d, add-on %d; want mod 3, add-on 1", page, lastPage(state.Results.Mods.Pagination.LastPage), lastPage(state.Results.Addons.Pagination.LastPage))
	}
	if lastPage(state.Results.Mods.Pagination.CurrentPage) != uint32(page) || lastPage(state.Results.Addons.Pagination.CurrentPage) != uint32(page) {
		t.Fatalf("page %d current pages = mod %d, add-on %d; want both endpoints to echo requested page %d", page, lastPage(state.Results.Mods.Pagination.CurrentPage), lastPage(state.Results.Addons.Pagination.CurrentPage), page)
	}
	if lastPage(state.Results.Mods.Pagination.PerPage) != registryPaginationPerPage || lastPage(state.Results.Addons.Pagination.PerPage) != registryPaginationPerPage || lastPage(state.Results.Mods.Pagination.Total) != registryPaginationModCount || lastPage(state.Results.Addons.Pagination.Total) != registryPaginationAddonCount {
		t.Fatalf("page %d per-kind pagination metadata = mods %+v, add-ons %+v; want per_page=20 and totals %d/%d", page, state.Results.Mods.Pagination, state.Results.Addons.Pagination, registryPaginationModCount, registryPaginationAddonCount)
	}
	// The local fixture's synthetic out-of-range contract returns no repeated
	// add-on data while preserving its actual last_page and requested page.
	if page > int(lastPage(state.Results.Addons.Pagination.LastPage)) && len(state.Results.Addons.Items) != 0 {
		t.Fatalf("exhausted add-on category repeated %d items on shared page %d", len(state.Results.Addons.Items), page)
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

func assertRegistryPaginationRequests(t *testing.T, requests []registryPaginationRequest) {
	t.Helper()
	// Each unique shared category page reaches the fixture once. Previous
	// navigation calls ForgeSearch again, while CachedJSON serves those responses
	// from cache. The synthetic fixture returns empty data for exhausted add-ons.
	want := map[string]int{
		"mod:1": 1, "addon:1": 1,
		"mod:2": 1, "addon:2": 1,
		"mod:3": 1, "addon:3": 1,
	}
	seen := make(map[string]int, len(want))
	initialSeen := make(map[string]bool, 2)
	for _, request := range requests {
		if request.Query == "" {
			if request.Method != http.MethodGet || request.Status != http.StatusOK || request.Page != 1 || request.PerPage != registryPaginationPerPage {
				t.Errorf("initial production Forge request = %+v; want successful page 1 with per_page=20", request)
			}
			if request.Kind != "mod" && request.Kind != "addon" {
				t.Errorf("unexpected initial production Forge endpoint: %+v", request)
			} else if initialSeen[request.Kind] {
				t.Errorf("production Registry repeated initial %s search", request.Kind)
			}
			initialSeen[request.Kind] = true
			continue
		}
		if request.Query != registryPaginationQuery || request.Method != http.MethodGet || request.Status != http.StatusOK || request.PerPage != registryPaginationPerPage {
			t.Errorf("unexpected production Forge pagination request: %+v", request)
			continue
		}
		key := fmt.Sprintf("%s:%d", request.Kind, request.Page)
		if _, ok := want[key]; !ok {
			t.Errorf("unexpected production Forge page request %q: %+v", key, request)
			continue
		}
		seen[key]++
	}
	if len(seen) != len(want) {
		t.Errorf("production Registry Forge page requests = %v; want page counts %v", seen, want)
	}
	for key, count := range want {
		if seen[key] != count {
			t.Errorf("production Registry requested Forge page %q %d times; want %d", key, seen[key], count)
		}
	}
	if len(initialSeen) != 2 {
		t.Errorf("initial Registry search endpoints = %v; want one mods and one add-ons request", initialSeen)
	}
}

func assertRegistryPaginationCacheHits(t *testing.T, calls []registryPaginationSearchCall, requests []registryPaginationRequest) {
	t.Helper()
	// Repeated ForgeSearch calls without matching HTTP requests prove the real
	// desktop backend served those exact category URLs from CachedJSON.
	searchCounts := make(map[string]int, 6)
	requestCounts := make(map[string]int, 6)
	for _, call := range calls {
		if call.Query == "" {
			continue
		}
		searchCounts[fmt.Sprintf("mod:%d", call.ModPage)]++
		searchCounts[fmt.Sprintf("addon:%d", call.AddonPage)]++
	}
	for _, request := range requests {
		if request.Query == "" {
			continue
		}
		requestCounts[fmt.Sprintf("%s:%d", request.Kind, request.Page)]++
	}
	wantHits := map[string]int{
		"mod:1": 1, "addon:1": 1,
		"mod:2": 1, "addon:2": 1,
		"mod:3": 0, "addon:3": 0,
	}
	for key, want := range wantHits {
		got := searchCounts[key] - requestCounts[key]
		if got != want {
			t.Errorf("Forge CachedJSON hits for %s = %d (ForgeSearch calls=%d, fixture requests=%d); want %d", key, got, searchCounts[key], requestCounts[key], want)
		}
	}
}

func assertRegistryPaginationSearchCalls(t *testing.T, calls []registryPaginationSearchCall) {
	t.Helper()
	want := []registryPaginationSearchCall{
		{Query: "", ModPage: 1, AddonPage: 1, PerPage: registryPaginationPerPage},
		{Query: registryPaginationQuery, ModPage: 1, AddonPage: 1, PerPage: registryPaginationPerPage},
		{Query: registryPaginationQuery, ModPage: 2, AddonPage: 2, PerPage: registryPaginationPerPage},
		{Query: registryPaginationQuery, ModPage: 3, AddonPage: 3, PerPage: registryPaginationPerPage},
		{Query: registryPaginationQuery, ModPage: 2, AddonPage: 2, PerPage: registryPaginationPerPage},
		{Query: registryPaginationQuery, ModPage: 1, AddonPage: 1, PerPage: registryPaginationPerPage},
	}
	if len(calls) != len(want) {
		t.Fatalf("production Registry ForgeSearch calls = %+v; want %+v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Errorf("production Registry ForgeSearch call %d = %+v; want %+v", i, calls[i], want[i])
		}
	}
}

type registryPaginationItem struct {
	Kind models.ForgeKind
	ID   uint32
	Name string
	GUID string
	Slug string
}

func registryPaginationItems() []registryPaginationItem {
	items := make([]registryPaginationItem, 0, registryPaginationModCount+registryPaginationAddonCount)
	for i := 1; i <= registryPaginationModCount; i++ {
		nameNumber := registryPaginationModCount + 1 - i
		items = append(items, registryPaginationItem{
			Kind: models.ForgeKindMod, ID: 936000 + uint32(i),
			Name: fmt.Sprintf("%s Mod %02d", registryPaginationPrefix, nameNumber),
			GUID: fmt.Sprintf("registry-pagination-mod-%02d-guid", i),
			Slug: fmt.Sprintf("registry-pagination-mod-%02d", i),
		})
	}
	items = append(items, registryPaginationItem{
		Kind: models.ForgeKindAddon, ID: 937001,
		Name: registryPaginationPrefix + " Add-on 01", GUID: "registry-pagination-addon-01-guid", Slug: "registry-pagination-addon-01",
	})
	return items
}

func registryPaginationItemsForPage(items []registryPaginationItem, page int) []registryPaginationItem {
	result := registryPaginationItemsForKindPage(items, models.ForgeKindMod, page)
	result = append(result, registryPaginationItemsForKindPage(items, models.ForgeKindAddon, page)...)
	return result
}

func registryPaginationItemsForKindPage(items []registryPaginationItem, kind models.ForgeKind, page int) []registryPaginationItem {
	kindItems := make([]registryPaginationItem, 0)
	for _, item := range items {
		if item.Kind == kind {
			kindItems = append(kindItems, item)
		}
	}
	start := (page - 1) * registryPaginationPerPage
	if start < 0 || start >= len(kindItems) {
		return nil
	}
	end := min(start+registryPaginationPerPage, len(kindItems))
	return kindItems[start:end]
}

func registryPaginationResponseItems(response *models.ForgeSearchResponse) []models.ForgeSearchItem {
	if response == nil {
		return nil
	}
	items := make([]models.ForgeSearchItem, 0, len(response.Mods.Items)+len(response.Addons.Items))
	items = append(items, response.Mods.Items...)
	items = append(items, response.Addons.Items...)
	return items
}

func registryPaginationModelIdentity(item models.ForgeSearchItem) string {
	return fmt.Sprintf("%s:%d:%s", item.Kind, item.ID, item.Name)
}

func registryPaginationFixtureIdentity(item registryPaginationItem) string {
	return fmt.Sprintf("%s:%d:%s", item.Kind, item.ID, item.Name)
}

func lastPage(value *uint32) uint32 {
	if value == nil {
		return 0
	}
	return *value
}
