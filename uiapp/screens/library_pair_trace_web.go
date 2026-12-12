//go:build js && wasm && library_pair

package screens

import (
	"syscall/js"

	"github.com/egoist/mygo/ui"
)

func libraryPairTraceFrame(view string) {
	window := ui.Current().Size()
	ui.Effect(func() {
		size := window.Get()
		frame := map[string]any{"width": size.Width, "height": size.Height, "view": view}
		root := libraryPairTraceRoot()
		root.Set("__layout", frame)
		root.Set("__frame", frame)
	})
}

// libraryPairTrace exposes laid-out bounds only in the comparison build.
func libraryPairTrace(name string, element ui.Element) {
	element.Draw(func(_ *ui.Painter, _ ui.Rect) {
		r := element.Bounds()
		libraryPairTraceRoot().Set(name, map[string]any{"x": r.X, "y": r.Y, "width": r.W, "height": r.H})
	})
}

func libraryPairTraceRoot() js.Value {
	root := js.Global().Get("__modkeeperLibraryGeometry")
	if root.IsUndefined() {
		root = js.Global().Get("Object").New()
		js.Global().Set("__modkeeperLibraryGeometry", root)
	}
	return root
}
