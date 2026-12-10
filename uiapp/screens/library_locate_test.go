package screens

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestLibraryLocateResetsOnlyFiltersThatHideTarget(t *testing.T) {
	libraryID := "library"
	mods := []models.ModSummary{
		{ID: "server-a", LibraryID: libraryID, Name: "server-alpha", Type: models.ModTypeServer, IsEnabled: true},
		{ID: "client-b", LibraryID: libraryID, Name: "client-beta", Type: models.ModTypeClient, IsEnabled: false},
	}
	state := NewLibraryState()
	state.LibraryID = libraryID
	state.View = "list"
	state.Search = "client-beta"
	state.Status = "enabled"
	state.Type = "server"
	state.Selection["server-a"] = true
	state.LocateModID = "client-b"
	backend := &libraryBackend{workspace: &models.LibraryWorkspace{
		ActiveLibraryID: &libraryID,
		ModsByLibraryID: map[string][]models.ModSummary{libraryID: mods},
	}}
	tester := ui.NewTester(func(c *ui.Context) {
		LibraryViewWithState(c, backend, uiapp.Light(), state, nil, nil)
	}, 1200, 800)
	tester.Frame()

	if state.Search != "client-beta" || state.Status != "all" || state.Type != "all" {
		t.Fatalf("locate filters = search %q, status %q, type %q; want matching search retained and only hiding status/type cleared", state.Search, state.Status, state.Type)
	}
	if !state.Selection["server-a"] {
		t.Fatal("locate changed the existing selection")
	}
	if _, visible := tester.Find("Mod row: client-beta"); !visible {
		t.Fatalf("located disabled client row is hidden: %q", tester.Texts())
	}
	if _, visible := tester.Find("Mod row: server-alpha"); visible {
		t.Fatalf("nonmatching server row remains visible: %q", tester.Texts())
	}
	if !tester.Focused("Mod row: client-beta") {
		t.Fatalf("locate did not focus the exact target row: %q", tester.Texts())
	}
}

func TestLibraryLocateIgnoresMissingModID(t *testing.T) {
	libraryID := "library"
	mods := []models.ModSummary{{ID: "server-a", LibraryID: libraryID, Name: "server-alpha", Type: models.ModTypeServer, IsEnabled: true}}
	state := NewLibraryState()
	state.LibraryID = libraryID
	state.View = "list"
	state.Search = "keep-search"
	state.Status = "enabled"
	state.Type = "server"
	state.Selection["server-a"] = true
	state.LocateModID = "missing-mod"
	backend := &libraryBackend{workspace: &models.LibraryWorkspace{
		ActiveLibraryID: &libraryID,
		ModsByLibraryID: map[string][]models.ModSummary{libraryID: mods},
	}}
	ui.NewTester(func(c *ui.Context) {
		LibraryViewWithState(c, backend, uiapp.Light(), state, nil, nil)
	}, 1200, 800)

	if state.LocateModID != "" {
		t.Fatalf("missing locate ID remains pending: %q", state.LocateModID)
	}
	if state.Search != "keep-search" || state.Status != "enabled" || state.Type != "server" {
		t.Fatalf("missing locate ID changed filters: search %q, status %q, type %q", state.Search, state.Status, state.Type)
	}
	if !state.Selection["server-a"] {
		t.Fatal("missing locate ID changed the existing selection")
	}
}

func TestLibraryLocateClearsMissingIDWhenNoLibraryIsActive(t *testing.T) {
	state := NewLibraryState()
	state.Search = "keep-search"
	state.Status = "enabled"
	state.Type = "server"
	state.Selection["selected-mod"] = true
	state.LocateModID = "missing-mod"
	backend := &libraryBackend{workspace: &models.LibraryWorkspace{}}
	tester := ui.NewTester(func(c *ui.Context) {
		LibraryViewWithState(c, backend, uiapp.Light(), state, nil, nil)
	}, 1200, 800)
	tester.Frame()

	if state.LocateModID != "" {
		t.Fatalf("missing locate ID remains pending without an active library: %q", state.LocateModID)
	}
	if state.Search != "keep-search" || state.Status != "enabled" || state.Type != "server" {
		t.Fatalf("missing locate ID changed filters without an active library: search %q, status %q, type %q", state.Search, state.Status, state.Type)
	}
	if !state.Selection["selected-mod"] {
		t.Fatal("missing locate ID changed selection without an active library")
	}
}

func TestLibraryLocatePreservesMatchingFilters(t *testing.T) {
	libraryID := "library"
	mods := []models.ModSummary{
		{ID: "server-a", LibraryID: libraryID, Name: "server-alpha", Type: models.ModTypeServer, IsEnabled: true},
		{ID: "client-b", LibraryID: libraryID, Name: "client-beta", Type: models.ModTypeClient, IsEnabled: false},
	}
	state := NewLibraryState()
	state.LibraryID = libraryID
	state.View = "list"
	state.Search = "client"
	state.Status = "disabled"
	state.Type = "client"
	state.Selection["server-a"] = true
	state.LocateModID = "client-b"
	backend := &libraryBackend{workspace: &models.LibraryWorkspace{
		ActiveLibraryID: &libraryID,
		ModsByLibraryID: map[string][]models.ModSummary{libraryID: mods},
	}}
	tester := ui.NewTester(func(c *ui.Context) {
		LibraryViewWithState(c, backend, uiapp.Light(), state, nil, nil)
	}, 1200, 800)
	tester.Frame()

	if state.Search != "client" || state.Status != "disabled" || state.Type != "client" {
		t.Fatalf("locate changed matching filters: search %q, status %q, type %q", state.Search, state.Status, state.Type)
	}
	if !state.Selection["server-a"] {
		t.Fatal("locate changed the existing selection")
	}
	if !tester.Focused("Mod row: client-beta") {
		t.Fatalf("matching-filter locate did not focus target: %q", tester.Texts())
	}
}

func TestLibraryLocateClearsOnlySearchThatHidesTarget(t *testing.T) {
	libraryID := "library"
	mods := []models.ModSummary{
		{ID: "server-a", LibraryID: libraryID, Name: "server-alpha", Type: models.ModTypeServer, IsEnabled: true},
		{ID: "client-b", LibraryID: libraryID, Name: "client-beta", Type: models.ModTypeClient, IsEnabled: false},
	}
	state := NewLibraryState()
	state.LibraryID = libraryID
	state.View = "list"
	state.Search = "server-alpha"
	state.Status = "disabled"
	state.Type = "client"
	state.Selection["server-a"] = true
	state.LocateModID = "client-b"
	backend := &libraryBackend{workspace: &models.LibraryWorkspace{
		ActiveLibraryID: &libraryID,
		ModsByLibraryID: map[string][]models.ModSummary{libraryID: mods},
	}}
	tester := ui.NewTester(func(c *ui.Context) {
		LibraryViewWithState(c, backend, uiapp.Light(), state, nil, nil)
	}, 1200, 800)
	tester.Frame()

	if state.Search != "" || state.Status != "disabled" || state.Type != "client" {
		t.Fatalf("locate filters = search %q, status %q, type %q; want only hiding search cleared", state.Search, state.Status, state.Type)
	}
	if !state.Selection["server-a"] {
		t.Fatal("locate changed the existing selection")
	}
	if !tester.Focused("Mod row: client-beta") {
		t.Fatalf("locate did not focus target after clearing only search: %q", tester.Texts())
	}
}
