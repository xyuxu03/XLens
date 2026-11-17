//go:build linux || darwin || dragonfly || freebsd || netbsd || openbsd || solaris

package dirs

import (
	"errors"
	"os"
	"syscall"
)

var errLockWouldBlock = errors.New("instance lock would block")

func lockInstanceFile(f *os.File) error {
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return errLockWouldBlock
		}
		return err
	}
	return nil
}

func unlockInstanceFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
