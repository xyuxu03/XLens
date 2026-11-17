package dirs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ErrInstanceLocked reports that another XLens control plane owns the data dir.
var ErrInstanceLocked = errors.New("xlens data directory is already in use")

// InstanceLock is an OS-backed, non-blocking data-directory lock. Closing the
// process also releases it, including crashes; no stale PID file is involved.
type InstanceLock struct {
	file *os.File
	once sync.Once
	err  error
}

// AcquireInstanceLock exclusively locks dir for one control-plane process.
func AcquireInstanceLock(dir string) (*InstanceLock, error) {
	if dir == "" {
		return nil, fmt.Errorf("data directory is empty")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, ".xlens.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockInstanceFile(f); err != nil {
		_ = f.Close()
		if errors.Is(err, errLockWouldBlock) {
			return nil, fmt.Errorf("%w: %s", ErrInstanceLocked, dir)
		}
		return nil, fmt.Errorf("lock data directory %s: %w", dir, err)
	}
	return &InstanceLock{file: f}, nil
}

// Close releases the lock. It is safe to call more than once.
func (l *InstanceLock) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	l.once.Do(func() {
		unlockErr := unlockInstanceFile(l.file)
		closeErr := l.file.Close()
		l.err = errors.Join(unlockErr, closeErr)
	})
	return l.err
}
