package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/capability"
)

type OOBSessionInfo struct {
	ID        string    `json:"session_id"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type oobEntry struct {
	info      capability.OOBSession
	expireAt  time.Time
	createdAt time.Time
}

func (s *Service) SetOOB(d capability.OOBDetector, sessionTTL time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.oob = d
	s.oobSessions = map[string]*oobEntry{}
	s.oobTTLConf = sessionTTL
}

func (s *Service) OOBEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.oob != nil
}

func (s *Service) oobTTL() time.Duration {
	if s.oobTTLConf > 0 {
		return s.oobTTLConf
	}
	return time.Hour
}

func (s *Service) CreateOOBSession(ctx context.Context) (*OOBSessionInfo, error) {
	s.mu.Lock()
	detector := s.oob
	s.mu.Unlock()
	if detector == nil {
		return nil, fmt.Errorf("%w: oob not configured (oob.server_url 为空时组件不启用)", ErrUnavailable)
	}
	sess, err := detector.NewSession(ctx)
	if err != nil {
		return nil, err
	}
	id := uuid.NewString()
	now := time.Now()
	s.mu.Lock()
	if s.oobSessions == nil {
		s.oobSessions = map[string]*oobEntry{}
	}
	s.gcOOBLocked()
	s.oobSessions[id] = &oobEntry{info: sess, createdAt: now, expireAt: now.Add(s.oobTTL())}
	s.mu.Unlock()
	return &OOBSessionInfo{ID: id, URL: sess.URL(), CreatedAt: now, ExpiresAt: now.Add(s.oobTTL())}, nil
}

func (s *Service) GetOOBSession(ctx context.Context, id string) (*OOBSessionInfo, []capability.OOBInteraction, error) {
	s.mu.Lock()
	s.gcOOBLocked()
	entry, ok := s.oobSessions[id]
	s.mu.Unlock()
	if !ok {
		return nil, nil, fmt.Errorf("%w: oob session not found or expired", ErrNotFound)
	}
	interactions := drainInteractions(entry.info.Interactions())
	return &OOBSessionInfo{
		ID: id, URL: entry.info.URL(), CreatedAt: entry.createdAt, ExpiresAt: entry.expireAt,
	}, interactions, nil
}

func (s *Service) CloseOOBSession(ctx context.Context, id string) error {
	s.mu.Lock()
	entry, ok := s.oobSessions[id]
	if ok {
		delete(s.oobSessions, id)
	}
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("%w: oob session not found", ErrNotFound)
	}
	return entry.info.Close()
}

func (s *Service) gcOOBLocked() {
	now := time.Now()
	for id, entry := range s.oobSessions {
		if now.After(entry.expireAt) {
			go func(e capability.OOBSession) {
				_ = e.Close()
			}(entry.info)
			delete(s.oobSessions, id)
		}
	}
}

func drainInteractions(ch <-chan capability.OOBInteraction) []capability.OOBInteraction {
	var out []capability.OOBInteraction
	for {
		select {
		case i, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, i)
		default:
			return out
		}
	}
}
