package mem

import (
	"context"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

var _ model.NotifyStore = (*Store)(nil)

func cloneChannel(c *model.NotificationChannel) *model.NotificationChannel {
	out := *c
	out.Config = cloneAttrs(c.Config)
	out.Events = append([]string(nil), c.Events...)
	return &out
}

func (s *Store) CreateChannel(_ context.Context, c *model.NotificationChannel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.channels[c.ID]; ok {
		return model.ErrConflict
	}
	max := 0
	for _, other := range s.channels {
		if other.Seq > max {
			max = other.Seq
		}
	}
	c.Seq = max + 1
	s.channels[c.ID] = cloneChannel(c)
	return nil
}

func (s *Store) GetChannel(_ context.Context, id string) (*model.NotificationChannel, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.channels[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneChannel(c), nil
}

func (s *Store) GetChannelBySeq(_ context.Context, seq int) (*model.NotificationChannel, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.channels {
		if c.Seq == seq {
			return cloneChannel(c), nil
		}
	}
	return nil, model.ErrNotFound
}

func (s *Store) ListChannels(_ context.Context, projectID string) ([]*model.NotificationChannel, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.NotificationChannel
	for _, c := range s.channels {
		if projectID != "" && c.ProjectID != "" && c.ProjectID != projectID {
			continue
		}
		out = append(out, cloneChannel(c))
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j-1].Seq > out[j].Seq; j-- {
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out, nil
}

func (s *Store) ListEnabledChannels(_ context.Context) ([]*model.NotificationChannel, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.NotificationChannel
	for _, c := range s.channels {
		if c.Enabled {
			out = append(out, cloneChannel(c))
		}
	}
	return out, nil
}

func (s *Store) UpdateChannel(_ context.Context, c *model.NotificationChannel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.channels[c.ID]
	if !ok {
		return model.ErrNotFound
	}
	c.Seq = old.Seq
	s.channels[c.ID] = cloneChannel(c)
	return nil
}

func (s *Store) DeleteChannel(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.channels[id]; !ok {
		return model.ErrNotFound
	}
	delete(s.channels, id)
	return nil
}

func (s *Store) DetachChannelProject(_ context.Context, projectID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ch := range s.channels {
		if ch.ProjectID == projectID {
			ch.ProjectID = ""
		}
	}
	return nil
}

func (s *Store) GetNotifyCursor(context.Context) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.notifyCursor, nil
}

func (s *Store) SetNotifyCursor(_ context.Context, seq int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notifyCursor = seq
	return nil
}
