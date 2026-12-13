package screens

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryResultLabelsUseItemInputs(t *testing.T) {
	teaser := "Synthetic record"
	cases := []struct {
		name   string
		item   models.ForgeSearchItem
		filter string
		want   string
		compat string
		absent string
	}{
		{
			name:   "mod with active library and no item compatibility data",
			item:   models.ForgeSearchItem{Kind: models.ForgeKindMod, ID: 1, Name: "Alpha", Teaser: &teaser},
			filter: "4.0.11",
			want:   "Synthetic record",
			compat: "",
			absent: "SPT 4.0.11",
		},
		{
			name:   "unopened mod with positive list evidence",
			item:   models.ForgeSearchItem{Kind: models.ForgeKindMod, ID: 4, Name: "Delta", Teaser: &teaser, SPTConstraints: []string{"^3.11.0", "^4.0.0"}},
			filter: "4.0.11",
			want:   "Synthetic record",
			compat: "SPT Compatible",
			absent: "SPT Incompatible",
		},
		{
			name:   "limited list evidence does not prove incompatibility",
			item:   models.ForgeSearchItem{Kind: models.ForgeKindMod, ID: 5, Name: "Epsilon", Teaser: &teaser, SPTConstraints: []string{"^3.11.0"}},
			filter: "4.0.11",
			want:   "Synthetic record",
			absent: "SPT Incompatible",
		},
		{
			name:   "addon with parent name",
			item:   models.ForgeSearchItem{Kind: models.ForgeKindAddon, ID: 2, Name: "Beta", ParentModName: ptr("Alpha")},
			filter: "4.0.11",
			want:   "Extends Alpha",
			compat: "",
			absent: "Cannot verify",
		},
		{
			name:   "addon without parent name",
			item:   models.ForgeSearchItem{Kind: models.ForgeKindAddon, ID: 3, Name: "Gamma", Teaser: &teaser},
			filter: "4.0.11",
			want:   "Synthetic record",
			compat: "",
			absent: "Extends",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := registryState(&registryBackend{})
			state.Backend.(*registryBackend).workspace.Libraries[0].Summary.SPTVersion = &tc.filter
			state.Results = &models.ForgeSearchResponse{SPTVersion: tc.filter}
			tester := ui.NewTester(func() {
				renderRegistryItems(state, []models.ForgeSearchItem{tc.item})
			}, 1000, 800)
			if !tester.HasText(tc.want) {
				t.Fatalf("missing %q in %q", tc.want, tester.Texts())
			}
			if tc.compat != "" && !tester.HasText(tc.compat) {
				t.Fatalf("missing compatibility %q in %q", tc.compat, tester.Texts())
			}
			if tester.HasText("Compatibility unknown") || tester.HasText(tc.absent) {
				t.Fatalf("unexpected %q in %q", tc.absent, tester.Texts())
			}
		})
	}
}

func searchItem(kind models.ForgeKind, id uint32, name string) models.ForgeSearchItem {
	return models.ForgeSearchItem{Kind: kind, ID: id, Name: name}
}

func ptr[T any](v T) *T { return &v }

func countText(texts []string, want string) int {
	n := 0
	for _, s := range texts {
		if s == want {
			n++
		}
	}
	return n
}

func waitForText(t *testing.T, tester *ui.Tester, want string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if tester.HasText(want) {
			return
		}
		time.Sleep(time.Millisecond)
		tester.Frame()
	}
	t.Fatalf("%q did not appear; texts=%q", want, tester.Texts())
}

func stringPointer(value string) *string { return &value }

func TestRegistryAddonInspectorParityDetails(t *testing.T) {
	parentGUID := "com.example.visual.alpha"
	constraint := "*"
	detailURL := "http://127.0.0.1:9099/api/v0/addon/201"
	parentURL := "http://127.0.0.1:9099/api/v0/mod/101"
	workspace := &models.LibraryWorkspace{
		ActiveLibraryID: stringPointer("lib"),
		Libraries:       []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{ID: "lib", Name: "Demo Library", SPTVersion: stringPointer("4.0.11")})},
		ModsByLibraryID: map[string][]models.ModSummary{"lib": {{ID: "local-1", LibraryID: "lib", Name: "ExampleServerMod", Version: stringPointer("1.0.0"), Source: ptr(models.ModSourceLocal)}}},
		Settings:        config.DefaultSettings(),
	}
	backend := &registryBackend{workspace: workspace}
	state := registryState(backend)
	state.Backend.(*registryBackend).workspace = workspace
	item := models.ForgeSearchItem{
		Kind: models.ForgeKindAddon, ID: 201, Name: "Beta Visual Addon",
		ParentModID: uint32Pointer(101), ParentModGUID: &parentGUID, ParentModName: stringPointer("Alpha Visual Mod"),
		ModVersionConstraint: &constraint, IsDetached: ptr(false),
	}
	state.SelectedItem = &item
	state.Detail = &models.ForgeDetail{
		Kind: models.ForgeKindAddon, ID: 201, Name: "Beta Visual Addon", DetailURL: &detailURL,
		Parent:               &models.ForgeAddonParent{ID: 101, GUID: parentGUID, Name: "Alpha Visual Mod", DetailURL: &parentURL},
		ModVersionConstraint: &constraint, IsDetached: ptr(false),
	}
	state.Versions = &models.ForgeVersionsPage{
		Kind: models.ForgeKindAddon, ItemID: 201,
		Versions:   []models.ForgeVersion{{Kind: models.ForgeKindAddon, ItemID: 201, ID: 501, Version: "1.0.0", Description: stringPointer("Synthetic version"), SPTVersionConstraint: stringPointer("4.0.11"), ContentLength: 1024}},
		Pagination: models.ForgePageInfo{LastPage: uint32Pointer(1)},
	}
	state.Results = emptyResponse("4.0.11")
	bindRegistryTestResultsScope(state)
	tester := ui.NewTester(func() { RegistryView(state) }, 1000, 800)
	for _, label := range []string{
		locales.RegistryDetailParentRequirements(), locales.RegistryDetailParentStatusLabel(), locales.RegistryDetailParentRequiredLabel(),
		locales.RegistryDetailMatchHeader(), locales.RegistryDetailArchiveSafetyTitle(),
		locales.RegistryDetailVersionsGroup(), locales.RegistryDetailVersionGroup("1.0.0"),
	} {
		if _, ok := tester.AccessByRole(ui.RoleGroup, label); !ok {
			t.Errorf("inspector accessibility group %q missing: %q", label, tester.Texts())
		}
	}
	if _, ok := tester.AccessByRole(ui.RoleButton, locales.RegistryActionsInstallVersion("1.0.0")); !ok {
		t.Fatal("fixture version Install button is missing")
	}
	if _, ok := tester.AccessByRole(ui.RolePopUpButton, "Local mod"); !ok {
		t.Fatal("local mod selector has no accessible name")
	}
	helpLabel := locales.RegistryDetailMatchHelp()
	if _, ok := tester.AccessByRole(ui.RoleButton, helpLabel); !ok {
		t.Fatal("Match help is not a named button")
	}
	helpText := locales.RegistryDetailMatchDescription()
	if tester.HasText(helpText) {
		t.Fatal("Match help text is visible without opening the tooltip")
	}
	match, ok := tester.AccessByRole(ui.RoleButton, locales.RegistryActionsMatch())
	if !ok || !match.Disabled {
		t.Fatal("Match must be a disabled button before a local mod is selected")
	}
	for range 25 {
		if tester.Focused(helpLabel) {
			break
		}
		tester.Key(0, ui.KeyTab)
	}
	if !tester.Focused(helpLabel) {
		t.Fatal("Match help button is not reachable by keyboard")
	}
	tester.Advance(650 * time.Millisecond)
	if !tester.HasText(helpText) {
		t.Fatal("Keyboard focus did not show the Match tooltip")
	}
	tester.Key(0, ui.KeyEscape)
	for _, text := range []string{
		"Parent Mod Requirement", "Required parent is not installed", "Requires: Alpha Visual Mod (*)",
		"Extends Alpha Visual Mod", "MATCH EXISTING INSTALL",
		"Archive structure and safety are verified locally upon download.", "VERSIONS & COMPATIBILITY", "1 version",
		"v1.0.0", "Latest", "1 KB", "SPT 4.0.11", "Synthetic version",
	} {
		if !tester.HasText(text) {
			t.Errorf("inspector text %q missing: %q", text, tester.Texts())
		}
	}
}
