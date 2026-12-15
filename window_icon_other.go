//go:build !windows && !server

package main

import "runtime"

// MyGo exposes a per-window icon on X11, not Wayland or macOS.
func needsWindowIcon() bool { return runtime.GOOS == "linux" }
