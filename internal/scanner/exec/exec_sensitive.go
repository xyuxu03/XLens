package exec

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/netx"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// maxSensitiveTargets bounds one sensitive_scan job: the job input is a
// deduped batch, but a runaway crawl batch must never turn into an
// unbounded fetch loop.
const maxSensitiveTargets = 500

// SensitiveScan builds an Executor for the sensitive_scan capability: LIVE
// URLs (probe survivors / crawl records) are fetched through the job-scoped
// guarded client WITH the project auth material, and the page/PDF bodies
// are mined by the per-project detection snapshot. Terminal capability —
// findings reduce straight to secret assets with body evidence in the
// shared content blob.
//
// Engine snapshot: the provider is resolved ONCE per job — rule changes
// take effect on the NEXT job, never mid-job.
//
// Auth: unlike takeover, sensitive detection runs WITH the project's
// Cookie/Authorization headers (session-protected pages are where secrets
// live). Headers never reach the persisted attrs — findings carry masked
// context only.
func SensitiveScan(
	provider capability.SensitiveEngineProvider,
	factory capability.SensitiveFetcherFactory,
	base capability.SensitiveQuery,
) *Executor {
	e := &Executor{capability: "sensitive_scan"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		targets, err := decode[model.ProbeTarget](records)
		if err != nil {
			return err
		}
		jp, err := policyOf(job)
		if err != nil {
			return err
		}
		g := guardOf(jp.Enforcement)
		var (
			urls  []string
			hosts []string
		)
		seen := make(map[string]bool, len(targets))
		eligible := 0
		for _, t := range targets {
			u := strings.TrimSpace(t.URL)
			if u == "" || seen[u] || !g.hostAllowed(u) {
				continue
			}
			seen[u] = true
			// Keep counting past the cap: the dropped amount must be
			// visible in the scan log, never a silent coverage hole.
			eligible++
			if len(urls) >= maxSensitiveTargets {
				continue
			}
			urls = append(urls, u)
			if h := urlHost(u); h != "" {
				hosts = append(hosts, h)
			}
		}
		warnTruncated("sensitive_scan", job, len(urls), eligible)
		if len(urls) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		// One immutable snapshot per job: rule edits apply to the next job.
		engine, err := provider.EngineForScan(ctx, job.ScanID)
		if err != nil {
			return fmt.Errorf("sensitive engine snapshot: %w", err)
		}
		em, err := e.sink(ctx, job, "sensitive_scan", 0, emit)
		if err != nil {
			return err
		}
		// Job-scoped guarded client (scope + egress on every hop) chained
		// to the job's upstream proxy, then the page fetcher bound to it.
		client, err := netx.GuardedClient(jobClient(jp.Timeout), jp.ProxyURL, g.rules(jp.ProxyURL))
		if err != nil {
			return fmt.Errorf("sensitive guarded client: %w", err)
		}
		fetcher, err := factory.NewFetcher(client, base.MaxBodyBytes, base.AcceptPDF)
		if err != nil {
			return fmt.Errorf("sensitive fetcher: %w", err)
		}
		headers := authHeaders(jp) // sensitive content sits behind logins
		for _, u := range urls {
			if err := ctx.Err(); err != nil {
				return ctx.Err()
			}
			res, ferr := fetcher.Fetch(ctx, capability.SensitiveFetchRequest{
				URL:          u,
				Headers:      headers,
				MaxBodyBytes: base.MaxBodyBytes,
				AcceptPDF:    base.AcceptPDF,
			})
			if ferr != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				// One unreachable page must not abort the batch; the
				// failure stays visible in the scan log.
				slog.Warn("sensitive fetch failed", "url", u, "err", ferr)
				continue
			}
			scanURL := res.FinalURL
			if scanURL == "" {
				scanURL = res.URL
			}
			if scanURL == "" {
				scanURL = u
			}
			result := engine.ScanSensitive(ctx, capability.SensitiveBody{
				URL:         scanURL,
				ContentType: res.ContentType,
				Data:        res.Body,
			})
			if len(result.Findings) == 0 && len(result.Errors) == 0 {
				continue
			}
			for _, e := range result.Errors {
				slog.Warn("sensitive engine note", "url", scanURL, "source", e.Source, "err", e.Err)
			}
			// The body evidence is shared by every finding of this page:
			// one content-addressed blob, referenced by attrs.body_hash.
			var content *capability.ContentEvidence
			if len(res.Body) > 0 {
				content = &capability.ContentEvidence{
					Hash:        bodyHash(res.Body),
					ContentType: res.ContentType,
					Body:        res.Body,
				}
			}
			// bodyRef identifies the shared page body for EVERY finding —
			// including the ones emitted after Content was handed off.
			bodyRef := contentHashOf(content)
			for _, f := range result.Findings {
				if strings.TrimSpace(f.SecretValue) == "" {
					continue
				}
				sr := capability.SecretResult{
					Kind:    f.RuleID,
					Value:   f.SecretValue, // trusted internal raw secret
					From:    scanURL,
					Context: f.Context,
					// Risk carries the rule severity tier (the secret
					// ladder's existing annotation slot); Severity keeps
					// the original tier too.
					Risk:           f.Severity,
					Confidence:     f.Confidence,
					Source:         "sensitive_scan",
					RuleID:         f.RuleID,
					Severity:       f.Severity,
					EvidenceHash:   f.EvidenceHash,
					BodyHash:       bodyRef,
					DetectorSource: f.Provider,
					Content:        content,
				}
				// One evidence body per page, content-addressed: only the
				// FIRST finding of the page carries Content; every
				// further finding references the same body via BodyHash.
				// The reducer puts the hash into attrs.body_hash either
				// way and the content store is keyed by that hash, so
				// the persisted state is identical while the emit stream
				// (and every buffered window) carries the body once
				// instead of N times.
				content = nil
				if err := em(sr); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return e
}

// SensitiveQuery builds the sensitive_scan capability query. Rules are NOT
// a query field (per-project snapshot via the provider); budgets use the
// adapter defaults unless the wiring overrides them.
func SensitiveQuery(e policy.ExecutionPolicy, base capability.SensitiveQuery) capability.SensitiveQuery {
	return base
}

// bodyHash returns the shared content address for an evidence body.
func bodyHash(body []byte) string { return asset.ContentHash(body) }

func contentHashOf(c *capability.ContentEvidence) string {
	if c == nil {
		return ""
	}
	return c.Hash
}
