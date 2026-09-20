// Package cancel holds an in-process registry of job cancel funcs keyed by
// scan, used to interrupt in-flight jobs for pause_graceful and cancel.
// Interrupted jobs are requeued by the worker (partial results kept).
package cancel

import (
	"context"
	"sync"
)

// Registry maps (scanID, jobID) to a cancel func.
type Registry struct {
	mu     sync.Mutex
	byKey  map[string]context.CancelFunc
	byScan map[string]map[string]struct{}
}

// New builds a Registry.
func New() *Registry {
	return &Registry{byKey: map[string]context.CancelFunc{}, byScan: map[string]map[string]struct{}{}}
}

func key(scanID, jobID string) string { return scanID + "\x00" + jobID }

// Add registers a cancel func and returns an unregister function.
func (r *Registry) Add(scanID, jobID string, cancel context.CancelFunc) func() {
	if r == nil {
		return func() {}
	}
	k := key(scanID, jobID)
	r.mu.Lock()
	r.byKey[k] = cancel
	if r.byScan[scanID] == nil {
		r.byScan[scanID] = map[string]struct{}{}
	}
	r.byScan[scanID][k] = struct{}{}
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		delete(r.byKey, k)
		if m := r.byScan[scanID]; m != nil {
			delete(m, k)
			if len(m) == 0 {
				delete(r.byScan, scanID)
			}
		}
		r.mu.Unlock()
	}
}

// CancelScan cancels all in-flight jobs of a scan and returns how many.
func (r *Registry) CancelScan(scanID string) int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	keys := make([]string, 0, len(r.byScan[scanID]))
	for k := range r.byScan[scanID] {
		keys = append(keys, k)
	}
	cancels := make([]context.CancelFunc, 0, len(keys))
	for _, k := range keys {
		if c := r.byKey[k]; c != nil {
			cancels = append(cancels, c)
		}
	}
	r.mu.Unlock()
	for _, c := range cancels {
		c()
	}
	return len(cancels)
}

// Active returns the number of registered in-flight jobs (tests/metrics).
func (r *Registry) Active() int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.byKey)
}
