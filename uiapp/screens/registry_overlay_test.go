package screens

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryOverlayMotionAndKeyboard(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		name := "motion"
		if reduce {
			name = "reduced"
		}
		t.Run(name, func(t *testing.T) {
			backend := &registryBackend{}
			s := registryState(backend)
			item := searchItem(models.ForgeKindMod, 5, "Night Flight")
			s.Results = emptyResponse("")
			s.Results.Mods.Items = []models.ForgeSearchItem{item}
			bindRegistryTestResultsScope(s)
			tester := ui.NewTesterWith(func() { RegistryView(s) }, 1000, 650, ui.TesterOptions{ReduceMotion: reduce})
			open := func() {
				t.Helper()
				s.change(func() {
					s.openGeneration++
					s.SelectedItem = &item
					s.Detail = &models.ForgeDetail{Kind: item.Kind, ID: item.ID, Name: item.Name}
				})
				tester.Frame()
				if !tester.Focused(locales.RegistryDetailClose()) {
					t.Fatal("missing initial keyboard focus")
				}
			}
			pane := func() bool { _, ok := tester.AccessByRole(ui.RoleDialog, locales.RegistryA11yDetails()); return ok }
			// Just inside the final leading edge, away from text and controls.
			pixel := func() uint8 { return tester.Image().RGBAAt(548, 20).R }
			open()
			start := pixel()
			stats := tester.Stats()
			tester.Advance(60 * time.Millisecond)
			mid := pixel()
			tester.Advance(180 * time.Millisecond)
			end := pixel()
			after := tester.Stats()
			t.Logf("entry red channel %d -> %d -> %d, measured=%d arranged=%d made=%d", start, mid, end, after.Measured-stats.Measured, after.Arranged-stats.Arranged, after.Made-stats.Made)
			if after.Measured != stats.Measured || after.Arranged != stats.Arranged || after.Made != stats.Made {
				t.Fatal("overlay animated layout")
			}
			if reduce && (start != end || mid != end) || !reduce && start == end {
				t.Fatal("unexpected transition")
			}
			close, _ := tester.AccessByRole(ui.RoleButton, locales.RegistryDetailClose())
			tester.MoveTo(close.Bounds.Center())
			tester.Advance(700 * time.Millisecond)
			tester.Key(0, ui.KeyEscape)
			if pane() {
				t.Fatal("Escape left an active dialog")
			}
			// Reverse exit and immediately activate Close via keyboard during entry.
			open()
			tester.Key(0, ui.KeyEnter)
			tester.Advance(250 * time.Millisecond)
			if pane() || s.Detail != nil {
				t.Fatal("lost Close while reversing transition")
			}
		})
	}
}
