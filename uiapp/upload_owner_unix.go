//go:build unix

package uiapp

import (
	"os"

	"golang.org/x/sys/unix"
)

type uploadOwnerLock struct{ file *os.File }

func acquireUploadOwnerLock(path string) (*uploadOwnerLock, bool, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, false, err
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = file.Close()
		if err == unix.EWOULDBLOCK || err == unix.EAGAIN {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &uploadOwnerLock{file: file}, true, nil
}

func (l *uploadOwnerLock) Close() {
	if l != nil && l.file != nil {
		_ = unix.Flock(int(l.file.Fd()), unix.LOCK_UN)
		_ = l.file.Close()
	}
}
