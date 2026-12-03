//go:build js && wasm && journey_trace

package uiapp

import (
	"encoding/json"
	"syscall/js"

	"github.com/egoist/mygo/ui"
)

var journeyTraceReadinessByName = map[string]*journeyTraceReadiness{}

// JourneyTraceContextKey gives each traced listing its own element identity.
func JourneyTraceContextKey(c *ui.Context, name, displayedPath, listingKey string) *ui.Context {
	return journeyTraceKey(c, name, displayedPath, listingKey)
}

// JourneyTraceElementLayout publishes bounds only after the keyed layout has run.
func JourneyTraceElementLayout(c *ui.Context, name string, element ui.Element, key string) {
	bounds := element.Bounds()
	if bounds.W <= 0 || bounds.H <= 0 {
		journeyTraceRoot().Delete(name)
		c.Invalidate()
		return
	}
	JourneyTrace(name, map[string]any{
		"x": float64(bounds.X), "y": float64(bounds.Y),
		"width": float64(bounds.W), "height": float64(bounds.H),
		"focused": element.Focused(), "layoutKey": key,
	})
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
	bounds := element.Bounds()
	JourneyTrace(name, map[string]any{
		"x": float64(bounds.X), "y": float64(bounds.Y),
		"width": float64(bounds.W), "height": float64(bounds.H),
		"focused": element.Focused(),
	})
}

func journeyTraceNav(c *ui.Context, name string, element ui.Element) {
	JourneyTraceElementReady(c, name, element)
}

// JourneyTraceElementReady requests one follow-up when a new control has no bounds yet.
func JourneyTraceElementReady(c *ui.Context, name string, element ui.Element) {
	state := journeyTraceReadinessByName[name]
	if state == nil {
		state = &journeyTraceReadiness{}
		journeyTraceReadinessByName[name] = state
	}
	bounds := element.Bounds()
	state.update(&bounds, func() { JourneyTraceElement(name, element) }, nil, c.Invalidate)
}

// JourneyTraceClear removes bounds and readiness state for an absent control.
func JourneyTraceClear(name string) {
	state := journeyTraceReadinessByName[name]
	if state == nil {
		state = &journeyTraceReadiness{}
	}
	state.update(nil, nil, func() { journeyTraceRoot().Delete(name) }, nil)
	delete(journeyTraceReadinessByName, name)
}

func journeyTraceRoot() js.Value {
	root := js.Global().Get("__modkeeperJourneyTrace")
	if root.Type() != js.TypeObject {
		root = js.Global().Get("Object").New()
		js.Global().Set("__modkeeperJourneyTrace", root)
	}
	return root
}
