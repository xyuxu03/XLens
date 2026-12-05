package exec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/netx"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// maxPageFetchTargets bounds one page_fetch job. page_watch scans carry a
// single watch URL, but the pipeline is also a legal manual template — a big
// pasted batch must not turn one job into an unbounded fetch loop.
const maxPageFetchTargets = 200

// PageFetch builds an Executor for the page_fetch capability: the ORIGINAL
// target-set URLs are fetched through the job-scoped guarded client WITH the
// project auth material, then recorded into the page-watch history through the
// injected recorder (watch resolution by project+URL) and reduced to plain
// URL asset observations — the same merger path as every other finding, never
// a side channel into the asset store. Terminal capability — no stage output
// records.
//
// Error discipline: a watch layer failure (recorder error, body rejected)
// fails the job so the failure is visible in the scan — one path never
// silently succeeds while the other fails. The only soft case is a URL
// nobody watches (capability.ErrPageWatchNone): the URL observation is still
// written and the job succeeds with a warning, because removing the watch
// while its scan was queued is normal lifecycle, not a fetch failure.
func PageFetch(
	recorder capability.PageWatchRecorder,
	factory capability.SensitiveFetcherFactory,
	base capability.PageWatchFetchQuery,
) *Executor {
	e := &Executor{capability: "page_fetch"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		targets, err := decode[model.Target](records)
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
			u := strings.TrimSpace(t.Value)
			// Target-set records arrive mixed when the pipeline is run
			// manually; a page can only be an absolute http(s) URL.
			if t.Type != model.TargetURL {
				continue
			}
			if !watchableURL(u) {
				continue
			}
			if seen[u] || !g.hostAllowed(u) {
				continue
			}
			seen[u] = true
			// Count past the cap: dropped targets must be visible in
			// the scan log, never a silent coverage hole.
			eligible++
			if len(urls) >= maxPageFetchTargets {
				continue
			}
			urls = append(urls, u)
			if h := urlHost(u); h != "" {
				hosts = append(hosts, h)
			}
		}
		warnTruncated("page_fetch", job, len(urls), eligible)
		if len(urls) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "page_fetch", 0, emit)
		if err != nil {
			return err
		}
		// Job-scoped guarded client (scope + egress on every redirect hop)
		// chained to the job's upstream proxy, then the page fetcher bound
		// to it. The fetcher rejects non-text bodies, so a binary page fails
		// the job with an explicit error instead of pretending unchanged.
		client, err := netx.GuardedClient(jobClient(jp.Timeout), jp.ProxyURL, g.rules(jp.ProxyURL))
		if err != nil {
			return fmt.Errorf("page fetch guarded client: %w", err)
		}
		fetcher, err := factory.NewFetcher(client, base.MaxBodyBytes, false)
		if err != nil {
			return fmt.Errorf("page fetch fetcher: %w", err)
		}
		headers := authHeaders(jp) // watched pages sit behind logins too
		for _, u := range urls {
			if err := ctx.Err(); err != nil {
				return ctx.Err()
			}
			res, ferr := fetcher.Fetch(ctx, capability.SensitiveFetchRequest{
				URL:          u,
				Headers:      headers,
				MaxBodyBytes: base.MaxBodyBytes,
				AcceptPDF:    false,
			})
			if ferr != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				// A watched URL going dark IS the signal; failing the job
				// keeps it visible in the scan (and the watch last_error)
				// instead of silently recording nothing.
				return fmt.Errorf("page fetch %s: %w", u, ferr)
			}
			assetURL := res.FinalURL
			if assetURL == "" {
				assetURL = res.URL
			}
			if assetURL == "" {
				assetURL = u
			}
			record, rerr := recorder.RecordPageWatchFetch(ctx, capability.PageWatchFetch{
				ScanID:      job.ScanID,
				URL:         u,
				AssetURL:    assetURL,
				StatusCode:  res.StatusCode,
				ContentType: res.ContentType,
				Body:        res.Body,
				FetchedAt:   time.Now().UTC(),
			})
			if rerr != nil {
				if errors.Is(rerr, capability.ErrPageWatchNone) {
					// The watch was deleted while its scan sat in the
					// queue. The URL observation still lands through the
					// normal merger; the missing watch history is a
					// warning, not a fetch failure.
					slog.Warn("page fetch target has no watch", "scan", job.ScanID, "url", u)
					record = capability.PageWatchRecord{StatusCode: res.StatusCode}
				} else {
					// Recording is half of the job's contract; a failure
					// here must fail the job so neither half lands
					// silently (asset written, history lost).
					return fmt.Errorf("page fetch record %s: %w", u, rerr)
				}
			}
			if err := em(pageWatchResult(assetURL, u, res, record)); err != nil {
				return err
			}
		}
		return nil
	}
	return e
}

func pageWatchResult(assetURL, watchedURL string, res capability.SensitiveFetchResponse, record capability.PageWatchRecord) capability.PageWatchResult {
	out := capability.PageWatchResult{
		URL:         assetURL,
		WatchedURL:  watchedURL,
		WatchID:     record.WatchID,
		StatusCode:  record.StatusCode,
		ContentType: res.ContentType,
		BodyHash:    record.BodyHash,
		Length:      record.Length,
		Similarity:  record.Similarity,
		ChangeKind:  record.ChangeKind,
		Changed:     record.Changed,
		Recorded:    record.Recorded,
	}
	if out.StatusCode == 0 {
		out.StatusCode = res.StatusCode
	}
	if out.Length == 0 {
		out.Length = int64(len(res.Body))
	}
	if out.BodyHash == "" && len(res.Body) > 0 {
		out.BodyHash = bodyHash(res.Body)
	}
	return out
}

// watchableURL accepts absolute http(s) URLs only.
func watchableURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
