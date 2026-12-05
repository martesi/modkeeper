package screens

import "github.com/egoist/mygo/ui"

type libraryPairFrame struct {
	Width, Height float32
	View          string
}

func libraryPairFrameChanged(previous, current libraryPairFrame) bool {
	return previous != current
}

// A new element has no previous-frame bounds. Request one follow-up frame for
// each transition to the grid or list, but never spin on a zero-sized control.
func libraryPairNeedsFrame(name string, bounds ui.Rect, requested bool) bool {
	return (name == "view.list" || name == "header.name") &&
		(bounds.W <= 0 || bounds.H <= 0) && !requested
}
