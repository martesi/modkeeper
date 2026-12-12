//go:build js && wasm && journey_trace

package uiapp

import (
	"encoding/json"
	"syscall/js"

	"github.com/egoist/mygo/ui"
)

var journeyTraceOwners = map[string]*struct{ live bool }{}

// JourneyTraceElementLayout publishes bounds only after the keyed layout has run.
func JourneyTraceElementLayout(name string, element ui.Element, key string) {
	watchJourneyElement(name, element, key)
}

// JourneyTrace publishes read-only state only in disposable browser journey builds.
func JourneyTrace(name string, fields map[string]any) {
	data, err := json.Marshal(fields)
	if err != nil {
		return
	}
	value := js.Global().Get("JSON").Call("parse", string(data))
	journeyTraceRoot().Set(name, value)
}

// JourneyTraceElement reports rendered bounds and actual MyGo keyboard focus.
func JourneyTraceElement(name string, element ui.Element) {
	watchJourneyElement(name, element, "")
}

func journeyTraceNav(name string, element ui.Element) {
	JourneyTraceElement(name, element)
}

func JourneyTraceElementReady(name string, element ui.Element) {
	JourneyTraceElement(name, element)
}

func watchJourneyElement(name string, element ui.Element, layoutKey string) {
	owner := &struct{ live bool }{true}
	journeyTraceOwners[name] = owner
	size, window := element.Size(), ui.Current().Size()
	ui.Effect(func() {
		actual := size.Get()
		_ = window.Get()
		focused := element.Focused()
		if journeyTraceOwners[name] != owner {
			return
		}
		if actual.Width <= 0 || actual.Height <= 0 {
			journeyTraceRoot().Delete(name)
			return
		}
		bounds := element.Bounds()
		fields := map[string]any{
			"x": bounds.X, "y": bounds.Y, "width": bounds.W, "height": bounds.H,
			"focused": focused,
		}
		if layoutKey != "" {
			fields["layoutKey"] = layoutKey
		}
		JourneyTrace(name, fields)
	})
	ui.OnCleanup(func() {
		if journeyTraceOwners[name] == owner {
			JourneyTraceClear(name)
		}
	})
}

// JourneyTraceClear removes bounds for an absent control.
func JourneyTraceClear(name string) {
	delete(journeyTraceOwners, name)
	journeyTraceRoot().Delete(name)
}

func journeyTraceRoot() js.Value {
	root := js.Global().Get("__modkeeperJourneyTrace")
	if root.Type() != js.TypeObject {
		root = js.Global().Get("Object").New()
		js.Global().Set("__modkeeperJourneyTrace", root)
	}
	return root
}
