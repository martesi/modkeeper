package logic

import "testing"

func TestVisibleLibraryModsComposeFiltersAndSort(t *testing.T) {
	mods := []LibraryMod{{ID: "old", Name: "Zulu", Type: "server", Enabled: true, InstalledAt: "2026-01-01T10:00:00Z"}, {ID: "new", Name: "Alpha", Type: "client", Enabled: false, InstalledAt: "2026-02-01T10:00:00Z"}}
	got := VisibleLibraryMods(mods, LibraryFilters{Search: "z", Status: "enabled", Type: "server", Sort: "installed-desc"})
	if len(got) != 1 || got[0].ID != "old" {
		t.Fatalf("visible mods = %#v", got)
	}
}

func TestPrepareLocateLibraryModClearsOnlyHidingFilters(t *testing.T) {
	mod := LibraryMod{ID: "a", Name: "Alpha", Type: "server", Enabled: true}
	got := PrepareLocateLibraryMod(mod, LibraryFilters{Search: "missing", Status: "disabled", Type: "client", SelectedIDs: []string{"kept"}})
	if got.Search != "" || got.Status != "all" || got.Type != "all" {
		t.Fatalf("recovery filters = %#v", got)
	}
	if got.RevealModID != "a" || !equalStrings(got.SelectedIDs, []string{"kept"}) {
		t.Fatalf("locate lost reveal/selection: %#v", got)
	}
}

func TestLibraryNameSortUsesLocaleNumericOrdering(t *testing.T) {
	mods := []LibraryMod{{ID: "zoo", Name: "Zoo 10"}, {ID: "eclair", Name: "Éclair 2"}, {ID: "eclair1", Name: "Éclair 10"}}
	got := VisibleLibraryMods(mods, LibraryFilters{Sort: "name-asc"})
	if ids := []string{got[0].ID, got[1].ID, got[2].ID}; !equalStrings(ids, []string{"eclair", "eclair1", "zoo"}) {
		t.Fatalf("locale-aware numeric order = %v", ids)
	}
}

func TestLocatePreservesSelectionAndSetsRevealTarget(t *testing.T) {
	state := LibraryRecoveryState{Search: "missing", Status: "disabled", Type: "client", SelectedIDs: []string{"other"}}
	got := PrepareLocateLibraryMod(LibraryMod{ID: "target", Name: "Target", Type: "server", Enabled: true}, LibraryFilters{Search: state.Search, Status: state.Status, Type: state.Type, SelectedIDs: state.SelectedIDs})
	if got.RevealModID != "target" || !equalStrings(got.SelectedIDs, state.SelectedIDs) || got.Search != "" || got.Status != "all" || got.Type != "all" {
		t.Fatalf("locate state = %#v", got)
	}
}

func TestClearingLibraryFiltersPreservesSelection(t *testing.T) {
	initial := LibraryRecoveryState{Search: "zulu", Status: "enabled", Type: "server", SelectedIDs: []string{"selected"}}
	searchCleared := ClearLibrarySearch(initial)
	if searchCleared.Search != "" || searchCleared.Status != initial.Status || searchCleared.Type != initial.Type || !equalStrings(searchCleared.SelectedIDs, initial.SelectedIDs) {
		t.Fatalf("search recovery changed unrelated state: %#v", searchCleared)
	}
	filtersCleared := ClearLibraryFilters(initial)
	if filtersCleared.Search != initial.Search || filtersCleared.Status != "all" || filtersCleared.Type != "all" || !equalStrings(filtersCleared.SelectedIDs, initial.SelectedIDs) {
		t.Fatalf("filter recovery changed unrelated state: %#v", filtersCleared)
	}
}

func TestLibrarySortModesKeepInvalidDatesLast(t *testing.T) {
	mods := []LibraryMod{
		{ID: "old", Name: "Zulu", Type: "server", Enabled: true, InstalledAt: "2026-01-01T10:00:00Z", UpdatedAt: "2026-03-01T10:00:00Z"},
		{ID: "new", Name: "Alpha", Type: "client", Enabled: false, InstalledAt: "2026-02-01T10:00:00Z", UpdatedAt: "2026-01-01T10:00:00Z"},
		{ID: "unknown", Name: "Legacy", Type: "unknown", Enabled: true, UpdatedAt: ""},
		{ID: "both", Name: "Beta", Type: "both", Enabled: false, InstalledAt: "2026-01-15T10:00:00Z", UpdatedAt: "2026-02-01T10:00:00Z"},
		{ID: "new-server", Name: "Zeta", Type: "server", Enabled: true, InstalledAt: "2026-03-01T10:00:00Z", UpdatedAt: "2026-01-15T10:00:00Z"},
	}
	cases := []struct {
		sort string
		want []string
	}{
		{"installed-desc", []string{"new-server", "new", "both", "old", "unknown"}},
		{"installed-asc", []string{"old", "both", "new", "new-server", "unknown"}},
		{"updated-desc", []string{"old", "both", "new-server", "new", "unknown"}},
		{"name-asc", []string{"new", "both", "unknown", "new-server", "old"}},
		{"name-desc", []string{"old", "new-server", "unknown", "both", "new"}},
	}
	for _, tc := range cases {
		t.Run(tc.sort, func(t *testing.T) {
			got := VisibleLibraryMods(mods, LibraryFilters{Sort: tc.sort})
			ids := make([]string, len(got))
			for i, m := range got {
				ids[i] = m.ID
			}
			if !equalStrings(ids, tc.want) {
				t.Fatalf("order = %v, want %v", ids, tc.want)
			}
		})
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
