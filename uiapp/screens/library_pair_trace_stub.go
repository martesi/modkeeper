//go:build !js || !wasm || !library_pair

package screens

import "github.com/egoist/mygo/ui"

func libraryPairTrace(string, ui.Element) {}

func libraryPairTraceFrame(string) {}
