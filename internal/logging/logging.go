// Package logging provides a size-based rotating file writer and console/file
// dual-writer assembly for slog. Standard-library only (ADR 0007).
package logging

import (
	"errors"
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
			// Never report success after a failed rotation. The console half of
			// DualWriter still receives this line, and stderr gets an explicit
			// diagnostic even when a slog backend discards writer errors.
			fmt.Fprintf(os.Stderr, "xlens: log rotation failed: %v\n", err)
			return 0, fmt.Errorf("rotate log: %w", err)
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
	if r.f == nil {
		return fmt.Errorf("active log is closed")
	}
	closeErr := r.f.Close()
	// A closed handle must never remain in r.f: the next Write either uses a
	// freshly opened file or returns its own open error.
	r.f = nil
	if closeErr != nil {
		openErr := r.open()
		return errors.Join(closeErr, openErr)
	}
	archived := filepath.Join(r.dir, fmt.Sprintf("%s-%d", r.name, time.Now().UnixNano()))
	if err := os.Rename(filepath.Join(r.dir, r.name), archived); err != nil {
		// Rename failed before the active path changed. Reopen it so this
		// writer can recover on a later call, while still returning the error.
		openErr := r.open()
		return errors.Join(err, openErr)
	}
	openErr := r.open()
	pruneErr := r.prune()
	return errors.Join(openErr, pruneErr)
}

// prune removes the oldest archived segments beyond Keep.
func (r *Rotator) prune() error {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return err
	}
	var archived []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), r.name+"-") {
			archived = append(archived, e.Name())
		}
	}
	if len(archived) <= r.Keep {
		return nil
	}
	sort.Strings(archived) // timestamp suffixes sort chronologically
	var errs []error
	for _, old := range archived[:len(archived)-r.Keep] {
		if err := os.Remove(filepath.Join(r.dir, old)); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// DualWriter returns a writer duplicating writes to the console and the
// rotator. The caller owns closing the rotator.
func DualWriter(console io.Writer, file *Rotator) io.Writer {
	return io.MultiWriter(console, file)
}
