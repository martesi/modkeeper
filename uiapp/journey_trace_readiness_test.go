package uiapp

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestJourneyTraceLayoutDoesNotReusePreviousListingBounds(t *testing.T) {
	listing := ui.NewSignal("home")
	initial := map[string]ui.Rect{}
	settled := map[string]ui.Rect{}
	tester := ui.NewTester(func() {
		ui.Button("Change listing").OnClick(func() { listing.Set("game") })
		ui.DynamicOn(listing.Get, func(path string) {
			el := ui.Button("Select this directory").Key(JourneyTraceKey("select", path, "ready"))
			initial[path] = el.Bounds()
			size := el.Size()
			ui.Effect(func() {
				if size.Get().Width > 0 {
					settled[path] = el.Bounds()
				}
			})
		})
	}, 800, 600)
	tester.Frame()
	if settled["home"].W <= 0 {
		t.Fatalf("initial listing has no bounds: %+v", settled)
	}
	if err := tester.Click("Change listing"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if initial["game"].W > 0 || settled["game"].W <= 0 {
		t.Fatalf("changed listing bounds: initial=%+v settled=%+v", initial, settled)
	}
}

func TestJourneyTraceNavPublishesBoundsAfterFirstFrame(t *testing.T) {
	shown := ui.NewSignal(false)
	var bounds ui.Rect
	tester := ui.NewTester(func() {
		ui.Button("Show navigation").OnClick(func() { shown.Set(true) })
		ui.Show(shown.Get, func() {
			el := ui.Button("Registry")
			size := el.Size()
			ui.Effect(func() {
				if size.Get().Width > 0 {
					bounds = el.Bounds()
				}
			})
		})
	}, 800, 600)
	if err := tester.Click("Show navigation"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if bounds.W <= 0 || bounds.H <= 0 {
		t.Fatalf("follow-up frame did not publish bounds: %+v", bounds)
	}
}
