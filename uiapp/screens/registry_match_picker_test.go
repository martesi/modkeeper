package screens

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryMatchVersionPopoverFitsInlineSearchAndFooter(t *testing.T) {
	name := strings.Repeat("Long installed mod name ", 5) + "Complete"
	for _, width := range []int{1000, 600, 440} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			kind := models.ForgeKindMod
			state := registryState(&registryBackend{})
			workspace := state.Backend.(*registryBackend).workspace
			lib := *workspace.ActiveLibraryID
			workspace.ModsByLibraryID = map[string][]models.ModSummary{lib: {
				{ID: "short-local", LibraryID: lib, Name: "Short mod", Source: ptr(models.ModSourceLocal)},
				{ID: "long-local", LibraryID: lib, Name: name, Source: ptr(models.ModSourceLocal)},
			}}
			workspace.ModsByLibraryID["another-library"] = []models.ModSummary{
				{ID: "foreign", LibraryID: "another-library", Name: "Other library only"},
			}
			for i := 1; i <= 30; i++ {
				id := fmt.Sprintf("Installed %02d", i)
				workspace.ModsByLibraryID[lib] = append(workspace.ModsByLibraryID[lib], models.ModSummary{ID: id, LibraryID: lib, Name: id})
			}
			// Existing linked installs remain available for an intentional rematch.
			workspace.ModsByLibraryID[lib] = append(workspace.ModsByLibraryID[lib], models.ModSummary{
				ID: "rematch", LibraryID: lib, Name: "Existing link", Source: ptr(models.ModSourceForge), Version: ptr("7.2.3"),
			})
			item := searchItem(kind, 51, "Fixture mod")
			state.ShellLayout, state.SelectedItem = true, &item
			state.Detail = &models.ForgeDetail{Kind: kind, ID: item.ID, Name: item.Name}
			state.Versions = &models.ForgeVersionsPage{Kind: kind, ItemID: item.ID, Versions: []models.ForgeVersion{
				{Kind: kind, ItemID: item.ID, ID: 514, Version: "2.4.6"},
				{Kind: kind, ItemID: item.ID, ID: 513, Version: "2.4.5"},
			}}
			state.Results = emptyResponse("")
			bindRegistryTestResultsScope(state)
			const height = 560
			tester := ui.NewTester(func() { registryPageForTest(state) }, float32(width), height)
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatalf("click %q: %v", label, err)
				}
				tester.Advance(200 * time.Millisecond)
				tester.Frame()
			}
			within := func(inner, outer ui.Rect) bool {
				return inner.W > 0 && inner.H > 0 && inner.X >= outer.X && inner.Y >= outer.Y &&
					inner.X+inner.W <= outer.X+outer.W && inner.Y+inner.H <= outer.Y+outer.H
			}
			if err := tester.Click(locales.RegistryDetailChooseVersion()); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			trigger := locales.RegistryDetailMatchVersion("2.4.6")
			confirm := locales.RegistryDetailMatchConfirm()
			selector := locales.RegistryDetailMatchExistingInstallLabel()
			help := locales.RegistryDetailMatchHelp()
			explanation := locales.RegistryDetailMatchDescription()
			if tester.HasExactText(locales.RegistryBadgeMod()) || tester.HasText("Archive structure and safety are verified locally upon download.") || tester.HasText(explanation) {
				t.Fatalf("out-of-scope inline labels are visible: %q", tester.Texts())
			}
			install, ok := tester.AccessByRole(ui.RoleButton, locales.RegistryActionsInstallVersion("2.4.6"))
			if !ok || install.Disabled {
				t.Fatalf("Install should remain available: %+v", install)
			}
			click(trigger)
			dialog, ok := tester.AccessByRole(ui.RoleDialog, trigger)
			if !ok || dialog.Bounds.W != 272 || !within(dialog.Bounds, ui.Rect{W: float32(width), H: height}) {
				t.Fatalf("dialog escaped viewport: %+v", dialog)
			}
			if _, other := tester.AccessByRole(ui.RoleDialog, locales.RegistryDetailMatchVersion("2.4.5")); other ||
				countText(tester.Texts(), locales.RegistryDetailVersion("2.4.6")) < 2 {
				t.Fatal("popover didn't bind its badge to the clicked version")
			}
			field := locales.RegistryDetailMatchSearch()
			if _, nested := tester.AccessByRole(ui.RolePopUpButton, selector); nested {
				t.Fatal("inline picker must not require a second popup")
			}
			checkLayout := func(disabled bool) {
				t.Helper()
				input, hasInput := tester.AccessByRole(ui.RoleTextField, field)
				cancel, _ := tester.AccessByRole(ui.RoleButton, locales.CommonActionCancel())
				match, _ := tester.AccessByRole(ui.RoleButton, confirm)
				if !hasInput || !within(input.Bounds, dialog.Bounds) || !within(cancel.Bounds, dialog.Bounds) || !within(match.Bounds, dialog.Bounds) ||
					cancel.Bounds.Y != match.Bounds.Y || cancel.Bounds.X+cancel.Bounds.W > match.Bounds.X || match.Disabled != disabled || input.Bounds.Y+input.Bounds.H > match.Bounds.Y {
					t.Fatalf("inline field or footer clipped: search=%+v Cancel=%+v Match=%+v", input, cancel, match)
				}
				if results, ok := tester.AccessByRole(ui.RoleList, selector); ok {
					if !within(results.Bounds, dialog.Bounds) || input.Bounds.Y+input.Bounds.H > results.Bounds.Y || results.Bounds.Y+results.Bounds.H > match.Bounds.Y {
						t.Fatalf("list outside dialog or covers footer: %+v, dialog=%+v", results, dialog.Bounds)
					}
				} else if !tester.HasText(locales.RegistryDetailMatchNoResults()) {
					t.Fatal("missing inline results or empty state")
				}
			}
			checkLayout(true)
			if !tester.Focused(field) || !tester.HasText(locales.RegistryDetailMatchResultCount(33)) {
				t.Fatal("search must open focused with active-library result count")
			}
			helpButton, ok := tester.AccessByRole(ui.RoleButton, help)
			if !ok || !helpButton.Focusable || helpButton.Description != explanation || tester.HasText(explanation) {
				t.Fatalf("wrong help routing: %+v", helpButton)
			}
			tester.MoveTo(ui.Point{X: helpButton.Bounds.X + 10, Y: helpButton.Bounds.Y + 10})
			tester.Advance(time.Second)
			tester.Frame()
			if !tester.HasText(explanation) {
				t.Fatalf("question-mark hover did not render help: %q", tester.Texts())
			}
			tester.MoveTo(ui.Point{})
			// From Cancel, reverse-Tab across search to the question-mark help.
			if err := tester.Focus(locales.CommonActionCancel()); err != nil {
				t.Fatal(err)
			}
			tester.Key(ui.Shift, ui.KeyTab)
			tester.Key(ui.Shift, ui.KeyTab)
			tester.Frame()
			if !tester.Focused(help) || !tester.HasText(explanation) {
				t.Fatalf("question-mark keyboard focus did not render help: %q", tester.Texts())
			}
			tester.Key(0, ui.KeyTab)
			if !tester.Focused(field) {
				t.Fatal("Tab from help must reach search")
			}
			results, _ := tester.AccessByRole(ui.RoleList, selector)
			input, _ := tester.AccessByRole(ui.RoleTextField, field)
			for _, optionName := range []string{"Short mod", name} {
				option, ok := tester.AccessByRole(ui.RoleListItem, optionName)
				if !ok || option.Offscreen || !within(option.Bounds, results.Bounds) || option.Description != "" {
					t.Fatalf("wrong inline option or invented path: %+v", option)
				}
			}
			tester.Scroll(results.Bounds.Center(), 0, 3000)
			tester.Frame()
			tail := locales.RegistryDetailLocalModVersion("Existing link", "7.2.3")
			if last, ok := tester.AccessByRole(ui.RoleListItem, tail); !ok || last.Offscreen || !within(last.Bounds, results.Bounds) {
				t.Fatalf("wheel did not reveal final eligible row: %+v", last)
			}
			if current, _ := tester.AccessByRole(ui.RoleTextField, field); current.Bounds != input.Bounds || !tester.Focused(field) {
				t.Fatal("scroll moved or defocused search")
			}
			tester.Type("Other library only")
			if !tester.HasText(locales.RegistryDetailMatchNoResults()) {
				t.Fatal("foreign install was searchable")
			}
			checkLayout(true)
			tester.Key(0, ui.KeyEscape)
			tester.Type("7.2.3")
			tester.Key(0, ui.KeyEnter)
			checkLayout(false)
			if picked, ok := tester.AccessByRole(ui.RoleListItem, tail); !ok || !picked.Selected || !tester.Focused(field) {
				t.Fatalf("sole filtered result did not stage: %+v", picked)
			}
			tester.Key(ui.Cmd, ui.KeyA)
			tester.Type("Complete")
			checkLayout(true)
			click(name)
			checkLayout(false)
			if picked, ok := tester.AccessByRole(ui.RoleListItem, name); !ok || !picked.Selected || !within(picked.Bounds, dialog.Bounds) {
				t.Fatalf("long result did not retain its accessible name: %+v", picked)
			}
			click(locales.CommonActionCancel())
			if _, ok := tester.AccessByRole(ui.RoleDialog, trigger); ok || !tester.Focused(trigger) {
				t.Fatal("Cancel did not dismiss and restore trigger focus")
			}
			click(trigger)
			checkLayout(true)
			tester.Key(0, ui.KeyEscape)
			if _, ok := tester.AccessByRole(ui.RoleDialog, trigger); ok || !tester.Focused(trigger) {
				t.Fatal("empty Escape did not dismiss and restore trigger focus")
			}
			t.Logf("%d×%d: dialog %v, search %v, list %v", width, height, dialog.Bounds, input.Bounds, results.Bounds)
		})
	}
}

func TestRegistryMatchSearchBindsDuplicateNamesByID(t *testing.T) {
	staged := ui.NewSignal("")
	state := registryState(&registryBackend{})
	mods := []models.ModSummary{{ID: "first", Name: "Shared name"}, {ID: "second", Name: "Shared name"}}
	workspace := state.Backend.(*registryBackend).workspace
	tester := ui.NewTester(func() { renderRegistryMatchPicker(state.Theme, workspace, staged, mods) }, 272, 320)
	tester.Type(" SHARED ")
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyDown)
	if got := staged.Peek(); got != "" {
		t.Fatalf("navigation staged %q", got)
	}
	tester.Key(0, ui.KeyEnter)
	if got := staged.Peek(); got != "second" {
		t.Fatalf("staged %q, want second ID", got)
	}
}

func TestRegistryMatchPathOnlyExposesSafeLibraryRelativeMetadata(t *testing.T) {
	root := filepath.Join(t.TempDir(), "active")
	installed := filepath.Join(root, "mods", "from-metadata")
	if got := registryMatchPath(root, &installed); got != "mods/from-metadata" {
		t.Fatalf("actual relative path = %q", got)
	}
	for _, bad := range []*string{
		nil, &root, ptr("mods/unknown"), ptr(root + "-other/mods/id"), ptr(root + "/../secret"),
		ptr(root + "/safe/../other"), ptr(root + "/mods/line\ntext"), ptr(root + "/mods/C:/private"),
		ptr(root + "/mods/..\\secret"), ptr("https://invalid.local/path"),
	} {
		if got := registryMatchPath(root, bad); got != "" {
			t.Fatalf("unsafe path shown: %q", got)
		}
	}
	if registryMatchPath("", &installed) != "" {
		t.Fatal("path shown without an active library root")
	}
}

type registryMatchScopeBackend struct {
	*registryBackend
	calls chan models.ForgeMatchInstalledModInput
}

func (b *registryMatchScopeBackend) ForgeMatchInstalledMod(input models.ForgeMatchInstalledModInput) (*models.LibraryWorkspace, error) {
	b.calls <- input
	return b.workspace, nil
}

func TestRegistryMatchConfirmRejectsStaleBindings(t *testing.T) {
	state := registryState(&registryBackend{})
	base := state.Backend.(*registryBackend)
	backend := &registryMatchScopeBackend{registryBackend: base, calls: make(chan models.ForgeMatchInstalledModInput, 8)}
	state.Backend = backend
	library := *base.workspace.ActiveLibraryID
	opened := *base.workspace
	version := models.ForgeVersion{Kind: models.ForgeKindMod, ItemID: 51, ID: 511, Version: "2.4.6"}
	item := searchItem(version.Kind, version.ItemID, "Fixture")
	state.SelectedItem = &item
	state.Results = emptyResponse("")
	state.Versions = &models.ForgeVersionsPage{Versions: []models.ForgeVersion{version}}
	base.workspace.ModsByLibraryID = map[string][]models.ModSummary{library: {{ID: "local", LibraryID: library}}}

	wait := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := state.WaitForAsyncWorkForTesting(ctx); err != nil {
			t.Fatal(err)
		}
	}
	state.change(func() {
		state.confirmRegistryLocalMatch("disappeared", version, &opened)
		stale := version
		stale.ID++
		state.confirmRegistryLocalMatch("local", stale, &opened)
		state.SelectedItem.Kind = models.ForgeKindAddon // same number in the other namespace
		state.confirmRegistryLocalMatch("local", version, &opened)
		state.SelectedItem.Kind = version.Kind
		base.workspace.Settings.ForgeEndpoint = "http://different.invalid"
		state.confirmRegistryLocalMatch("local", version, &opened)
		base.workspace.Settings.ForgeEndpoint = opened.Settings.ForgeEndpoint
		differentLibrary := "not-the-popover-library"
		base.workspace.ActiveLibraryID = &differentLibrary
		state.confirmRegistryLocalMatch("local", version, &opened)
		base.workspace.ActiveLibraryID = opened.ActiveLibraryID
	})
	wait()
	select {
	case got := <-backend.calls:
		t.Fatalf("stale selection submitted %+v", got)
	default:
	}
	state.change(func() { state.confirmRegistryLocalMatch("local", version, &opened) })
	wait()
	select {
	case got := <-backend.calls:
		if got.LibraryID != library || got.Kind != version.Kind || got.ItemID != uint64(version.ItemID) ||
			got.VersionID != uint64(version.ID) || got.InstalledModID != "local" || got.ExpectedForgeEndpoint != forge.APIBase {
			t.Fatalf("confirmation submitted wrong binding %+v", got)
		}
	default:
		t.Fatal("current selection did not submit")
	}
}
