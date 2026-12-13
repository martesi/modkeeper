//go:build !windows && !server

package main

import "github.com/egoist/mygo"

func initialWindowMaterial() mygo.Vibrancy { return mygo.VibrancyNone }
