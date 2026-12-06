//go:build !js || !wasm || !library_pair

package screens

import "github.com/egoist/mygo/ui"

func libraryPairTrace(*ui.Context, string, ui.Element) {}

func libraryPairTraceFrame(*ui.Context, string) {}
