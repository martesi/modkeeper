package screens

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryMatchVersionPopoverFitsLocalSelectAndFooter(t *testing.T) {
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
			tester := ui.NewTester(func() { RegistryView(state) }, float32(width), height)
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
			if !ok || !within(dialog.Bounds, ui.Rect{W: float32(width), H: height}) {
				t.Fatalf("dialog escaped viewport: %+v", dialog)
			}
			if _, other := tester.AccessByRole(ui.RoleDialog, locales.RegistryDetailMatchVersion("2.4.5")); other ||
				countText(tester.Texts(), locales.RegistryDetailVersion("2.4.6")) < 2 {
				t.Fatal("popover didn't bind its badge to the clicked version")
			}
			local, ok := tester.AccessByRole(ui.RolePopUpButton, selector)
			if !ok || !within(local.Bounds, dialog.Bounds) || local.Expanded || local.Value != locales.RegistryDetailMatchSelectPlaceholder() {
				t.Fatalf("wrong closed selector: %+v", local)
			}
			cancel, _ := tester.AccessByRole(ui.RoleButton, locales.CommonActionCancel())
			match, _ := tester.AccessByRole(ui.RoleButton, confirm)
			if !within(cancel.Bounds, dialog.Bounds) || !within(match.Bounds, dialog.Bounds) || cancel.Bounds.Y != match.Bounds.Y ||
				local.Bounds.Y+local.Bounds.H > match.Bounds.Y || cancel.Bounds.X+cancel.Bounds.W > match.Bounds.X || !match.Disabled {
				t.Fatalf("not a compact Cancel + Match footer: select=%+v Cancel=%+v Match=%+v", local, cancel, match)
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
			// From Cancel, reverse-Tab across the selector to the question-mark help.
			if err := tester.Focus(locales.CommonActionCancel()); err != nil {
				t.Fatal(err)
			}
			tester.Key(ui.Shift, ui.KeyTab)
			tester.Key(ui.Shift, ui.KeyTab)
			tester.Frame()
			if !tester.Focused(help) || !tester.HasText(explanation) {
				t.Fatalf("question-mark keyboard focus did not render help: %q", tester.Texts())
			}
			tester.ClickAt(ui.Point{X: local.Bounds.X + local.Bounds.W/2, Y: local.Bounds.Y + local.Bounds.H/2})
			tester.Advance(200 * time.Millisecond)
			tester.Frame()
			for _, optionName := range []string{"Short mod", name} {
				option, ok := tester.AccessByRole(ui.RoleListItem, optionName)
				if !ok || option.Offscreen || option.Bounds.X < local.Bounds.X || option.Bounds.X+option.Bounds.W > local.Bounds.X+local.Bounds.W {
					t.Fatalf("option %q did not fit its field: %+v, field %+v", optionName, option, local.Bounds)
				}
			}
			click(name)
			selection, _ := tester.AccessByRole(ui.RolePopUpButton, selector)
			if selection.Value != name || selection.Bounds != local.Bounds || selection.Expanded {
				t.Fatalf("selecting a long label changed or escaped the field: %+v from %+v", selection, local)
			}
			match, _ = tester.AccessByRole(ui.RoleButton, confirm)
			if match.Disabled {
				t.Fatal("Match remains disabled with an eligible local choice")
			}
			click(locales.CommonActionCancel())
			if _, ok := tester.AccessByRole(ui.RoleDialog, trigger); ok {
				t.Fatal("Cancel left the dialog open")
			}
			t.Logf("%d×%d: dialog %v, selector %v, full accessible selected label retained", width, height, dialog.Bounds, selection.Bounds)
		})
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
