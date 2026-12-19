package realtime

import (
	"strconv"
	"strings"
	"time"
)

type replayEntry struct {
	Frame Frame
	At    time.Time
	Bytes int
}

type replayRing struct {
	entries []replayEntry
	bytes   int
}

// Resume describes what a subscriber must receive right after ready. When
// ResetReason is empty the cursor is valid for this instance and Replay
// contains the missed notifications in order. Otherwise the handler sends a
// reset frame followed by a fresh snapshot.
type Resume struct {
	Replay      []Frame
	ResetReason string
}

func parseFrameID(id string) (instance string, counter uint64, ok bool) {
	parts := strings.Split(strings.TrimSpace(id), ".")
	if len(parts) != 3 || parts[0] != "v1" || parts[1] == "" || parts[2] == "" {
		return "", 0, false
	}
	n, err := strconv.ParseUint(parts[2], 10, 64)
	if err != nil || n == 0 {
		return "", 0, false
	}
	return parts[1], n, true
}

func formatFrameID(instance string, counter uint64) string {
	return "v1." + instance + "." + strconv.FormatUint(counter, 10)
}

func (h *Hub) appendRingLocked(scope Scope, f Frame) {
	if isControlOnlyEvent(f.Event) {
		// reset/draining/access_revoked are connection-local controls; only
		// committed state hints and terminal/removed notifications replay.
		if f.Event != "removed" && f.Event != "terminal" {
			return
		}
	}
	now := h.now()
	ring := h.rings[scope]
	if ring == nil {
		ring = &replayRing{}
		h.rings[scope] = ring
	}
	size := frameSize(f)
	ring.entries = append(ring.entries, replayEntry{Frame: f, At: now, Bytes: size})
	ring.bytes += size
	h.ringBytes += size
	h.pruneRingLocked(scope, ring, now)
	h.enforceTotalRingBudgetLocked()
}

func isControlOnlyEvent(event string) bool {
	switch event {
	case "reset", "draining", "access_revoked", "ready":
		return true
	}
	return false
}

func (h *Hub) pruneRingLocked(scope Scope, ring *replayRing, now time.Time) {
	drop := 0
	for drop < len(ring.entries) {
		cut := false
		if h.cfg.ReplayTTL > 0 && now.Sub(ring.entries[drop].At) > h.cfg.ReplayTTL {
			cut = true
		}
		if h.cfg.ReplayLimit > 0 && len(ring.entries)-drop > h.cfg.ReplayLimit {
			cut = true
		}
		if h.cfg.ReplayMaxBytes > 0 && ring.bytes-ring.entries[drop].Bytes > h.cfg.ReplayMaxBytes {
			cut = true
		}
		if !cut {
			break
		}
		ring.bytes -= ring.entries[drop].Bytes
		h.ringBytes -= ring.entries[drop].Bytes
		drop++
	}
	if drop > 0 {
		copy(ring.entries, ring.entries[drop:])
		for i := len(ring.entries) - drop; i < len(ring.entries); i++ {
			ring.entries[i] = replayEntry{}
		}
		ring.entries = ring.entries[:len(ring.entries)-drop]
	}
	if ring.bytes < 0 {
		ring.bytes = 0
	}
	if len(ring.entries) == 0 {
		delete(h.rings, scope)
		if h.ringBytes < 0 {
			h.ringBytes = 0
		}
	}
}

func (h *Hub) enforceTotalRingBudgetLocked() {
	if h.cfg.MaxReplayTotalBytes <= 0 {
		return
	}
	for h.ringBytes > h.cfg.MaxReplayTotalBytes {
		var targetScope Scope
		found := false
		var oldest time.Time
		for scope, ring := range h.rings {
			if len(ring.entries) == 0 {
				continue
			}
			at := ring.entries[0].At
			if !found || at.Before(oldest) {
				found = true
				oldest = at
				targetScope = scope
			}
		}
		if !found {
			return
		}
		ring := h.rings[targetScope]
		e := ring.entries[0]
		ring.bytes -= e.Bytes
		h.ringBytes -= e.Bytes
		copy(ring.entries, ring.entries[1:])
		ring.entries[len(ring.entries)-1] = replayEntry{}
		ring.entries = ring.entries[:len(ring.entries)-1]
		if len(ring.entries) == 0 {
			delete(h.rings, targetScope)
		}
	}
	if h.ringBytes < 0 {
		h.ringBytes = 0
	}
}

func (h *Hub) cleanupRingsLocked(now time.Time) {
	for scope, ring := range h.rings {
		h.pruneRingLocked(scope, ring, now)
	}
}

func (h *Hub) resumeLocked(scope Scope, lastID string) Resume {
	lastID = strings.TrimSpace(lastID)
	if lastID == "" {
		return Resume{ResetReason: "no_cursor"}
	}
	inst, counter, ok := parseFrameID(lastID)
	if !ok {
		return Resume{ResetReason: "invalid_cursor"}
	}
	if inst != h.instance {
		return Resume{ResetReason: "instance_changed"}
	}
	h.cleanupRingsLocked(h.now())
	ring := h.rings[scope]
	if ring == nil || len(ring.entries) == 0 {
		return Resume{ResetReason: "cursor_expired"}
	}
	idx := -1
	for i := range ring.entries {
		if ring.entries[i].Frame.ID == lastID {
			idx = i
			break
		}
	}
	if idx < 0 {
		// Distinguish an evicted cursor from a foreign/bogus one; both reset.
		firstInst, firstCounter, firstOK := parseFrameID(ring.entries[0].Frame.ID)
		_, lastCounter, lastOK := parseFrameID(ring.entries[len(ring.entries)-1].Frame.ID)
		if firstOK && firstInst == h.instance && lastOK && counter < firstCounter && counter < lastCounter {
			return Resume{ResetReason: "cursor_expired"}
		}
		return Resume{ResetReason: "invalid_cursor"}
	}
	replay := make([]Frame, 0, len(ring.entries)-idx-1)
	for _, e := range ring.entries[idx+1:] {
		replay = append(replay, e.Frame)
	}
	return Resume{Replay: replay}
}
