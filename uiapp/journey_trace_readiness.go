package uiapp

import "github.com/egoist/mygo/ui"

// Bounds describe the previous frame; request at most one frame for a new item.
func journeyTraceNeedsFrame(bounds ui.Rect, requested bool) bool {
	return (bounds.W <= 0 || bounds.H <= 0) && !requested
}

type journeyTraceReadiness struct {
	requested bool
}

func journeyTraceKey(c *ui.Context, name, displayedPath, listingKey string) *ui.Context {
	return c.Key([3]string{name, displayedPath, listingKey})
}

func (s *journeyTraceReadiness) update(bounds *ui.Rect, publish, clear, invalidate func()) {
	if bounds == nil {
		s.requested = false
		clear()
		return
	}
	publish()
	if journeyTraceNeedsFrame(*bounds, s.requested) {
		s.requested = true
		invalidate()
	} else if bounds.W > 0 && bounds.H > 0 {
		s.requested = false
	}
}
