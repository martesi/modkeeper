//go:build !server && windows

package backend

import "golang.org/x/sys/windows"

func init() {
	runWindowsShellExecute = shellExecutePath
}

func shellExecutePath(path string, isDir bool) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}
