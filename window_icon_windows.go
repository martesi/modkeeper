//go:build !server

package main

import "golang.org/x/sys/windows"

// MyGo loads group icon #1 from the executable. Keep that multi-size ICO
// when packaged; ordinary go build/run binaries have no resource.
func needsWindowIcon() bool {
	_, err := windows.FindResource(0, windows.ResourceID(1), windows.RT_GROUP_ICON)
	return err != nil
}
