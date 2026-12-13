//go:build !server

package main

import (
	"testing"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

func TestWindowBackdropWindowsBuild(t *testing.T) {
	for _, tc := range []struct {
		build uint32
		want  mygo.Vibrancy
	}{{0, ""}, {19045, ""}, {22000, ""}, {22620, ""}, {22621, mygo.VibrancyMica}, {26100, mygo.VibrancyMica}} {
		if got := materialForWindowsBuild(tc.build); got != tc.want {
			t.Fatalf("build %d: material=%q, want %q", tc.build, got, tc.want)
		}
	}
	// Independently check the running Windows kernel; hosted Server is not
	// an interactive Windows 11 compositor or proof of rendered material.
	major, minor, build := windows.RtlGetNtVersionNumbers()
	v := windows.RtlGetVersion()
	got := initialWindowMaterial()
	t.Logf("Windows %d.%d.%d product type %d, creation material %q", major, minor, build, v.ProductType, got)
	if build == 0 || build != v.BuildNumber || (got == mygo.VibrancyMica) != (build >= 22621) {
		t.Fatalf("OS build %d disagrees with RtlGetVersion %d or initial material %q", build, v.BuildNumber, got)
	}
}
