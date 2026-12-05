package screens

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRegistryInspectorCloseBoundsAfterOpening(t *testing.T) {
	shown := false
	var samples []ui.Rect
	tester := ui.NewTester(func(c *ui.Context) {
		if !shown {
			return
		}
		ui.Column(c).FillWidth().Children(func() {
			ui.Row(c).FillWidth().Height(44).Padding(4, 12).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, "MOD DETAILS")
				bounds := libraryControl(c, "Close details", registryCloseIcon, false, false, false).Bounds()
				samples = append(samples, bounds)
			})
		})
	}, 800, 600)
	for cycle := 0; cycle < 2; cycle++ {
		shown = true
		samples = nil
		tester.Frame()
		tester.Frame()
		if len(samples) < 2 || samples[0].W != 0 || samples[len(samples)-1].W <= 0 || samples[len(samples)-1].H <= 0 {
			t.Fatalf("cycle %d: expected empty then populated close bounds, got %+v", cycle, samples)
		}
		shown = false
		tester.Frame()
	}
}
