//go:build windows

package dirs

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

var errLockWouldBlock = errors.New("instance lock would block")

func lockInstanceFile(f *os.File) error {
	ol := new(windows.Overlapped)
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol); err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return errLockWouldBlock
		}
		return err
	}
	return nil
}

func unlockInstanceFile(f *os.File) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, new(windows.Overlapped))
}
