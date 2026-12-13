//go:build !js

package screens

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryMatchDropdownFitsInspector(t *testing.T) {
	name := strings.Repeat("Very long installed mod with settings ", 4) + "Example"
	for _, width := range []int{1000, 600} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			id := "test-local"
			lib := "lib"
			ws := &models.LibraryWorkspace{ActiveLibraryID: &lib, Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{ID: lib, Name: "Example library"})}, ModsByLibraryID: map[string][]models.ModSummary{lib: {{ID: id, LibraryID: lib, Name: name, Source: ptr(models.ModSourceLocal)}, {ID: "short", LibraryID: lib, Name: "Short mod", Source: ptr(models.ModSourceLocal)}}}}
			state := registryState(&registryBackend{workspace: ws})
			state.Backend.(*registryBackend).workspace = ws
			state.ShellLayout = true
			state.Detail = &models.ForgeDetail{Kind: models.ForgeKindMod, ID: 51, Name: "Forge match example"}
			state.Results = emptyResponse("")
			bindRegistryTestResultsScope(state)
			tester := ui.NewTester(func() { RegistryView(state) }, float32(width), 690)
			trigger, ok := tester.AccessByRole(ui.RolePopUpButton, locales.RegistryDetailMatchExistingInstallLabel())
			if !ok || trigger.Offscreen {
				t.Fatal("no trigger")
			}
			tester.ClickAt(ui.Point{X: trigger.Bounds.X + trigger.Bounds.W/2, Y: trigger.Bounds.Y + trigger.Bounds.H/2})
			tester.Frame()
			tester.Advance(200 * time.Millisecond)
			tester.Frame()
			for _, label := range []string{name, "Short mod"} {
				option, ok := tester.AccessByRole(ui.RoleListItem, label)
				if !ok || option.Offscreen || option.Bounds.X < trigger.Bounds.X ||
					option.Bounds.X+option.Bounds.W > trigger.Bounds.X+trigger.Bounds.W {
					t.Fatalf("option %q outside popup trigger bounds: option=%+v trigger=%+v", label, option.Bounds, trigger.Bounds)
				}
			}
			if err := tester.Click(name); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			selected, ok := tester.AccessByRole(ui.RolePopUpButton, locales.RegistryDetailMatchExistingInstallLabel())
			if !ok || selected.Value != name || selected.Bounds != trigger.Bounds {
				t.Fatalf("selecting a long name changed the field: selected=%+v before=%+v", selected, trigger)
			}
			text, ok := tester.Find(name)
			if !ok || text.Y < selected.Bounds.Y ||
				text.Y+text.H > selected.Bounds.Y+selected.Bounds.H {
				t.Fatalf("selected label outside field: text=%+v field=%+v", text, selected.Bounds)
			}
		})
	}
}
