package uiapp

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestJourneyTraceNavRequestsOneFrameForNewBounds(t *testing.T) {
	if !journeyTraceNeedsFrame(ui.Rect{}, false) || journeyTraceNeedsFrame(ui.Rect{}, true) {
		t.Fatal("empty bounds must request exactly one follow-up frame")
	}
	if journeyTraceNeedsFrame(ui.Rect{W: 10, H: 10}, false) {
		t.Fatal("populated bounds must not request a frame")
	}
}

func TestJourneyTraceNavPublishesBoundsAfterFirstFrame(t *testing.T) {
	shown, requested := false, false
	var bounds ui.Rect
	tester := ui.NewTester(func(c *ui.Context) {
		if shown {
			bounds = ui.Button(c, "Registry").Bounds()
			if journeyTraceNeedsFrame(bounds, requested) {
				requested = true
				c.Invalidate()
			}
		}
	}, 800, 600)
	shown = true
	tester.Frame()
	if !requested || bounds.W <= 0 || bounds.H <= 0 {
		t.Fatalf("follow-up frame did not publish bounds: requested=%v bounds=%+v", requested, bounds)
	}
}

func TestJourneyTraceReadinessLifecycle(t *testing.T) {
	var state journeyTraceReadiness
	zero, positive := ui.Rect{}, ui.Rect{X: 10, Y: 20, W: 32, H: 32}
	var published *ui.Rect
	requests := 0
	update := func(bounds *ui.Rect) {
		state.update(bounds, func() { value := *bounds; published = &value }, func() { published = nil }, func() { requests++ })
	}
	update(&zero)
	update(&zero)
	if requests != 1 || published == nil || *published != zero {
		t.Fatalf("empty bounds: requests=%d published=%v", requests, published)
	}
	update(nil)
	if published != nil {
		t.Fatal("clear retained the trace")
	}
	update(&zero)
	update(&zero)
	update(&positive)
	if requests != 2 || published == nil || *published != positive {
		t.Fatalf("reopen: requests=%d published=%v", requests, published)
	}
	update(nil)
	if published != nil {
		t.Fatal("clear retained the populated trace")
	}
}
