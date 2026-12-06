//go:build !js || !palette_trace

package uiapp

const paletteTraceEnabled = false

func paletteTrace(string, map[string]any) {}
