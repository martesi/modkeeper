//go:build windows

package uiapp

import (
	"os"

	"golang.org/x/sys/windows"
)

type uploadOwnerLock struct {
	file    *os.File
	overlap windows.Overlapped
}

func acquireUploadOwnerLock(path string) (*uploadOwnerLock, bool, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, false, err
	}
	lock := &uploadOwnerLock{file: file}
	err = windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &lock.overlap)
	if err != nil {
		_ = file.Close()
		if err == windows.ERROR_LOCK_VIOLATION {
			return nil, false, nil
		}
		return nil, false, err
	}
	return lock, true, nil
}

func (l *uploadOwnerLock) Close() {
	if l != nil && l.file != nil {
		_ = windows.UnlockFileEx(windows.Handle(l.file.Fd()), 0, 1, 0, &l.overlap)
		_ = l.file.Close()
	}
}
