package interactsh

import (
	"context"
	"log/slog"
	"sync"
	"time"

	iclient "github.com/projectdiscovery/interactsh/pkg/client"
	"github.com/projectdiscovery/interactsh/pkg/server"

	"github.com/xyuxu/xlens/internal/capability"
)

type Config struct {
	ServerURL    string
	Token        string
	PollInterval time.Duration
}

type Adapter struct {
	cfg Config
	log *slog.Logger
}

func New(cfg Config, log *slog.Logger) *Adapter {
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 5 * time.Second
	}
	if log == nil {
		log = slog.Default()
	}
	return &Adapter{cfg: cfg, log: log}
}

func (a *Adapter) NewSession(ctx context.Context) (capability.OOBSession, error) {
	client, err := iclient.New(&iclient.Options{
		ServerURL:                a.cfg.ServerURL,
		Token:                    a.cfg.Token,
		DisableHTTPFallback:      true,
		CorrelationIdLength:      20,
		CorrelationIdNonceLength: 13,
		KeepAliveInterval:        30 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	s := &session{
		client: client,
		ch:     make(chan capability.OOBInteraction, 128),
		done:   make(chan struct{}),
	}
	if err := client.StartPolling(a.cfg.PollInterval, func(i *server.Interaction) {
		if i == nil {
			return
		}
		select {
		case s.ch <- toOOBInteraction(i):
		case <-s.done:
		}
	}); err != nil {
		_ = client.Close()
		return nil, err
	}
	return s, nil
}

type session struct {
	client *iclient.Client
	ch     chan capability.OOBInteraction
	done   chan struct{}
	once   sync.Once
}

func (s *session) URL() string {
	return s.client.URL()
}

func (s *session) Interactions() <-chan capability.OOBInteraction {
	return s.ch
}

func (s *session) Close() error {
	var err error
	s.once.Do(func() {
		close(s.done)
		err = s.client.StopPolling()
		if cerr := s.client.Close(); err == nil {
			err = cerr
		}
	})
	return err
}

func toOOBInteraction(i *server.Interaction) capability.OOBInteraction {
	return capability.OOBInteraction{
		Protocol:      i.Protocol,
		UniqueID:      i.UniqueID,
		FullID:        i.FullId,
		QType:         i.QType,
		RawRequest:    i.RawRequest,
		RawResponse:   i.RawResponse,
		SMTPFrom:      i.SMTPFrom,
		RemoteAddress: i.RemoteAddress,
		Timestamp:     i.Timestamp,
	}
}
