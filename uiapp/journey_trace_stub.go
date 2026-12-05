//go:build !js || !wasm || !journey_trace

package uiapp

import "github.com/egoist/mygo/ui"

func JourneyTrace(string, map[string]any)                      {}
func JourneyTraceElement(string, ui.Element)                   {}
func JourneyTraceElementReady(*ui.Context, string, ui.Element) {}
func JourneyTraceClear(string)                                 {}
func journeyTraceNav(*ui.Context, string, ui.Element)          {}
