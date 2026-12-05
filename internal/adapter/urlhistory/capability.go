package urlhistory

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/xyuxu/xlens/internal/capability"
)

// QueryFetcher adapts the urlhistory core to the capability contract. The
// executor builds ONE job-scoped public-intel *http.Client per job (public
// archive APIs are public internet: public-only egress, never project
// scope) and hands it to every Fetch call; the base Config carries the
// sources and budgets.
type QueryFetcher struct {
	base Config
	log  *slog.Logger
}

// NewQueryFetcher stores the base configuration. base.Client is ignored:
// Fetch always uses the per-call (job-scoped) client.
func NewQueryFetcher(base Config) *QueryFetcher {
	log := base.Log
	if log == nil {
		log = slog.Default()
	}
	return &QueryFetcher{base: base, log: log}
}

// Fetch collects historical URLs for one domain. Per-source failures are
// logged (visible) and never abort the other sources — the aggregator
// already isolates them. When EVERY configured source failed, Fetch returns
// an explicit aggregated error so callers can tell "archives unreachable"
// apart from "archive has no data"; a silent empty result would hide an
// outage. The caller decides the failure policy (the fixed archive stage is
// optional + continue-on-failure, so the scan proceeds either way).
func (q *QueryFetcher) Fetch(ctx context.Context, fq capability.URLHistoryQuery, emit func(capability.URLHistoryRecord) error) error {
	if fq.Client == nil {
		return errors.New("urlhistory: query client is required (job-scoped public-intel client)")
	}
	cfg := q.base
	cfg.Client = fq.Client
	if fq.MaxBodyBytes > 0 {
		cfg.MaxBodyBytes = fq.MaxBodyBytes
	}
	cfg.PageDelay = fq.PageDelay
	if cfg.Log == nil {
		cfg.Log = q.log
	}
	f, err := New(cfg)
	if err != nil {
		return err
	}
	res, err := f.Fetch(ctx, Query{
		Domain:            fq.Domain,
		IncludeSubdomains: fq.IncludeSubdomains,
		LimitPerSource:    fq.LimitPerSource,
		TotalLimit:        fq.TotalLimit,
		MaxPages:          fq.MaxPages,
	})
	if err != nil {
		return err
	}
	for _, e := range res.Errors {
		q.log.Warn("urlhistory: archive source failed", "source", e.Source, "err", e.Err)
	}
	if len(res.Errors) > 0 && len(res.Errors) >= len(cfg.Sources) {
		// Every configured source failed: surface an aggregated error
		// instead of a silent empty result.
		msgs := make([]string, 0, len(res.Errors))
		for _, e := range res.Errors {
			msgs = append(msgs, e.Source+": "+e.Err)
		}
		return fmt.Errorf("urlhistory: all %d archive source(s) failed for %s: %s",
			len(res.Errors), fq.Domain, strings.Join(msgs, "; "))
	}
	for _, rec := range res.Records {
		if err := emit(capability.URLHistoryRecord{
			Original:   rec.Original,
			Normalized: rec.Normalized,
			Host:       rec.Host,
			Source:     rec.Source,
			Timestamp:  rec.Timestamp,
			Status:     rec.Status,
			MimeType:   rec.MimeType,
		}); err != nil {
			return err
		}
	}
	return nil
}
