package realtime

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	defaultMaxFrames = 64
	defaultMaxBytes  = 256 * 1024
	frameOverhead    = 24
)

// Frame is one SSE event ready to be written by the HTTP handler. Fields are
// plain data; subscriptions never hold a Gin context or ResponseWriter.
type Frame struct {
	ID    string
	Event string
	Data  []byte
}

func frameSize(f Frame) int {
	return len(f.ID) + len(f.Event) + len(f.Data) + frameOverhead
}

func isPriorityEvent(event string) bool {
	switch event {
	case "terminal", "removed", "access_revoked", "draining":
		return true
	}
	return false
}

// Subscription is a bounded per-connection queue. Publishers never block: a
// slow client that cannot keep up is disconnected instead of stalling the
// reconciler.
type Subscription struct {
	hub       *Hub
	scope     Scope
	principal string
	viewer    bool

	maxFrames int
	maxBytes  int

	mu       sync.Mutex
	queue    []Frame
	bytes    int
	closed   bool
	slow     bool
	closeOne sync.Once
	notify   chan struct{}
	closedCh chan struct{}
}

func newSubscription(h *Hub, scope Scope, principal string, viewer bool) *Subscription {
	maxFrames := h.cfg.MaxFrames
	if maxFrames <= 0 {
		maxFrames = defaultMaxFrames
	}
	maxBytes := h.cfg.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}
	return &Subscription{
		hub: h, scope: scope, principal: principal, viewer: viewer,
		maxFrames: maxFrames, maxBytes: maxBytes,
		notify: make(chan struct{}, 1), closedCh: make(chan struct{}),
	}
}

func (s *Subscription) Scope() Scope            { return s.scope }
func (s *Subscription) Principal() string       { return s.principal }
func (s *Subscription) Viewer() bool            { return s.viewer }
func (s *Subscription) Notify() <-chan struct{} { return s.notify }
func (s *Subscription) Closed() <-chan struct{} { return s.closedCh }

// Unsubscribe detaches the subscription from the hub and closes it. It is
// idempotent and safe to call from the handler goroutine on every exit path.
func (s *Subscription) Unsubscribe() {
	if s == nil {
		return
	}
	if s.hub != nil {
		s.hub.unsubscribe(s)
	}
	s.mu.Lock()
	if !s.closed {
		s.queue = nil
		s.bytes = 0
		s.closed = true
		s.closeOne.Do(func() { close(s.closedCh) })
		s.signalLocked()
	}
	s.mu.Unlock()
}

// TryNext pops the oldest queued frame without blocking. It returns false
// when nothing is queued, including after the subscription has been closed
// and drained.
func (s *Subscription) TryNext() (Frame, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 {
		return Frame{}, false
	}
	f := s.queue[0]
	copy(s.queue, s.queue[1:])
	s.queue[len(s.queue)-1] = Frame{}
	s.queue = s.queue[:len(s.queue)-1]
	s.bytes -= frameSize(f)
	if s.bytes < 0 {
		s.bytes = 0
	}
	return f, true
}

// IsClosed reports whether the subscription has been closed. Already queued
// frames (for example a final draining/access_revoked frame) remain readable
// via TryNext until drained.
func (s *Subscription) IsClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// Slow reports whether the subscription was closed because its queue
// overflowed.
func (s *Subscription) Slow() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.slow
}

func (s *Subscription) signalLocked() {
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

func (s *Subscription) closeLocked() {
	s.closed = true
	s.closeOne.Do(func() { close(s.closedCh) })
}

func (s *Subscription) removeAtLocked(i int) {
	f := s.queue[i]
	copy(s.queue[i:], s.queue[i+1:])
	s.queue[len(s.queue)-1] = Frame{}
	s.queue = s.queue[:len(s.queue)-1]
	s.bytes -= frameSize(f)
	if s.bytes < 0 {
		s.bytes = 0
	}
}

func (s *Subscription) failSlowLocked() {
	s.slow = true
	s.queue = nil
	s.bytes = 0
	s.closeLocked()
	s.signalLocked()
}

// terminateWith discards buffered normal frames and leaves at most one final
// control frame (draining/access_revoked) before closing the subscription.
func (s *Subscription) terminateWith(f *Frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed && s.queue == nil {
		return
	}
	s.queue = nil
	s.bytes = 0
	if f != nil && !isPriorityEvent(f.Event) {
		// still deliver the frame; caller controls the event type
	}
	if f != nil {
		s.queue = append(s.queue, *f)
		s.bytes = frameSize(*f)
	}
	s.closeLocked()
	s.signalLocked()
}

// enqueue adds a frame under the subscription lock. Priority frames evict
// queued normal frames to make room; normal frames are coalesced and a queue
// that still overflows disconnects the slow client.
func (s *Subscription) enqueue(f Frame, priority bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	size := frameSize(f)

	if priority {
		for (len(s.queue) >= s.maxFrames || s.bytes+size > s.maxBytes) && len(s.queue) > 0 {
			idx := -1
			for i, qf := range s.queue {
				if !isPriorityEvent(qf.Event) {
					idx = i
					break
				}
			}
			if idx < 0 {
				break
			}
			s.removeAtLocked(idx)
		}
		if len(s.queue) >= s.maxFrames || s.bytes+size > s.maxBytes {
			s.failSlowLocked()
			return false
		}
		s.queue = append(s.queue, f)
		s.bytes += size
		s.signalLocked()
		return true
	}

	if idx, merged, ok := s.coalesceLocked(f); ok {
		old := s.queue[idx]
		s.queue[idx] = merged
		s.bytes += frameSize(merged) - frameSize(old)
		if len(s.queue) > s.maxFrames || s.bytes > s.maxBytes {
			s.failSlowLocked()
			return false
		}
		s.signalLocked()
		return true
	}

	if len(s.queue) >= s.maxFrames || s.bytes+size > s.maxBytes {
		s.failSlowLocked()
		return false
	}
	s.queue = append(s.queue, f)
	s.bytes += size
	s.signalLocked()
	return true
}

func (s *Subscription) coalesceLocked(f Frame) (int, Frame, bool) {
	switch f.Event {
	case "snapshot":
		for i := len(s.queue) - 1; i >= 0; i-- {
			if s.queue[i].Event == "snapshot" {
				return i, f, true
			}
		}
	case "changed":
		var incoming changedData
		if err := json.Unmarshal(f.Data, &incoming); err != nil {
			return -1, Frame{}, false
		}
		for i := len(s.queue) - 1; i >= 0; i-- {
			if s.queue[i].Event != "changed" {
				continue
			}
			var old changedData
			if err := json.Unmarshal(s.queue[i].Data, &old); err != nil {
				return -1, Frame{}, false
			}
			merged := mergeChanged(old, incoming)
			merged.V = StreamVersion
			return i, Frame{ID: f.ID, Event: "changed", Data: encodeJSON(merged)}, true
		}
	case "scope_changed":
		var incoming scopeChangedData
		if err := json.Unmarshal(f.Data, &incoming); err != nil {
			return -1, Frame{}, false
		}
		for i := len(s.queue) - 1; i >= 0; i-- {
			if s.queue[i].Event != "scope_changed" {
				continue
			}
			var old scopeChangedData
			if err := json.Unmarshal(s.queue[i].Data, &old); err != nil {
				return -1, Frame{}, false
			}
			merged := mergeScopeChanged(old, incoming)
			merged.V = StreamVersion
			return i, Frame{ID: f.ID, Event: "scope_changed", Data: encodeJSON(merged)}, true
		}
	}
	return -1, Frame{}, false
}

func mergeChanged(a, b changedData) changedData {
	out := changedData{V: StreamVersion, ScanID: b.ScanID}
	if out.ScanID == "" {
		out.ScanID = a.ScanID
	}
	res := make(map[string]struct{}, len(a.Resources)+len(b.Resources))
	for _, r := range a.Resources {
		if r != "" {
			res[r] = struct{}{}
		}
	}
	for _, r := range b.Resources {
		if r != "" {
			res[r] = struct{}{}
		}
	}
	out.Resources = sortedSet(res)
	out.LatestEventSeq = maxDecimal(a.LatestEventSeq, b.LatestEventSeq)
	return out
}

func mergeScopeChanged(a, b scopeChangedData) scopeChangedData {
	out := scopeChangedData{V: StreamVersion, Scope: b.Scope, ProjectID: b.ProjectID}
	if out.Scope == "" {
		out.Scope = a.Scope
	}
	if out.ProjectID == "" {
		out.ProjectID = a.ProjectID
	}
	changes := make(map[string]struct{}, len(a.Changes)+len(b.Changes))
	for _, c := range a.Changes {
		if c != "" {
			changes[c] = struct{}{}
		}
	}
	for _, c := range b.Changes {
		if c != "" {
			changes[c] = struct{}{}
		}
	}
	out.Changes = sortedSet(changes)
	out.ScanIDs = capStrings(append(append([]string(nil), a.ScanIDs...), b.ScanIDs...), maxIDList)
	out.ProjectIDs = capStrings(append(append([]string(nil), a.ProjectIDs...), b.ProjectIDs...), maxIDList)
	return out
}

func sortedSet(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func maxDecimal(a, b string) string {
	ai, _ := strconv.ParseInt(strings.TrimSpace(a), 10, 64)
	bi, _ := strconv.ParseInt(strings.TrimSpace(b), 10, 64)
	if bi > ai {
		return strconv.FormatInt(bi, 10)
	}
	if ai > 0 {
		return strconv.FormatInt(ai, 10)
	}
	return ""
}
