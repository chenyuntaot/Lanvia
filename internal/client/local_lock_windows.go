package client

import (
	"os"

	"golang.org/x/sys/windows"
)

func acquireLocalLock(file *os.File) error {
	var start windows.Overlapped
	return windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &start)
}
