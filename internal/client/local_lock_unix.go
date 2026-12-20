//go:build linux || darwin

package client

import (
	"os"

	"golang.org/x/sys/unix"
)

func acquireLocalLock(file *os.File) error {
	for {
		err := unix.Flock(int(file.Fd()), unix.LOCK_EX)
		if err != unix.EINTR {
			return err
		}
	}
}
