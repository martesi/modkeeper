//go:build !server

package main

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type wideWorkspaceFixture struct {
	uiapp.Backend
	mods  []models.ModSummary
	items []models.ForgeSearchItem
}

func (b wideWorkspaceFixture) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	c, err := b.Backend.GetCheckpoint()
	if err == nil {
		w := &c.VersionedWorkspace
		w.ModsByLibraryID = map[string][]models.ModSummary{*w.ActiveLibraryID: b.mods}
	}
	return c, err
}

func (b wideWorkspaceFixture) ForgeSearchForScope(_ string, _, _, _ uint32, _, _, _, token string, _ ...string) (*models.ForgeSearchResponse, bool, error) {
	return &models.ForgeSearchResponse{Mods: models.ForgeSearchPage{Items: b.items}, ScopeToken: token}, true, nil
}

func TestDesktopWorkspaceGrowsBeyondFormerWidthCap(t *testing.T) {
	f := testkit.NewFixture(t)
	bus := uiapp.NewEventBus()
	b := wideWorkspaceFixture{Backend: uiapp.NewDesktopBackend(f.App, bus)}
	libraryID := *f.Workspace().ActiveLibraryID
	for i := 1; i <= 48; i++ {
		b.mods = append(b.mods, models.ModSummary{ID: fmt.Sprintf("layout-%02d", i), LibraryID: libraryID,
			Name: fmt.Sprintf("Layout Mod %02d", i), Type: models.ModTypeClient, IsEnabled: i <= 24})
		if i <= 30 {
			b.items = append(b.items, models.ForgeSearchItem{ID: uint32(i), Name: fmt.Sprintf("Forge Layout %02d", i), Kind: models.ForgeKindMod})
		}
	}
	view := ui.NewTester(RootView(b, bus), 1200, 800)
	click := func(name string) {
		t.Helper()
		if err := view.Click(name); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}
	bounds := func(name string) ui.Rect {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			view.Frame()
			if r, ok := view.Find(name); ok && r.W > 0 && r.H > 0 {
				return r
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("%q missing", name)
		return ui.Rect{}
	}
	bounds("Mod details: Layout Mod 01")
	click("Select Layout Mod 01")
	if _, collapsed := view.AccessNamed("Expand navigation"); collapsed {
		click("Expand navigation")
		view.Advance(500 * time.Millisecond)
	}
	for _, page := range []string{"Library", "Registry"} {
		if page == "Registry" {
			click(page)
			bounds("Forge Layout 01")
		}
		for _, rail := range []struct {
			name   string
			width  float32
			change string
		}{{"expanded", 184, ""}, {"collapsed", 48, "Collapse navigation"}} {
			if rail.change != "" {
				click(rail.change)
				view.Advance(500 * time.Millisecond)
			}
			measure := func(width float32) (ui.Rect, float32) {
				view.Resize(width, 800)
				view.Frame()
				workspace := bounds("Workspace content")
				var cardWidth float32
				if page == "Library" {
					card := bounds("Mod details: Layout Mod 01")
					second := bounds("Mod details: Layout Mod 02")
					if second.Y != card.Y || math.Abs(float64(card.W-second.W)) > 1 {
						t.Fatalf("Library lost its two-column policy: first=%v second=%v", card, second)
					}
					cardWidth = card.W
				} else {
					first := bounds("Forge Layout 01")
					second := bounds("Forge Layout 02")
					if first.Y != second.Y || first.X >= second.X {
						t.Fatalf("Registry is not using two grid columns: first=%v second=%v", first, second)
					}
					cardWidth = second.X - first.X - 12 // second track origin minus the real grid gap
				}
				t.Logf("%s %s %.0f DIP: workspace=%.0f, first card=%.1f", page, rail.name, width, workspace.W, cardWidth)
				if want := width - rail.width - 40; math.Abs(float64(workspace.W-want)) > 1 {
					t.Errorf("%s %s at %g: workspace width=%v, want %v", page, rail.name, width, workspace.W, want)
				}
				if want := (workspace.W - 12) / 2; math.Abs(float64(cardWidth-want)) > 2 {
					t.Errorf("%s %s at %g: card width=%v, want %v", page, rail.name, width, cardWidth, want)
				}
				return workspace, cardWidth
			}
			focus := "Search mods"
			if page == "Registry" {
				focus = "Search Forge"
			}
			if err := view.Focus(focus); err != nil {
				t.Fatal(err)
			}
			original, width := measure(1200)
			measure(1600) // grow directly, without narrowing first
			measure(1920)
			if page == "Library" {
				check, ok := view.AccessNamed("Select Layout Mod 01")
				if !ok || !check.Checked {
					t.Fatal("resize discarded the selected Library mod")
				}
			}
			limit := 1300 + rail.width + 40
			measure(limit)
			measure(limit + 2)
			view.Resize(680, 650)
			view.Frame()
			var first, second string
			if page == "Library" {
				first, second = "Mod details: Layout Mod 01", "Mod details: Layout Mod 02"
			} else {
				first, second = "Forge Layout 01", "Forge Layout 02"
			}
			a, b := bounds(first), bounds(second)
			if a.X != b.X || a.Y >= b.Y {
				t.Fatalf("%s lost its one-column narrow layout: first=%v second=%v", page, a, b)
			}
			restored, restoredWidth := measure(1200)
			if original != restored || restoredWidth != width || !view.Focused(focus) {
				t.Fatalf("%s %s: restore %v/%g -> %v/%g, focus kept=%t", page, rail.name, original, width, restored, restoredWidth, view.Focused(focus))
			}
		}
		click("Expand navigation")
		view.Advance(500 * time.Millisecond)
	}
}
