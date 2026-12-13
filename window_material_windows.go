//go:build !server

package main

import (
	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

func initialWindowMaterial() mygo.Vibrancy {
	return materialForWindowsBuild(windows.RtlGetVersion().BuildNumber)
}

// DWMWA_SYSTEMBACKDROP_TYPE was introduced in Windows 11 22H2.
// Whether MyGo actually obtained a composition surface is checked at mount.
func materialForWindowsBuild(build uint32) mygo.Vibrancy {
	if build >= 22621 {
		return mygo.VibrancyMica
	}
	return mygo.VibrancyNone
}
