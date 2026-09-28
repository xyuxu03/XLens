package mem

import (
	"context"
	"sort"
	"time"

	"github.com/xyuxu/xlens/internal/core/audit"
)

var _ audit.Store = (*Store)(nil)

func (s *Store) RecordAudit(_ context.Context, e *audit.Entry) error {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	cp := *e
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audit = append(s.audit, &cp)
	return nil
}

func (s *Store) ListAudit(_ context.Context, q audit.Query) ([]*audit.Entry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*audit.Entry, 0, len(s.audit))
	for _, e := range s.audit {
		if !auditMatch(e, q) {
			continue
		}
		cp := *e
		out = append(out, &cp)
	}
	// Newest first, mirroring the SQL ORDER BY created_at DESC.
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if q.Limit > 0 {
		off := q.Offset
		if off < 0 {
			off = 0
		}
		if off >= len(out) {
			return []*audit.Entry{}, nil
		}
		end := off + q.Limit
		if end > len(out) {
			end = len(out)
		}
		out = out[off:end]
	}
	return out, nil
}

func (s *Store) CountAudit(_ context.Context, q audit.Query) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, e := range s.audit {
		if auditMatch(e, q) {
			n++
		}
	}
	return n, nil
}

func (s *Store) PruneAudit(_ context.Context, before time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.audit[:0]
	for _, e := range s.audit {
		if e.CreatedAt.Before(before) {
			continue
		}
		kept = append(kept, e)
	}
	n := int64(len(s.audit) - len(kept))
	s.audit = kept
	return n, nil
}

func auditMatch(e *audit.Entry, q audit.Query) bool {
	if q.Action != "" && e.Action != q.Action {
		return false
	}
	if q.Actor != "" && e.Actor != q.Actor {
		return false
	}
	if q.ObjectType != "" && e.ObjectType != q.ObjectType {
		return false
	}
	if q.ObjectID != "" && e.ObjectID != q.ObjectID {
		return false
	}
	if q.Since != nil && e.CreatedAt.Before(*q.Since) {
		return false
	}
	if q.Until != nil && e.CreatedAt.After(*q.Until) {
		return false
	}
	return true
}
