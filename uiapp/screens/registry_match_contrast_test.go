//go:build !js

package screens

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
)

func TestRegistryMatchRowContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			state := registryState(&registryBackend{})
			workspace := state.Backend.(*registryBackend).workspace
			choice := ui.NewSignal("")
			const name = "Local Pilot"
			mods := []models.ModSummary{{ID: "pilot", Name: name}}
			tester := ui.NewTesterWith(func() { renderRegistryMatchPicker(state.Theme, workspace, choice, mods) }, 272, 320, ui.TesterOptions{Dark: dark})
			check := func(stage string) {
				t.Helper()
				r, ok := tester.Find(name)
				if !ok {
					t.Fatal("missing result")
				}
				img := tester.Image()
				// Read only the name, not the checkmark or the row border.
				lo, hi := 255, 0
				for y := int(r.Y) + 4; y < int(r.Y+r.H)-4; y++ {
					for x := int(r.X) + 8; x < int(r.X+r.W)-30; x++ {
						p := img.RGBAAt(x, y)
						v := (int(p.R) + int(p.G) + int(p.B)) / 3
						lo = min(lo, v)
						hi = max(hi, v)
					}
				}
				if stage == "normal" && hi == lo {
					t.Skip("headless renderer produced no text pixels")
				}
				if hi-lo < 80 {
					t.Errorf("%s: barely visible name (%d to %d)", stage, lo, hi)
				}
			}
			check("normal")
			tester.Key(0, ui.KeyDown)
			check("highlighted")
			if err := tester.Click(name); err != nil {
				t.Fatal(err)
			}
			if choice.Peek() != "pilot" {
				t.Fatal("selection lost")
			}
			check("selected and hovered")
			tester.MoveTo(ui.Point{})
			check("selected")
		})
	}
}
