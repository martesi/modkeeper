package screens

import (
	"image/color"
	"testing"

	s "github.com/egoist/mygo/style"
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
			tester := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(theme.value)
				center.View()
			}, 700, 600)
			progress, ok := tester.AccessByRole(ui.RoleProgress, "Working")
			if !ok || progress.Max != 1 || progress.Now != 0.5 || progress.Bounds.W < 20 {
				t.Fatalf("progress did not expose half completion: %+v", progress)
			}
			image := tester.Image()
			y := int(progress.Bounds.Y + progress.Bounds.H/2)
			left := int(progress.Bounds.X + progress.Bounds.W*0.25)
			right := int(progress.Bounds.X + progress.Bounds.W*0.75)
			fill, track := image.RGBAAt(left, y), image.RGBAAt(right, y)
			before := image.RGBAAt(right, int(progress.Bounds.Y+progress.Bounds.H)+1)
			if fill != (color.RGBA{R: theme.value.Accent.R, G: theme.value.Accent.G, B: theme.value.Accent.B, A: 255}) ||
				!taskPixelMatchesOverlay(track, before, theme.value.Border) || fill == track {
				t.Fatalf("rendered progress fill/track = %v / %v, want %v / %v over %v", fill, track, theme.value.Accent, theme.value.Border, before)
			}
		})
	}
}

func taskPixelMatchesOverlay(actual, base color.RGBA, overlay s.Color) bool {
	matches := func(pixel, background, top uint8) bool {
		expected := (int(top)*int(overlay.A) + int(background)*(255-int(overlay.A)) + 127) / 255
		return int(pixel) >= expected-1 && int(pixel) <= expected+1
	}
	return matches(actual.R, base.R, overlay.R) && matches(actual.G, base.G, overlay.G) && matches(actual.B, base.B, overlay.B)
}
