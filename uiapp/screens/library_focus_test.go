package screens

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestLibraryLocateFocusesExactModRow(t *testing.T) {
	id := "lib"
	b := &libraryBackend{workspace: &models.LibraryWorkspace{ActiveLibraryID: &id, ModsByLibraryID: map[string][]models.ModSummary{id: {{ID: "mod", LibraryID: id, Name: "Example Mod", Type: models.ModTypeClient}}}}}
	state := NewLibraryState()
	state.View = "list"
	state.LocateModID = "mod"
	tester := ui.NewTester(func(c *ui.Context) { LibraryViewWithState(c, b, uiapp.Light(), state, nil, nil) }, 1200, 800)
	if state.LocateModID != "" {
		t.Fatal("locate request was not consumed")
	}
	tester.Frame()
	rowMatches := 0
	rowFocused := false
	nodes := tester.AccessAll()
	for _, node := range nodes {
		if node.Role == ui.RoleGroup && node.Name == "Mod row: Example Mod" {
			rowMatches++
			rowFocused = node.Focused
		}
	}
	if rowMatches != 1 || !rowFocused {
		t.Fatalf("exact located mod row focus = %t for %d matching nodes; tree=%+v", rowFocused, rowMatches, nodes)
	}
}
