package screens

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestLibraryPairTraceSchedulesBoundsAfterTransition(t *testing.T) {
	populated := ui.NewSignal(false)
	var bounds ui.Rect
	tester := ui.NewTester(func() {
		ui.Button("Populate library").OnClick(func() { populated.Set(true) })
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Show(populated.Get, func() {
				el := libraryControl("List view", libraryListIcon, false, false, false)
				size := el.Size()
				ui.Effect(func() {
					if size.Get().Width > 0 {
						bounds = el.Bounds()
					}
				})
			})
		})
	}, 800, 600)
	if err := tester.Click("Populate library"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if bounds.W == 0 || bounds.H == 0 {
		t.Fatalf("newly rendered control has no previous-frame bounds: %+v", bounds)
	}
}

func TestLibraryPairTraceFollowsResize(t *testing.T) {
	var traced ui.Rect
	tester := ui.NewTester(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			el := libraryControl("List view", libraryListIcon, false, false, false)
			el.Draw(func(_ *ui.Painter, _ ui.Rect) { traced = el.Bounds() })
		})
	}, 800, 600)
	tester.Frame()
	tester.Resize(350, 600)
	actual, found := tester.Find("List view")
	if !found || traced.X != actual.X {
		t.Fatalf("trace did not follow resize: trace=%+v actual=%+v found=%v", traced, actual, found)
	}
}
