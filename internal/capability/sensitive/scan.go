package sensitive

import (
	"context"
	"fmt"
	"strings"

	"github.com/xyuxu/xlens/internal/extract"
)

// Scan runs the engine over one body. It always returns a result; anything
// that prevented scanning is a SourceError, never a silent empty-clean scan.
// The raw match of each finding is reachable only through Finding.SecretValue.
//
// Concurrency: the engine is an immutable snapshot; Scan is safe to call
// from any number of goroutines and never mutates the input body.
func (e *Engine) Scan(ctx context.Context, body Body) ScanResult {
	var res ScanResult

	if len(body.Data) > e.limits.MaxBodyBytes {
		res.Errors = append(res.Errors, SourceError{
			Source: ErrSourceEngine,
			Err:    fmt.Sprintf("body is %d bytes, exceeds limit %d", len(body.Data), e.limits.MaxBodyBytes),
		})
		return res
	}
	if err := ctx.Err(); err != nil {
		res.Errors = append(res.Errors, SourceError{Source: ErrSourceEngine, Err: "context: " + err.Error()})
		return res
	}
	if e.isSkippableBlob(body) {
		res.Errors = append(res.Errors, SourceError{Source: ErrSourceEngine, Err: "skipped binary content type " + sniffContentType(body.Data)})
		return res
	}

	text := string(body.Data)
	if e.isPDF(body) {
		// A PDF that fails to parse is an explicit error — never an
		// empty-bodied "clean" scan (that would silently hide leaks).
		pdfText, notes, perr := extractPDFText(ctx, body.Data, e.limits)
		if perr != nil {
			res.Errors = append(res.Errors, SourceError{Source: ErrSourcePDF, Err: perr.Error()})
			return res
		}
		text = pdfText
		for _, n := range notes {
			res.Errors = append(res.Errors, SourceError{Source: ErrSourcePDF, Err: n})
		}
	}

	findings, values, errs := e.scanText(ctx, body.URL, text)
	res.Errors = append(res.Errors, errs...)
	if err := ctx.Err(); err != nil {
		// Canceled mid-scan: report what was collected plus the
		// cancellation so callers can tell partial results apart.
		res.Errors = append(res.Errors, SourceError{Source: ErrSourceEngine, Err: "context: " + err.Error()})
	}
	finalize(findings, values)
	res.Findings = findings
	return res
}

// scanText walks the text in bounded windows and collects the raw findings
// (safety fields are filled by finalize). The returned values slice carries
// every discovered secret once, for context masking.
//
// Window geometry: consecutive windows advance by ChunkBytes-ChunkOverlap,
// so the last ChunkOverlap bytes of window N are the first bytes of window
// N+1. Any token at most ChunkOverlap bytes long that crosses a boundary
// appears whole in at least one window, and the (rule, secret) dedup
// collapses the duplicates from the overlap region.
//
// The ceiling is explicit (no unbounded-token support): tokens longer than
// ChunkOverlap may straddle a boundary undetected, values longer than
// MaxMatchBytes are truncated on storage. validateLimits keeps
// ChunkOverlap >= MaxMatchBytes so everything the engine would keep is
// always detectable; DefaultLimits' 4096-byte overlap additionally covers
// JWT-sized (~700 byte and larger) tokens crossing a boundary.
func (e *Engine) scanText(ctx context.Context, fromURL, text string) (findings []Finding, values [][]byte, errs []SourceError) {
	if len(text) == 0 || len(e.rules) == 0 {
		return nil, nil, nil
	}
	chunk, step := e.limits.ChunkBytes, e.limits.ChunkBytes-e.limits.ChunkOverlap

	seen := map[string]bool{} // ruleID + "\x00" + raw value
	for start := 0; start < len(text); start += step {
		if err := ctx.Err(); err != nil {
			return findings, values, errs // Scan records the cancellation
		}
		end := start + chunk
		if end > len(text) {
			end = len(text)
		}
		window := text[start:end]

		for _, idx := range e.selectRules(window) {
			rule := e.rules[idx]
			for _, m := range rule.re.FindAllStringSubmatchIndex(window, -1) {
				value := rule.valueFrom(window, m)
				if value == "" {
					continue
				}
				if len(value) > e.limits.MaxMatchBytes {
					value = value[:e.limits.MaxMatchBytes]
				}
				key := rule.ID + "\x00" + value
				if seen[key] {
					continue
				}
				seen[key] = true
				confidence, _ := extract.ScoreSecret(rule.ID, value)
				findings = append(findings, Finding{
					RuleID:     rule.ID,
					RuleName:   rule.Name,
					Provider:   rule.source,
					Severity:   rule.Severity,
					Confidence: confidence,
					FromURL:    fromURL,
					Context:    e.snippet(window, m[0], m[1]),
					value:      value,
				})
				values = append(values, []byte(value))
				if len(findings) >= e.limits.MaxFindings {
					errs = append(errs, SourceError{
						Source: ErrSourceEngine,
						Err:    fmt.Sprintf("scan truncated: findings limit %d reached", e.limits.MaxFindings),
					})
					return findings, values, errs
				}
			}
		}
		if end == len(text) {
			break
		}
	}
	return findings, values, errs
}

// finalize fills the safety fields of every finding: the redacted display
// form, a context snippet with every discovered secret masked out of it (a
// snippet can legitimately contain a second secret that another rule found)
// and the stable evidence hash.
func finalize(findings []Finding, values [][]byte) {
	for i := range findings {
		f := &findings[i]
		f.Redacted = Redact(f.value)
		f.Context = maskSecrets(f.Context, values)
		f.EvidenceHash = EvidenceHash(f.RuleID, f.value)
	}
}

// snippet extracts a bounded, single-line context around [lo,hi) — the same
// ±40 byte window as the extract secret miner, additionally truncated to
// MaxContextBytes.
func (e *Engine) snippet(window string, lo, hi int) string {
	ctxLo := lo - 40
	if ctxLo < 0 {
		ctxLo = 0
	}
	ctxHi := hi + 40
	if ctxHi > len(window) {
		ctxHi = len(window)
	}
	out := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, window[ctxLo:ctxHi]))
	if len(out) > e.limits.MaxContextBytes {
		out = out[:e.limits.MaxContextBytes]
	}
	return out
}

// selectRules returns the rule indexes to run against one window:
//
//   - prefilter on (default): rules whose keywords hit the lowercased
//     window, plus every keyword-less rule — the explicit full-scan path;
//   - prefilter off: every rule, in engine order.
//
// The prefilter is a strict superset: keywords are lowercased literals and
// the window is lowercased before the automaton pass, so a rule can only run
// equal-or-more often with the prefilter than without it.
func (e *Engine) selectRules(window string) []int {
	if !e.prefilter || e.kwMatcher == nil {
		out := make([]int, len(e.rules))
		for i := range out {
			out[i] = i
		}
		return out
	}
	lower := strings.ToLower(window)
	hits := e.kwMatcher.MatchThreadSafe([]byte(lower))
	if len(hits) == 0 {
		return e.fullScan
	}
	chosen := make(map[int]struct{}, len(hits)+len(e.fullScan))
	for _, kwIdx := range hits {
		for _, ruleIdx := range e.kwIndex[e.dict[kwIdx]] {
			chosen[ruleIdx] = struct{}{}
		}
	}
	for _, ruleIdx := range e.fullScan {
		chosen[ruleIdx] = struct{}{}
	}
	out := make([]int, 0, len(chosen))
	for i := range e.rules {
		if _, ok := chosen[i]; ok {
			out = append(out, i)
		}
	}
	return out
}
