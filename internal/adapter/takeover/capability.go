package takeover

import (
	"context"
	"errors"

	"github.com/xyuxu/xlens/internal/capability"
)

// QueryDetector adapts the takeover core to the capability contract. The
// executor builds ONE job-scoped guarded *http.Client per job and hands it
// to every Detect call; the base Config carries everything else (rules,
// headers, hook). The client is mandatory — a nil query client is a hard
// error so no unguarded dial can ever happen by accident.
type QueryDetector struct {
	base Config
}

// NewQueryDetector stores the base configuration. base.Client is ignored:
// Detect always uses the per-call (job-scoped) client.
func NewQueryDetector(base Config) *QueryDetector {
	return &QueryDetector{base: base}
}

// Detect runs one takeover check through the job-scoped client.
func (q *QueryDetector) Detect(ctx context.Context, tq capability.TakeoverQuery) (capability.TakeoverResult, error) {
	if tq.Client == nil {
		return capability.TakeoverResult{}, errors.New("takeover: query client is required (job-scoped guarded client)")
	}
	cfg := q.base
	cfg.Client = tq.Client
	if tq.RequestTimeout > 0 {
		cfg.RequestTimeout = tq.RequestTimeout
	}
	if tq.MaxBodyBytes > 0 {
		cfg.MaxBodyBytes = tq.MaxBodyBytes
	}
	cfg.WildcardHook = capabilityWildcardHook(tq.WildcardHook)
	d, err := New(cfg)
	if err != nil {
		return capability.TakeoverResult{}, err
	}
	in := Input{
		Domain:   tq.Domain,
		CNAME:    tq.CNAME,
		Wildcard: wildcardFromCapability(tq.Wildcard),
	}
	res, err := d.Detect(ctx, in)
	if err != nil {
		return capability.TakeoverResult{}, err
	}
	out := capability.TakeoverResult{
		Status:        string(res.Status),
		Reason:        res.Reason,
		WildcardState: string(res.WildcardState),
	}
	if res.Err != nil {
		out.Err = res.Err.Error()
	}
	if res.Finding != nil {
		out.Finding = &capability.TakeoverFinding{
			Domain:      res.Finding.Domain,
			CNAME:       res.Finding.CNAME,
			Provider:    res.Finding.Provider,
			Rule:        res.Finding.Rule,
			Severity:    string(res.Finding.Severity),
			Confidence:  string(res.Finding.Confidence),
			Evidence:    res.Finding.Evidence,
			MatchedURL:  res.Finding.MatchedURL,
			StatusCode:  res.Finding.StatusCode,
			ContentType: res.Finding.ContentType,
		}
	}
	return out, nil
}

func wildcardFromCapability(v *capability.WildcardVerdict) *WildcardResult {
	if v == nil {
		return nil
	}
	return &WildcardResult{Wildcard: v.Wildcard, Reason: v.Reason}
}

func capabilityWildcardHook(h capability.WildcardHook) WildcardHook {
	if h == nil {
		return nil
	}
	return func(ctx context.Context, domain string) (WildcardResult, error) {
		v, err := h(ctx, domain)
		return WildcardResult{Wildcard: v.Wildcard, Reason: v.Reason}, err
	}
}
