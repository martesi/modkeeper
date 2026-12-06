//go:build js && palette_trace

package uiapp

import "syscall/js"

const paletteTraceEnabled = true

// The paired browser runner installs this callback in its disposable page.
// Normal builds do not expose palette state to JavaScript.
func paletteTrace(event string, fields map[string]any) {
	callback := js.Global().Get("__modkeeperPaletteTrace")
	if callback.Type() == js.TypeFunction {
		callback.Invoke(event, js.ValueOf(fields))
	}
}
