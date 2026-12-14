//go:build e2e && !server

package main

import (
	"encoding/json"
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

type registryPaginationEventRelay struct {
	target  *uiapp.EventBus
	mu      sync.Mutex
	holding bool
	held    []uiapp.Event
	err     error
}

func (r *registryPaginationEventRelay) forward(event uiapp.Event) {
	if event.Kind == uiapp.EventWorkspace {
		r.mu.Lock()
		if r.holding {
			r.held = append(r.held, event)
			r.mu.Unlock()
			return
		}
		r.mu.Unlock()
	}
	if err := r.target.PublishRaw(event.Kind, event.Data); err != nil {
		r.mu.Lock()
		r.err = err
		r.mu.Unlock()
	}
}

func (r *registryPaginationEventRelay) holdWorkspaceEvents() {
	r.mu.Lock()
	r.holding = true
	r.held = nil
	r.mu.Unlock()
}

func (r *registryPaginationEventRelay) takeHeldWorkspaceEvents() []uiapp.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.holding = false
	events := append([]uiapp.Event(nil), r.held...)
	r.held = nil
	return events
}

func (r *registryPaginationEventRelay) publishWorkspaceEvents(events ...uiapp.Event) error {
	for _, event := range events {
		if err := r.target.PublishRaw(event.Kind, event.Data); err != nil {
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

func assertRegistryPaginationStaleABAPaginationAdmissionChange(
	t *testing.T,
	tester *ui.Tester,
	state *screens.RegistryState,
	recorder *registryPaginationSearchRecorder,
	desktopBackend uiapp.Backend,
	relay *registryPaginationEventRelay,
	fixture *testkit.Fixture,
	endpoint string,
	forgeFixture *registryPaginationForgeFixture,
	items []registryPaginationItem,
) {
	t.Helper()
	if state == nil || state.Results == nil || state.Page != 1 {
		t.Fatalf("Registry must start the stale-token journey on page one: state=%+v", state)
	}
	if err := tester.Click("Next page"); err != nil {
		t.Fatalf("open page two before the Registry scope changes: %v; UI=%q", err, tester.Texts())
	}
	pageTwoItems := registryPaginationItemsForPage(items, 2)
	if len(pageTwoItems) == 0 || !waitForDesktopRootText(t, tester, pageTwoItems[0].Name) {
		t.Fatalf("second Registry page did not load before the stale-token journey: UI=%q", tester.Texts())
	}
	waitForRegistryPaginationAsync(t, state)
	tester.Frame()
	assertRegistryPaginationPage(t, tester, state, 2, true, items)
	if len(state.Results.Mods.Items) == 0 {
		t.Fatal("second Registry page has no mod to open in the inspector")
	}
	selected := state.Results.Mods.Items[0]
	if err := tester.Click(selected.Name); err != nil {
		t.Fatalf("open the page-two Registry inspector before the scope changes: %v; UI=%q", err, tester.Texts())
	}
	if !waitForDesktopRootText(t, tester, "Registry pagination detail fixture") {
		t.Fatalf("page-two Registry inspector did not load from the loopback Forge fixture: UI=%q", tester.Texts())
	}
	waitForRegistryPaginationAsync(t, state)
	tester.Frame()
	if state.Detail == nil || state.SelectedItem == nil || state.SelectedItem.ID != selected.ID || state.Results.ScopeToken == "" {
		t.Fatalf("page and inspector were not established before the scope changes: page=%d selected=%+v detail=%+v results=%+v", state.Page, state.SelectedItem, state.Detail, state.Results)
	}
	if _, ok := tester.AccessByRole(ui.RoleComplementary, "Registry details"); !ok {
		t.Fatalf("Registry inspector was not rendered before the scope changes: UI=%q", tester.Texts())
	}
	preABAPaginationToken := state.Results.ScopeToken
	preABASessionWorkspace, preABASessionGeneration := recorder.RegistrySearchSnapshot()
	if preABASessionWorkspace == nil || preABASessionWorkspace.RegistryScopeToken == "" ||
		preABASessionWorkspace.Settings.ForgeEndpoint != endpoint || preABASessionWorkspace.ActiveLibraryID == nil {
		t.Fatalf("pre-ABA root session did not retain the original A admission: workspace=%+v generation=%d", preABASessionWorkspace, preABASessionGeneration)
	}
	preABAAdmissionToken := preABASessionWorkspace.RegistryScopeToken
	firstLibraryID := *preABASessionWorkspace.ActiveLibraryID
	searchCallsBefore := len(recorder.snapshot())
	forgeRequestsBefore := len(forgeFixture.snapshot())

	alternateServer, _ := newRegistryPaginationForgeServer(registryPaginationAlternateItems())
	defer alternateServer.Close()
	relay.holdWorkspaceEvents()
	settings, err := desktopBackend.GetSettings()
	if err != nil {
		t.Fatalf("read settings before real A→B→A Registry changes: %v", err)
	}
	settings.ForgeEndpoint = alternateServer.URL
	if saved, err := desktopBackend.SaveSettings(settings); err != nil || saved.ForgeEndpoint != alternateServer.URL {
		t.Fatalf("change the real Registry scope from A to loopback B: settings=%+v err=%v", saved, err)
	}
	settings.ForgeEndpoint = endpoint
	if saved, err := desktopBackend.SaveSettings(settings); err != nil || saved.ForgeEndpoint != endpoint {
		t.Fatalf("change the real Registry scope from B back to A: settings=%+v err=%v", saved, err)
	}
	archive := fixture.WriteArchive("registry-pagination-aba-ordinary-event", "package.json")
	accepted, err := desktopBackend.InstallModArchives(models.InstallModArchivesInput{
		TaskID: "registry-pagination-aba-ordinary-event", LibraryID: firstLibraryID, ArchivePaths: []string{archive},
	})
	if err != nil || accepted == nil || !accepted.Accepted {
		t.Fatalf("produce a real ordinary A workspace event after A→B→A: accepted=%+v err=%v", accepted, err)
	}
	fixture.App.Library.Wait()

	held := relay.takeHeldWorkspaceEvents()
	if err := relay.publishWorkspaceEvents(); err != nil {
		t.Fatalf("relay recorded backend events before reordering: %v", err)
	}
	type workspaceDelivery struct {
		event     uiapp.Event
		workspace models.WorkspaceEvent
	}
	var scopeEvents []workspaceDelivery
	var ordinaryEvent *workspaceDelivery
	for _, event := range held {
		if event.Kind != uiapp.EventWorkspace {
			t.Fatalf("held backend event kind=%q; want workspace", event.Kind)
		}
		var workspace models.WorkspaceEvent
		if err := json.Unmarshal(event.Data, &workspace); err != nil {
			t.Fatalf("decode actual backend workspace event: %v", err)
		}
		delivery := workspaceDelivery{event: event, workspace: workspace}
		switch workspace.Type {
		case models.WorkspaceEventRegistryScopeChanged:
			scopeEvents = append(scopeEvents, delivery)
		case models.WorkspaceEventModInstallCompleted:
			if ordinaryEvent != nil {
				t.Fatal("held more than one ordinary backend workspace event")
			}
			ordinaryEvent = &delivery
		default:
			t.Fatalf("unexpected actual backend workspace event while holding A→B→A: %+v", workspace)
		}
	}
	if len(scopeEvents) != 2 || ordinaryEvent == nil {
		t.Fatalf("captured actual A→B→A and ordinary workspace events=%+v; want two scope events and one install completion", held)
	}
	scopeB, scopeA := scopeEvents[0], scopeEvents[1]
	if scopeB.workspace.Workspace.Settings.ForgeEndpoint != alternateServer.URL || scopeA.workspace.Workspace.Settings.ForgeEndpoint != endpoint ||
		scopeB.workspace.Workspace.RegistryScopeToken == "" || scopeA.workspace.Workspace.RegistryScopeToken == "" ||
		ordinaryEvent.workspace.Workspace.RegistryScopeToken != "" ||
		!(scopeB.workspace.Workspace.WorkspaceRevision < scopeA.workspace.Workspace.WorkspaceRevision &&
			scopeA.workspace.Workspace.WorkspaceRevision < ordinaryEvent.workspace.Workspace.WorkspaceRevision) {
		t.Fatalf("actual event history was not A→B→A followed by a newer ordinary A snapshot: B=%+v A=%+v ordinary=%+v", scopeB.workspace, scopeA.workspace, ordinaryEvent.workspace)
	}
	if scopeA.workspace.Workspace.RegistryScopeToken == preABAAdmissionToken {
		t.Fatal("real return-to-A scope event reused the pre-ABA admission proof")
	}
	if err := relay.publishWorkspaceEvents(ordinaryEvent.event, scopeB.event, scopeA.event); err != nil {
		t.Fatalf("replay actual workspace events with the newer ordinary A event first: %v", err)
	}
	tester.Frame()
	sessionAfterReorder, generationAfterReorder := recorder.RegistrySearchSnapshot()
	if sessionAfterReorder == nil || sessionAfterReorder.WorkspaceRevision != ordinaryEvent.workspace.Workspace.WorkspaceRevision ||
		sessionAfterReorder.RegistryScopeToken != preABAAdmissionToken || generationAfterReorder != preABASessionGeneration {
		t.Fatalf("reordered actual events changed the stale A admission proof: workspace=%+v generation=%d; want revision %d and generation %d", sessionAfterReorder, generationAfterReorder, ordinaryEvent.workspace.Workspace.WorkspaceRevision, preABASessionGeneration)
	}
	if state.Page != 2 || state.Detail == nil || state.SelectedItem == nil || state.Results == nil || state.Results.ScopeToken != preABAPaginationToken {
		t.Fatalf("older scope events reset the Registry before the stale token was requested: page=%d selected=%+v detail=%+v results=%+v", state.Page, state.SelectedItem, state.Detail, state.Results)
	}
	if _, ok := tester.AccessByRole(ui.RoleComplementary, "Registry details"); !ok {
		t.Fatalf("Registry inspector disappeared before stale pagination admission: UI=%q", tester.Texts())
	}

	// The Registry-scoped dialog now blocks the pager. Dismiss it without
	// refreshing the stale token: the page request must still be rejected.
	if next, ok := tester.AccessByRole(ui.RoleButton, "Next page"); !ok || !next.Disabled {
		t.Fatalf("covered pager is not blocked: %+v", next)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if state.Detail != nil || state.Page != 2 || state.Results == nil || state.Results.ScopeToken != preABAPaginationToken {
		t.Fatal("closing the inspector must leave the stale pagination token intact")
	}

	replacementStarted := make(chan struct{}, 1)
	releaseReplacement := make(chan struct{})
	var holdReplacement atomic.Bool
	release := sync.OnceFunc(func() { close(releaseReplacement) })
	holdReplacement.Store(true)
	defer func() {
		release()
		recorder.setBeforeScope(nil)
	}()
	recorder.setBeforeScope(func(call registryPaginationSearchCall) {
		if call.Query != registryPaginationQuery || call.ModPage != 1 || !holdReplacement.CompareAndSwap(true, false) {
			return
		}
		replacementStarted <- struct{}{}
		<-releaseReplacement
	})
	if err := tester.Click("Next page"); err != nil {
		t.Fatalf("request page three with the pre-ABA pagination token: %v; UI=%q", err, tester.Texts())
	}
	deadline := time.After(5 * time.Second)
waiting:
	for {
		tester.Frame()
		select {
		case <-replacementStarted:
			break waiting
		case <-deadline:
			t.Fatalf("stale pre-ABA pagination error did not launch the replacement page-one search: UI=%q", tester.Texts())
		default:
			time.Sleep(time.Millisecond)
		}
	}
	if state.Page != 1 || state.Results != nil || state.Detail != nil || state.SelectedItem != nil || !state.Loading {
		t.Fatalf("rendered Registry did not reset page and inspector before replacement results: page=%d results=%+v selected=%+v detail=%+v loading=%t UI=%q", state.Page, state.Results, state.SelectedItem, state.Detail, state.Loading, tester.Texts())
	}
	if tester.HasText("Registry pagination detail fixture") {
		t.Fatalf("stale Registry inspector remained rendered after scope authority changed: UI=%q", tester.Texts())
	}

	if requests := len(forgeFixture.snapshot()); requests != forgeRequestsBefore {
		t.Fatalf("stale request reached Forge before the replacement search: got %d new requests", requests-forgeRequestsBefore)
	}

	release()
	recorder.setBeforeScope(nil)
	pageOneItems := registryPaginationItemsForPage(items, 1)
	if len(pageOneItems) == 0 || !waitForDesktopRootText(t, tester, pageOneItems[0].Name) {
		t.Fatalf("fresh page-one Registry search did not render after stale-token recovery: UI=%q", tester.Texts())
	}
	waitForRegistryPaginationAsync(t, state)
	tester.Frame()
	assertRegistryPaginationPage(t, tester, state, 1, true, items)
	if state.Detail != nil || state.SelectedItem != nil {
		t.Fatalf("replacement page-one search retained the stale inspector: selected=%+v detail=%+v", state.SelectedItem, state.Detail)
	}
	if _, ok := tester.AccessByRole(ui.RoleComplementary, "Registry details"); ok {
		t.Fatalf("stale inspector remained accessible after page-one replacement: UI=%q", tester.Texts())
	}
	updatedWorkspace, updatedGeneration := recorder.RegistrySearchSnapshot()
	if updatedWorkspace == nil || updatedWorkspace.RegistryScopeToken == "" || updatedWorkspace.RegistryScopeToken == preABAAdmissionToken || updatedGeneration <= preABASessionGeneration {
		t.Fatalf("real stale-token error did not install a new authoritative A admission: workspace=%+v generation=%d", updatedWorkspace, updatedGeneration)
	}
	if state.Results.ScopeToken == preABAPaginationToken || state.Results.ScopeToken == "" || state.Results.ScopeTokenStale {
		t.Fatalf("replacement search retained the pre-ABA pagination proof: %+v", state.Results)
	}
	searchCalls := recorder.snapshot()
	scopeCalls := recorder.scopeSnapshot()
	if len(searchCalls) != searchCallsBefore+2 || len(scopeCalls) != len(searchCalls) {
		t.Fatalf("expected one stale request and one replacement: new calls=%d, scoped=%d", len(searchCalls)-searchCallsBefore, len(scopeCalls)-searchCallsBefore)
	}
	staleCall, replacementCall := searchCalls[searchCallsBefore], searchCalls[searchCallsBefore+1]
	staleScope, replacementScope := scopeCalls[searchCallsBefore], scopeCalls[searchCallsBefore+1]
	if staleCall.Query != registryPaginationQuery || staleCall.ModPage != 3 || staleCall.AddonPage != 1 ||
		staleCall.ScopeToken != preABAPaginationToken || !staleCall.ScopeBound || staleCall.ScopeError != "RegistrySearchScopeChanged" ||
		staleScope.LibraryID != firstLibraryID || staleScope.Endpoint != endpoint {
		t.Fatalf("pre-ABA page-three token was not rejected at real root admission: call=%+v scope=%+v", staleCall, staleScope)
	}
	if replacementCall.Query != registryPaginationQuery || replacementCall.ModPage != 1 || replacementCall.AddonPage != 1 ||
		replacementCall.ScopeToken == "" || replacementCall.ScopeToken == preABAPaginationToken || !replacementCall.ScopeBound || replacementCall.ScopeError != "" ||
		replacementScope.LibraryID != firstLibraryID || replacementScope.Endpoint != endpoint || replacementScope.SPTVersion != registryPaginationSPT {
		t.Fatalf("replacement request was not admitted with the authoritative A scope: call=%+v scope=%+v", replacementCall, replacementScope)
	}
	// A's page one is already in the Forge client cache. Verify the new
	// authority at the command boundary; it must not cause a live request.
	if count := len(forgeFixture.snapshot()); count != forgeRequestsBefore {
		t.Fatalf("stale admission or cached replacement made %d unexpected Forge requests", count-forgeRequestsBefore)
	}
}
