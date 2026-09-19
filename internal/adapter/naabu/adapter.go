package naabu

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/projectdiscovery/goflags"
	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/levels"
	nresult "github.com/projectdiscovery/naabu/v2/pkg/result"
	nrunner "github.com/projectdiscovery/naabu/v2/pkg/runner"

	"github.com/xyuxu/xlens/internal/capability"
)

type Config struct {
	Rate     int
	Retries  int
	Timeout  time.Duration
	ScanType string
}

type Adapter struct {
	cfg Config
	log *slog.Logger
}

var silenceOnce sync.Once

func New(cfg Config, log *slog.Logger) *Adapter {
	if cfg.Rate <= 0 {
		cfg.Rate = 1000
	}
	if cfg.Retries <= 0 {
		cfg.Retries = 2
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Minute
	}
	if cfg.ScanType == "" {
		cfg.ScanType = nrunner.ConnectScan
	}
	if log == nil {
		log = slog.Default()
	}
	silenceOnce.Do(func() {
		gologger.DefaultLogger.SetMaxLevel(levels.LevelError)
	})
	return &Adapter{cfg: cfg, log: log}
}

func (a *Adapter) Scan(ctx context.Context, q capability.PortScanQuery, emit func(capability.PortResult) error) error {
	scanType := q.Mode
	if scanType == "" {
		scanType = a.cfg.ScanType
	}
	ports := q.Ports
	if ports == "" && q.TopPorts == "" {
		ports = "80,443"
	}
	opts := &nrunner.Options{
		Host:          goflags.StringSlice(q.Targets),
		Ports:         ports,
		TopPorts:      q.TopPorts,
		ScanType:      scanType,
		Rate:          a.cfg.Rate,
		Retries:       a.cfg.Retries,
		Timeout:       a.cfg.Timeout,
		DisableStdout: true,
		Interface:     "",
	}
	if q.Rate > 0 {
		opts.Rate = q.Rate
	}
	if q.Timeout > 0 {
		opts.Timeout = q.Timeout
	}

	var emitMu sync.Mutex
	var emitErr error
	opts.OnResult = func(hr *nresult.HostResult) {
		if hr == nil {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		if emitErr != nil {
			return
		}
		for _, p := range hr.Ports {
			if p == nil {
				continue
			}
			r := capability.PortResult{
				IP:    hr.IP,
				Port:  p.Port,
				Proto: p.Protocol.String(),
				TLS:   p.TLS, //nolint:staticcheck // deprecated upstream field, passthrough only
			}
			if err := emit(r); err != nil {
				emitErr = err
				return
			}
		}
	}

	r, err := nrunner.NewRunner(opts)
	if err != nil {
		return fmt.Errorf("create naabu runner: %w", err)
	}
	defer func() { _ = r.Close() }()

	done := make(chan error, 1)
	go func() {
		done <- r.RunEnumeration(ctx)
	}()
	select {
	case err := <-done:
		if err != nil && ctx.Err() == nil {
			return fmt.Errorf("naabu scan: %w", err)
		}
	case <-ctx.Done():
		_ = r.Close()
		<-done //nolint:staticcheck // deprecated TLS flag passthrough
		return ctx.Err()
	}
	emitMu.Lock()
	defer emitMu.Unlock()
	return emitErr
}
