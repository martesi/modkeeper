package screens

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestTaskCenterProgressUsesCurrentThemeAndShowsHalfCompletion(t *testing.T) {
	bus := uiapp.NewEventBus()
	center, err := NewTaskCenter(bus, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	attempt := center.Register("fixture-task", "fixture-library", models.TaskOperationSync)
	percent := 50.0
	if err := bus.PublishProgress(models.TaskProgressEvent{
		TaskID: "fixture-task", LibraryID: "fixture-library", ClientAttemptID: attempt,
		Operation: models.TaskOperationSync, Sequence: 1,
		Kind: models.TaskProgressProgress, Stage: models.TaskStageSyncPlan, Percent: &percent,
	}); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []struct {
		name  string
		value *ui.Theme
	}{{"light", uiapp.MKMyGoTheme(uiapp.Light())}, {"dark", uiapp.MKMyGoTheme(uiapp.Dark().WithAccent("Orange"))}} {
		t.Run(theme.name, func(t *testing.T) {
			tester := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(theme.value)
				center.View(c)
			}, 700, 600)
			progress, ok := tester.AccessByRole(ui.RoleProgress, "Working")
			if !ok || progress.Max != 1 || progress.Now != 0.5 || progress.Bounds.W < 20 {
				t.Fatalf("progress did not expose half completion: %+v", progress)
			}
			image := tester.Image()
			pixel := func(x float32) ui.Color {
				p := image.RGBAAt(int(progress.Bounds.X+progress.Bounds.W*x), int(progress.Bounds.Y+progress.Bounds.H/2))
				return ui.Color{R: p.R, G: p.G, B: p.B, A: p.A}
			}
			fill, track := pixel(0.25), pixel(0.75)
			if fill != theme.value.Accent || track != theme.value.Border || fill == track {
				t.Fatalf("rendered progress fill/track = %v / %v, want %v / %v", fill, track, theme.value.Accent, theme.value.Border)
			}
		})
	}
}
