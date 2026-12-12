//go:build js && wasm && library_pair

package screens

import (
	"syscall/js"

	"github.com/egoist/mygo/ui"
)

func libraryPairTraceFrame(c *ui.Context, view string) {
	root := libraryPairTraceRoot()
	previous := libraryPairFrame{}
	if frame := root.Get("__frame"); frame.Type() == js.TypeObject {
		previous = libraryPairFrame{Width: float32(frame.Get("width").Float()), Height: float32(frame.Get("height").Float()), View: frame.Get("view").String()}
	}
	width, height := c.Size()
	current := libraryPairFrame{Width: width, Height: height, View: view}
	root.Set("__layout", map[string]any{"width": previous.Width, "height": previous.Height, "view": previous.View})
	root.Set("__frame", map[string]any{"width": current.Width, "height": current.Height, "view": current.View})
	if libraryPairFrameChanged(previous, current) {
		c.Invalidate()
	}
}

// libraryPairTrace exposes previous-frame layout only in the comparison build.
func libraryPairTrace(c *ui.Context, name string, element ui.Element) {
	root := libraryPairTraceRoot()
	r := element.Bounds()
	root.Set(name, map[string]any{"x": r.X, "y": r.Y, "width": r.W, "height": r.H})
	requestKey := "__requested_" + name
	if libraryPairNeedsFrame(name, r, root.Get(requestKey).Truthy()) {
		root.Set(requestKey, true)
		c.Invalidate()
	} else if r.W > 0 && r.H > 0 {
		root.Set(requestKey, false)
	}
}

func libraryPairTraceRoot() js.Value {
	root := js.Global().Get("__modkeeperLibraryGeometry")
	if root.IsUndefined() {
		root = js.Global().Get("Object").New()
		js.Global().Set("__modkeeperLibraryGeometry", root)
	}
	return root
}
