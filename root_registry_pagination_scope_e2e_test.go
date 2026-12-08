//go:build e2e && !server

package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func assertRegistryPaginationScopeAdmissionChange(t *testing.T, tester *ui.Tester, state *screens.RegistryState, recorder *registryPaginationSearchRecorder, fixture *testkit.Fixture, endpoint string, items []registryPaginationItem) {
	t.Helper()
	alternateItems := registryPaginationAlternateItems()
	alternateServer, alternateFixture := newRegistryPaginationForgeServer(alternateItems)
	defer alternateServer.Close()
	workspace, err := recorder.Backend.GetLibraryWorkspace()
	if err != nil || workspace == nil || workspace.ActiveLibraryID == nil {
		t.Fatalf("get original Registry library before scope-admission journey: workspace=%+v err=%v", workspace, err)
	}
	firstLibraryID := *workspace.ActiveLibraryID
	secondName := "Registry Scope Alternate"
	secondLibraryRoot := filepath.Join(fixture.Env.Root, "registry-scope-library")
	if _, err := recorder.Backend.CreateLibrary(models.CreateLibraryInput{
		GameRoot: fixture.Env.GameRoot, LibraryRoot: &secondLibraryRoot, Name: &secondName,
	}); err != nil {
		t.Fatalf("create alternate library through production root backend: %v", err)
	}
	workspace, err = recorder.Backend.GetLibraryWorkspace()
	if err != nil || workspace == nil || workspace.ActiveLibraryID == nil {
		t.Fatalf("get alternate Registry library: workspace=%+v err=%v", workspace, err)
	}
	secondLibraryID := *workspace.ActiveLibraryID
	if secondLibraryID == firstLibraryID {
		t.Fatalf("alternate library reused active Registry library ID %q", firstLibraryID)
	}
	if _, err := recorder.Backend.ActivateLibrary(models.ActivateLibraryInput{LibraryID: firstLibraryID}); err != nil {
		t.Fatalf("restore original library through production root backend: %v", err)
	}
	tester.Frame()
	waitForRegistryPaginationAsync(t, state)
	tester.Frame()
	assertRegistryPaginationPage(t, tester, state, 1, true, items)

	enteredScope := make(chan struct{}, 1)
	releaseScope := make(chan struct{})
	released := false
	var holdFirst atomic.Bool
	holdFirst.Store(true)
	defer func() {
		if !released {
			close(releaseScope)
		}
	}()
	recorder.setBeforeScope(func(call registryPaginationSearchCall) {
		if call.Query != registryPaginationQuery || !holdFirst.CompareAndSwap(true, false) {
			return
		}
		select {
		case enteredScope <- struct{}{}:
		default:
		}
		<-releaseScope
	})
	if err := tester.Click("Next page"); err != nil {
		t.Fatalf("start held production Registry page request: %v; UI=%q", err, tester.Texts())
	}
	select {
	case <-enteredScope:
	case <-time.After(5 * time.Second):
		t.Fatalf("production root did not hold the scoped page request before backend admission: %q", tester.Texts())
	}
	settings, err := recorder.Backend.GetSettings()
	if err != nil {
		t.Fatalf("read Registry endpoint before switching scopes: %v", err)
	}
	settings.ForgeEndpoint = alternateServer.URL
	if saved, err := recorder.Backend.SaveSettings(settings); err != nil || saved.ForgeEndpoint != alternateServer.URL {
		t.Fatalf("switch the second scope to its distinct loopback Forge dataset: settings=%+v err=%v", saved, err)
	}
	if _, err := recorder.Backend.ActivateLibrary(models.ActivateLibraryInput{LibraryID: secondLibraryID}); err != nil {
		t.Fatalf("switch authoritative library while Registry request is held: %v", err)
	}
	tester.Frame()
	if state.Page != 1 {
		t.Fatalf("observed authoritative scope change did not reset and refresh the Registry page: page=%d results=%+v UI=%q", state.Page, state.Results, tester.Texts())
	}
	scopeCalls := recorder.scopeSnapshot()
	if len(scopeCalls) == 0 || scopeCalls[len(scopeCalls)-1].LibraryID != secondLibraryID {
		t.Fatalf("replacement search was not planned for the authoritative alternate library %q: %+v", secondLibraryID, scopeCalls)
	}
	close(releaseScope)
	released = true
	recorder.setBeforeScope(nil)

	pageItems := registryPaginationItemsForPage(alternateItems, 1)
	if len(pageItems) == 0 || !waitForDesktopRootText(t, tester, pageItems[0].Name) {
		t.Fatalf("production Registry did not complete a fresh page-1 request for the alternate library and Forge endpoint: UI=%q", tester.Texts())
	}
	waitForRegistryPaginationAsync(t, state)
	tester.Frame()
	assertRegistryPaginationScopePage(t, tester, state, 1, alternateItems)
	searchCalls := recorder.snapshot()
	scopeCalls = recorder.scopeSnapshot()
	if len(searchCalls) < 2 || len(scopeCalls) != len(searchCalls) {
		t.Fatalf("held and replacement scoped searches were not both recorded: calls=%+v scopes=%+v", searchCalls, scopeCalls)
	}
	heldCall, replacementCall := searchCalls[len(searchCalls)-2], searchCalls[len(searchCalls)-1]
	heldScope, replacementScope := scopeCalls[len(scopeCalls)-2], scopeCalls[len(scopeCalls)-1]
	if heldCall.Query != registryPaginationQuery || heldCall.ModPage != 2 || heldCall.AddonPage != 1 || heldCall.ScopeToken == "" || !heldCall.ScopeBound || heldCall.ScopeError == "" || heldScope.LibraryID != firstLibraryID {
		t.Fatalf("held request was not rejected at authoritative admission for its old scope: call=%+v scope=%+v", heldCall, heldScope)
	}
	if replacementCall.Query != registryPaginationQuery || replacementCall.ModPage != 1 || replacementCall.AddonPage != 1 || replacementCall.ScopeToken == "" || !replacementCall.ScopeBound || replacementCall.ScopeError != "" ||
		replacementScope.LibraryID != secondLibraryID || replacementScope.SPTVersion != registryPaginationSPT || replacementScope.Endpoint != alternateServer.URL {
		t.Fatalf("replacement request was not admitted for the authoritative new scope: call=%+v scope=%+v", replacementCall, replacementScope)
	}
	if err := tester.Click("Next page"); err != nil {
		t.Fatalf("advance the replacement scope with its fresh category bounds: %v; UI=%q", err, tester.Texts())
	}
	waitForRegistryPaginationAsync(t, state)
	tester.Frame()
	assertRegistryPaginationScopePage(t, tester, state, 2, alternateItems)
	searchCalls = recorder.snapshot()
	scopeCalls = recorder.scopeSnapshot()
	if len(searchCalls) == 0 || len(scopeCalls) != len(searchCalls) {
		t.Fatalf("replacement page search was not recorded: calls=%+v scopes=%+v", searchCalls, scopeCalls)
	}
	nextCall, nextScope := searchCalls[len(searchCalls)-1], scopeCalls[len(scopeCalls)-1]
	if nextCall.Query != registryPaginationQuery || nextCall.ModPage != 1 || nextCall.AddonPage != 2 || nextCall.ScopeToken == "" ||
		nextScope.LibraryID != secondLibraryID || nextScope.Endpoint != alternateServer.URL || nextCall.ScopeError != "" {
		t.Fatalf("different category bounds after scope switch did not use the replacement page plan: call=%+v scope=%+v", nextCall, nextScope)
	}
	if len(alternateFixture.snapshot()) == 0 {
		t.Fatal("replacement scope did not send requests to its loopback Forge fixture")
	}
}

func assertRegistryPaginationScopePage(t *testing.T, tester *ui.Tester, state *screens.RegistryState, page int, items []registryPaginationItem) {
	t.Helper()
	if state.Page != page || state.Results == nil || state.Results.SPTVersion != registryPaginationSPT {
		t.Fatalf("alternate-scope Registry state = page %d results=%+v; want page %d for SPT %s", state.Page, state.Results, page, registryPaginationSPT)
	}
	modLast := max(1, (registryPaginationItemCount(items, models.ForgeKindMod)+registryPaginationPerPage-1)/registryPaginationPerPage)
	addonLast := max(1, (registryPaginationItemCount(items, models.ForgeKindAddon)+registryPaginationPerPage-1)/registryPaginationPerPage)
	if !tester.HasText(fmt.Sprintf("Page %d of %d", page, max(modLast, addonLast))) {
		t.Fatalf("alternate-scope pager did not use fresh category bounds on page %d: UI=%q", page, tester.Texts())
	}
	if state.Error != "" || tester.HasText("Retry") || tester.HasText("Forge search failed") {
		t.Fatalf("alternate-scope search retained an error: %q UI=%q", state.Error, tester.Texts())
	}
	expected := registryPaginationItemsForPage(items, page)
	got := registryPaginationVisibleResponseItems(state.Results, page)
	gotIDs := make([]string, 0, len(got))
	for _, item := range got {
		gotIDs = append(gotIDs, registryPaginationModelIdentity(item))
	}
	wantIDs := make([]string, 0, len(expected))
	for _, item := range expected {
		wantIDs = append(wantIDs, registryPaginationFixtureIdentity(item))
	}
	sort.Strings(gotIDs)
	sort.Strings(wantIDs)
	if strings.Join(gotIDs, "\n") != strings.Join(wantIDs, "\n") {
		t.Fatalf("alternate-scope page %d identities = %v, want %v", page, gotIDs, wantIDs)
	}
	if int(lastPage(state.Results.Mods.Pagination.LastPage)) != modLast || int(lastPage(state.Results.Addons.Pagination.LastPage)) != addonLast {
		t.Fatalf("alternate-scope last pages = mods %d add-ons %d, want %d and %d", lastPage(state.Results.Mods.Pagination.LastPage), lastPage(state.Results.Addons.Pagination.LastPage), modLast, addonLast)
	}
	wantModPage, wantAddonPage := min(page, modLast), min(page, addonLast)
	if lastPage(state.Results.Mods.Pagination.CurrentPage) != uint32(wantModPage) || lastPage(state.Results.Addons.Pagination.CurrentPage) != uint32(wantAddonPage) {
		t.Fatalf("alternate-scope page %d category responses = %d/%d; want %d/%d", page, lastPage(state.Results.Mods.Pagination.CurrentPage), lastPage(state.Results.Addons.Pagination.CurrentPage), wantModPage, wantAddonPage)
	}
	gotNames := registryPaginationRenderedNames(tester)
	wantNames := registryPaginationExpectedNames(expected, true)
	if strings.Join(gotNames, "\n") != strings.Join(wantNames, "\n") {
		t.Fatalf("alternate-scope page %d rendered names = %v, want %v", page, gotNames, wantNames)
	}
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
