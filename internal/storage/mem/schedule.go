package mem

import (
	"context"
	"time"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

var _ model.ScheduleStore = (*Store)(nil)

func cloneSchedule(s *model.Schedule) *model.Schedule {
	out := *s
	out.Targets = append([]string(nil), s.Targets...)
	if s.RunAt != nil {
		t := *s.RunAt
		out.RunAt = &t
	}
	if s.LastRunAt != nil {
		t := *s.LastRunAt
		out.LastRunAt = &t
	}
	if s.NextRunAt != nil {
		t := *s.NextRunAt
		out.NextRunAt = &t
	}
	return &out
}

func (s *Store) CreateSchedule(_ context.Context, sc *model.Schedule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.schedules[sc.ID]; ok {
		return model.ErrConflict
	}
	max := 0
	for _, other := range s.schedules {
		if other.Seq > max {
			max = other.Seq
		}
	}
	sc.Seq = max + 1
	s.schedules[sc.ID] = cloneSchedule(sc)
	return nil
}

func (s *Store) GetSchedule(_ context.Context, id string) (*model.Schedule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sc, ok := s.schedules[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneSchedule(sc), nil
}

func (s *Store) GetScheduleBySeq(_ context.Context, seq int) (*model.Schedule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, sc := range s.schedules {
		if sc.Seq == seq {
			return cloneSchedule(sc), nil
		}
	}
	return nil, model.ErrNotFound
}

func (s *Store) ListSchedules(_ context.Context, projectID string) ([]*model.Schedule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.Schedule
	for _, sc := range s.schedules {
		if projectID != "" && sc.ProjectID != projectID {
			continue
		}
		out = append(out, cloneSchedule(sc))
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j-1].Seq > out[j].Seq; j-- {
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out, nil
}

func (s *Store) ListDueSchedules(_ context.Context, now time.Time) ([]*model.Schedule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.Schedule
	for _, sc := range s.schedules {
		if !sc.Enabled || sc.NextRunAt == nil || sc.NextRunAt.After(now) {
			continue
		}
		out = append(out, cloneSchedule(sc))
	}
	return out, nil
}

func (s *Store) UpdateSchedule(_ context.Context, sc *model.Schedule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.schedules[sc.ID]
	if !ok {
		return model.ErrNotFound
	}
	sc.Seq = old.Seq
	sc.LastRunAt = old.LastRunAt
	sc.LastScanID = old.LastScanID
	sc.RunCount = old.RunCount
	sc.LastError = old.LastError
	s.schedules[sc.ID] = cloneSchedule(sc)
	return nil
}

func (s *Store) RecordRun(_ context.Context, id string, lastRun time.Time, nextRun *time.Time, scanID, errMsg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.schedules[id]
	if !ok {
		return model.ErrNotFound
	}
	sc.LastRunAt = &lastRun
	sc.NextRunAt = nextRun
	sc.LastScanID = scanID
	sc.LastError = errMsg
	sc.RunCount++
	if sc.Kind == "once" {
		sc.Enabled = false
	}
	return nil
}

func (s *Store) SetScheduleEnabled(_ context.Context, id string, enabled bool, nextRun *time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.schedules[id]
	if !ok {
		return model.ErrNotFound
	}
	sc.Enabled = enabled
	sc.NextRunAt = nextRun
	return nil
}

func (s *Store) DeleteSchedule(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.schedules[id]; !ok {
		return model.ErrNotFound
	}
	delete(s.schedules, id)
	return nil
}
