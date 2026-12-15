package screens

import (
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

type registryBrowseTestBackend struct {
	*registryBackend
	catalogueCalls atomic.Int32
	selections     chan []string
}

func (b *registryBrowseTestBackend) ForgeSPTVersions() ([]string, error) {
	b.catalogueCalls.Add(1)
	return []string{"4.0.11", "3.11.4"}, nil
}

func (b *registryBrowseTestBackend) ForgeSearchForScope(q string, mod, addon, per uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	b.selections <- browseSPT
	return b.registryBackend.ForgeSearchForScope(q, mod, addon, per, libraryID, sptVersion, endpoint, token)
}

func TestRegistrySPTSelectorSearchesOnChoice(t *testing.T) {
	backend := &registryBrowseTestBackend{registryBackend: &registryBackend{}, selections: make(chan []string, 8)}
	state := registryState(backend.registryBackend)
	state.Backend = backend
	active := "4.0.11"
	backend.workspace.Libraries[0].Summary.SPTVersion = &active
	tester := ui.NewTester(func() { registryPageForTest(state) }, 1100, 800)
	waitForText(t, tester, locales.RegistryEmptyResultsTitle())
	if filter := <-backend.selections; len(filter) != 0 || backend.catalogueCalls.Load() != 0 {
		t.Fatalf("default search overrides library or fetches catalogue: filter=%v, catalogue requests=%d", filter, backend.catalogueCalls.Load())
	}

	choose := func(option string) {
		t.Helper()
		control, ok := tester.AccessByRole(ui.RolePopUpButton, locales.RegistryToolbarSptFilterLabel())
		if !ok {
			t.Fatalf("missing version picker: %q", tester.Texts())
		}
		tester.ClickAt(ui.Point{X: control.Bounds.X + control.Bounds.W/2, Y: control.Bounds.Y + control.Bounds.H/2})
		waitForText(t, tester, option)
		row, ok := tester.AccessByRole(ui.RoleListItem, option)
		if !ok || !row.Selectable {
			t.Fatalf("missing selectable option %s: %q", option, tester.Texts())
		}
		tester.ClickAt(ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y + row.Bounds.H/2})
		waitForText(t, tester, locales.RegistryEmptyResultsTitle())
	}
	choose(locales.RegistryBadgeSpt("3.11.4"))
	if filter := <-backend.selections; len(filter) != 1 || filter[0] != "3.11.4" {
		t.Fatalf("older version was not searched: %v", filter)
	}
	choose(locales.RegistryToolbarSptAll())
	if filter := <-backend.selections; len(filter) != 1 || filter[0] != "" {
		t.Fatalf("all-versions choice did not clear browse filter: %v", filter)
	}
	choose(locales.RegistryToolbarSptLibrary())
	if filter := <-backend.selections; len(filter) != 0 {
		t.Fatalf("active library choice still overrides filter: %v", filter)
	}
	if calls := backend.catalogueCalls.Load(); calls != 1 {
		t.Fatalf("catalogue fetched %d times; want one fetch on first open", calls)
	}
}
