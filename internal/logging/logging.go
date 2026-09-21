// Package logging provides a size-based rotating file writer and console/file
// dual-writer assembly for slog. Standard-library only (ADR 0007).
package logging

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Rotator is a size-based rotating file writer: writes go to
// <dir>/<name>; when it exceeds MaxBytes it is renamed to
// <dir>/<name>-<unix-millis> and a fresh file is opened, keeping at most
// KeepFiles of the old segments.
type Rotator struct {
	dir      string
	name     string
	MaxBytes int64
	Keep     int

	mu   sync.Mutex
	f    *os.File
	size int64
}

// NewRotator builds a rotator writing <dir>/<name>.
func NewRotator(dir, name string) (*Rotator, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	r := &Rotator{dir: dir, name: name, MaxBytes: 10 * 1024 * 1024, Keep: 7}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Rotator) open() error {
	f, err := os.OpenFile(filepath.Join(r.dir, r.name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	r.f = f
	r.size = st.Size()
	return nil
}

// Write writes to the current file, rotating when the size cap is hit.
func (r *Rotator) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		if err := r.open(); err != nil {
			return 0, err
		}
	}
	if r.size+int64(len(p)) > r.MaxBytes {
		if err := r.rotate(); err != nil {
			// rotation failed: keep writing to the current file
			// rather than dropping the log line.
			_, _ = r.f.Write(p)
			return len(p), nil
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// Close closes the current file.
func (r *Rotator) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}

// Path is the active log file path.
func (r *Rotator) Path() string { return filepath.Join(r.dir, r.name) }

func (r *Rotator) rotate() error {
	if err := r.f.Close(); err != nil {
		return err
	}
	stamp := time.Now().UnixMilli()
	archived := filepath.Join(r.dir, fmt.Sprintf("%s-%d", r.name, stamp))
	if err := os.Rename(filepath.Join(r.dir, r.name), archived); err != nil {
		return err
	}
	r.prune()
	return r.open()
}

// prune removes the oldest archived segments beyond Keep.
func (r *Rotator) prune() {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return
	}
	var archived []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), r.name+"-") {
			archived = append(archived, e.Name())
		}
	}
	if len(archived) <= r.Keep {
		return
	}
	sort.Strings(archived) // timestamp suffixes sort chronologically
	for _, old := range archived[:len(archived)-r.Keep] {
		_ = os.Remove(filepath.Join(r.dir, old))
	}
}

// DualWriter returns a writer duplicating writes to the console and the
// rotator. The caller owns closing the rotator.
func DualWriter(console io.Writer, file *Rotator) io.Writer {
	return io.MultiWriter(console, file)
}
