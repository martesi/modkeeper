package screens

import (
	"fmt"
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

func TestRegistryResultsResizeWithAndWithoutDetail(t *testing.T) {
	for _, list := range []bool{false, true} {
		mode := "grid"
		if list {
			mode = "list"
		}
		t.Run(mode, func(t *testing.T) {
			base := &registryBackend{}
			s := registryState(base)
			s.ShellLayout, s.View = true, mode
			s.Results = emptyResponse("")
			for i := 1; i <= 16; i++ {
				s.Results.Mods.Items = append(s.Results.Mods.Items, searchItem(models.ForgeKindMod, uint32(i), fmt.Sprintf("Resize fixture %02d", i)))
			}
			bindRegistryTestResultsScope(s)
			s.Backend = &registryInspectorBackend{
				registryBackend: base,
				detail: func(kind string, id uint32) (*models.ForgeDetail, error) {
					return &models.ForgeDetail{Kind: models.ForgeKind(kind), ID: id, Name: "Resize fixture 01"}, nil
				},
				versions: func(kind string, id, page uint32) (*models.ForgeVersionsPage, error) {
					return &models.ForgeVersionsPage{Kind: models.ForgeKind(kind), ItemID: id}, nil
				},
			}
			tester := ui.NewTester(func() { RegistryView(s) }, 1200, 680)
			const first, second = "Resize fixture 01", "Resize fixture 02"
			scroller, ok := tester.AccessByRole(ui.RoleScroll, locales.RegistryA11yResults())
			if !ok {
				t.Fatal("missing Registry scroller")
			}
			tester.Scroll(ui.Point{X: scroller.Bounds.X + 24, Y: scroller.Bounds.Y + 56}, 0, 12)
			tester.Frame()
			scroll := s.scroll.results
			offset := scroll.Y()
			if offset == 0 {
				t.Fatal("fixture did not scroll")
			}
			check := func(width float32, covered bool) {
				t.Helper()
				a, aOK := tester.AccessByRole(ui.RoleButton, first)
				b, bOK := tester.AccessByRole(ui.RoleButton, second)
				if !aOK || !bOK || a.Offscreen || b.Offscreen || a.Disabled != covered || b.Disabled != covered ||
					a.Bounds.W <= 0 || b.Bounds.W <= 0 {
					t.Fatalf("width %.0f, covered=%t: missing or incorrect card state: %+v, %+v", width, covered, a, b)
				}
				sameRow := a.Bounds.Y == b.Bounds.Y && a.Bounds.X < b.Bounds.X
				sameColumn := a.Bounds.X == b.Bounds.X && a.Bounds.Y < b.Bounds.Y
				if wide := !list && width >= cardGridBreakpoint; wide && !sameRow || !wide && !sameColumn {
					t.Fatalf("width %.0f, covered=%t: incorrect card layout: %+v, %+v", width, covered, a.Bounds, b.Bounds)
				}
				if s.scroll.results != scroll || scroll.Y() != offset {
					t.Fatalf("resize lost results scroll: want %g, got %g", offset, scroll.Y())
				}
			}
			for _, covered := range []bool{false, true} {
				if covered {
					if err := tester.Click(first); err != nil {
						t.Fatal(err)
					}
					waitForRegistryAsync(t, s)
					tester.Frame()
				}
				for _, width := range []float32{1200, 440, 1200} {
					tester.Resize(width, 680)
					tester.Advance(180 * time.Millisecond)
					check(width, covered)
					if covered && !tester.Focused(locales.RegistryDetailClose()) {
						t.Fatal("resize lost drawer focus")
					}
				}
			}
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			check(1200, false)
			if !tester.Focused(first) {
				t.Fatal("drawer dismissal did not restore its opener")
			}
		})
	}
}
