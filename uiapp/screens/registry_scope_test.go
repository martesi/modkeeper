package screens

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
)

type registryInspectorBackend struct {
	*registryBackend
	detail   func(string, uint32) (*models.ForgeDetail, error)
	versions func(string, uint32, uint32) (*models.ForgeVersionsPage, error)
}

type registryInspectorSessionBackend struct {
	*registryInspectorBackend
	mu         sync.Mutex
	workspace  *models.LibraryWorkspace
	generation uint64
}

func (b *registryInspectorSessionBackend) RegistrySearchSnapshot() (*models.LibraryWorkspace, uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.workspace == nil {
		return nil, b.generation
	}
	workspace := *b.workspace
	return &workspace, b.generation
}

func (b *registryInspectorSessionBackend) setSnapshot(workspace *models.LibraryWorkspace, generation uint64) {
	b.mu.Lock()
	b.workspace = workspace
	b.generation = generation
	b.mu.Unlock()
}

func (b *registryInspectorBackend) ForgeModDetail(kind string, id uint32) (*models.ForgeDetail, error) {
	if b.detail == nil {
		return nil, errors.New("detail fixture is not configured")
	}
	return b.detail(kind, id)
}

func (b *registryInspectorBackend) ForgeModVersions(kind string, id, page uint32) (*models.ForgeVersionsPage, error) {
	if b.versions == nil {
		return nil, errors.New("version fixture is not configured")
	}
	return b.versions(kind, id, page)
}

func (b *registryInspectorBackend) ForgeAddonVersions(id, page uint32) (*models.ForgeVersionsPage, error) {
	return b.ForgeModVersions(string(models.ForgeKindAddon), id, page)
}

func TestRegistryScopeResetClearsInspectorAndIgnoresHeldDetail(t *testing.T) {
	base := &registryBackend{}
	base.search = func(string, uint32, uint32, uint32) (*models.ForgeSearchResponse, error) {
		return responseWithMod("Current endpoint result"), nil
	}
	detailStarted := make(chan struct{})
	releaseDetail := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseDetail) }) }
	defer release()
	backend := &registryInspectorBackend{
		registryBackend: base,
		detail: func(kind string, id uint32) (*models.ForgeDetail, error) {
			close(detailStarted)
			<-releaseDetail
			return &models.ForgeDetail{Kind: models.ForgeKind(kind), ID: id, Name: "Old endpoint detail"}, nil
		},
		versions: func(kind string, id, _ uint32) (*models.ForgeVersionsPage, error) {
			return &models.ForgeVersionsPage{Kind: models.ForgeKind(kind), ItemID: id}, nil
		},
	}
	state := registryState(base)
	state.Backend = backend
	oldResponse := responseWithMod("Old endpoint result")
	state.Results = oldResponse
	state.resultsScope, state.resultsScopeKnown = registrySearchScopeFor(state.Query, base.workspace)
	bindRegistryTestResultsScope(state)
	state.resultsPage, state.resultsModPage, state.resultsAddonPage = 1, 1, 1
	state.resultsPageKnown = true
	oldItem := oldResponse.Mods.Items[0]
	state.SelectedItem = &oldItem
	state.Detail = &models.ForgeDetail{Kind: models.ForgeKindMod, ID: oldItem.ID, Name: "Old inspector"}
	state.Versions = &models.ForgeVersionsPage{Kind: models.ForgeKindMod, ItemID: oldItem.ID}
	state.SelectedVersion = &models.ForgeVersion{Kind: models.ForgeKindMod, ItemID: oldItem.ID, ID: 8}
	state.ConfirmIncompatible = true
	state.PendingLibraryID = "lib"
	state.MatchLocalModID = "old-local-mod"
	initialOpenGeneration := state.openGeneration
	base.workspace.Settings.ForgeEndpoint = "http://127.0.0.1:12345"

	tester := ui.NewTester(func() { RegistryView(state) }, 1000, 800)
	if state.SelectedItem != nil || state.Detail != nil || state.Versions != nil || state.SelectedVersion != nil || state.ConfirmIncompatible || state.PendingLibraryID != "" || state.MatchLocalModID != "" {
		t.Fatalf("scope reset retained inspector or install-confirmation state: %+v", state)
	}
	if state.openGeneration != initialOpenGeneration+1 {
		t.Fatalf("scope reset detail generation=%d; want %d", state.openGeneration, initialOpenGeneration+1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	if err := state.WaitForAsyncWorkForTesting(ctx); err != nil {
		cancel()
		t.Fatalf("wait for new-scope search: %v", err)
	}
	cancel()
	tester.Frame()
	if err := tester.Click("Current endpoint result"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-detailStarted:
	case <-time.After(time.Second):
		t.Fatal("held detail request did not start")
	}
	heldGeneration := state.openGeneration
	base.workspace.Settings.ForgeEndpoint = "http://127.0.0.1:12346"
	state.Refresh()
	tester.Frame()
	if state.openGeneration <= heldGeneration || state.SelectedItem != nil || state.Detail != nil || state.Versions != nil {
		t.Fatalf("new scope did not invalidate the held inspector request: generation=%d selected=%+v detail=%+v versions=%+v", state.openGeneration, state.SelectedItem, state.Detail, state.Versions)
	}
	release()
	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := state.WaitForAsyncWorkForTesting(ctx); err != nil {
		t.Fatalf("wait for the held old-scope detail response: %v", err)
	}
	tester.Frame()
	if state.SelectedItem != nil || state.Detail != nil || state.Versions != nil || tester.HasText("Old endpoint detail") {
		t.Fatalf("late old-endpoint detail repopulated the inspector: selected=%+v detail=%+v versions=%+v UI=%q", state.SelectedItem, state.Detail, state.Versions, tester.Texts())
	}
}

func TestRegistryIgnoresHeldInspectorAfterServerScopeGenerationChangesWithSameScope(t *testing.T) {
	base := &registryBackend{}
	detailStarted := make(chan struct{})
	releaseDetail := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseDetail) }) }
	defer release()
	inspector := &registryInspectorBackend{
		registryBackend: base,
		detail: func(kind string, id uint32) (*models.ForgeDetail, error) {
			close(detailStarted)
			<-releaseDetail
			return &models.ForgeDetail{Kind: models.ForgeKind(kind), ID: id, Name: "Old generation detail"}, nil
		},
		versions: func(kind string, id, _ uint32) (*models.ForgeVersionsPage, error) {
			return &models.ForgeVersionsPage{Kind: models.ForgeKind(kind), ItemID: id}, nil
		},
	}
	state := registryState(base)
	initialWorkspace := *base.workspace
	initialWorkspace.RegistryScopeToken = "admission-proof-A-generation-1"
	backend := &registryInspectorSessionBackend{registryInspectorBackend: inspector, workspace: &initialWorkspace, generation: 1}
	state.Backend = backend
	state.Query, state.debounceQuery = "same visible scope", "same visible scope"
	state.Results = responseWithMod("Held scope result")
	bindRegistryTestResultsScope(state)
	tester := ui.NewTester(func() { RegistryView(state) }, 1000, 800)
	if err := tester.Click("Held scope result"); err != nil {
		t.Fatalf("open the Registry inspector before the generation change: %v; UI=%q", err, tester.Texts())
	}
	select {
	case <-detailStarted:
	case <-time.After(time.Second):
		t.Fatal("held Registry detail request did not start")
	}

	updatedWorkspace := initialWorkspace
	updatedWorkspace.WorkspaceRevision++
	updatedWorkspace.RegistryScopeToken = "admission-proof-A-generation-3"
	backend.setSnapshot(&updatedWorkspace, 2)
	state.Refresh()
	tester.Frame()
	if state.Detail != nil || state.SelectedItem != nil || state.openGeneration < 2 {
		t.Fatalf("same-scope server generation change did not clear the old inspector: generation=%d selected=%+v detail=%+v", state.openGeneration, state.SelectedItem, state.Detail)
	}

	release()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := state.WaitForAsyncWorkForTesting(ctx); err != nil {
		t.Fatalf("wait for held inspector and replacement search: %v", err)
	}
	tester.Frame()
	if state.Detail != nil || state.SelectedItem != nil || tester.HasText("Old generation detail") {
		t.Fatalf("late inspector result crossed the server scope-generation boundary: selected=%+v detail=%+v UI=%q", state.SelectedItem, state.Detail, tester.Texts())
	}
}
