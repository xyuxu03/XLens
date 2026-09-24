package service

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/capability"
)

// OOBService manages out-of-band interaction sessions (interactsh) for
// agents: new sessions return a callback URL; interactions are buffered so
// agents can poll them later (oob_new_session / oob_get_interactions).
type OOBService struct {
	detector capability.OOBDetector
	log      *slog.Logger
	mu       sync.Mutex
	sessions map[string]*oobSession
}

type oobSession struct {
	id        string
	url       string
	sess      capability.OOBSession
	events    []capability.OOBInteraction
	done      chan struct{}
	createdAt time.Time
}

// NewOOBService builds an OOB session manager. A nil detector disables OOB.
func NewOOBService(d capability.OOBDetector, log *slog.Logger) *OOBService {
	if log == nil {
		log = slog.Default()
	}
	return &OOBService{detector: d, log: log, sessions: map[string]*oobSession{}}
}

// Enabled reports whether the OOB component is configured.
func (s *OOBService) Enabled() bool { return s != nil && s.detector != nil }

// NewSession starts an OOB session and returns its ID and callback URL.
func (s *OOBService) NewSession(ctx context.Context) (string, string, error) {
	if !s.Enabled() {
		return "", "", errValidation("oob is not enabled (configure oob.enabled)")
	}
	sess, err := s.detector.NewSession(ctx)
	if err != nil {
		return "", "", fmt.Errorf("start oob session: %w", err)
	}
	id := "oob_" + uuid.NewString()
	entry := &oobSession{id: id, url: sess.URL(), sess: sess, done: make(chan struct{}), createdAt: time.Now()}
	s.mu.Lock()
	s.sessions[id] = entry
	s.mu.Unlock()
	// Buffer interactions so late polls still see them.
	go func() {
		defer func() {
			if r := recover(); r != nil {
				s.log.Error("oob buffer panic", "session", id, "panic", r)
			}
		}()
		for {
			select {
			case ev, ok := <-sess.Interactions():
				if !ok {
					return
				}
				s.mu.Lock()
				entry.events = append(entry.events, ev)
				s.mu.Unlock()
			case <-entry.done:
				return
			}
		}
	}()
	return id, entry.url, nil
}

// Interactions returns the buffered interactions of a session.
func (s *OOBService) Interactions(id string) ([]capability.OOBInteraction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return nil, errValidation("unknown oob session")
	}
	out := make([]capability.OOBInteraction, len(sess.events))
	copy(out, sess.events)
	return out, nil
}

// Close stops all sessions (shutdown path).
func (s *OOBService) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, sess := range s.sessions {
		close(sess.done)
		if err := sess.sess.Close(); err != nil {
			s.log.Debug("close oob session", "id", id, "err", err)
		}
		delete(s.sessions, id)
	}
}

// Trim stops sessions idle for longer than ttl (retention). A session with no
// interactions is aged from its creation time so empty sessions are reclaimed
// too (audit P2-5).
func (s *OOBService) Trim(ttl time.Duration) {
	if ttl <= 0 {
		ttl = time.Hour
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, sess := range s.sessions {
		last := sess.createdAt
		if len(sess.events) > 0 {
			if ts := sess.events[len(sess.events)-1].Timestamp; !ts.IsZero() {
				last = ts
			}
		}
		if time.Since(last) < ttl {
			continue
		}
		close(sess.done)
		_ = sess.sess.Close()
		delete(s.sessions, id)
	}
}
