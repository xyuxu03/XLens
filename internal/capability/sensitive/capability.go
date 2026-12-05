package sensitive

import (
	"context"

	"github.com/xyuxu/xlens/internal/capability"
)

// CapabilityEngine adapts the immutable Engine to the capability seam. The
// raw match travels through SecretValue for the trusted storage path only —
// the capability struct mirrors the engine Finding's safety design (JSON
// marshaling of a SensitiveFinding can never leak the raw value because the
// value is an explicit field this adapter fills deliberately, while logs use
// Redacted/Context which are masked at the engine).
type CapabilityEngine struct {
	engine *Engine
}

// AsCapabilityEngine exposes one compiled snapshot through the capability
// contract. The engine stays immutable and shareable.
func AsCapabilityEngine(e *Engine) *CapabilityEngine {
	return &CapabilityEngine{engine: e}
}

func (c *CapabilityEngine) ScanSensitive(ctx context.Context, body capability.SensitiveBody) capability.SensitiveScanResult {
	res := c.engine.Scan(ctx, Body{
		URL:         body.URL,
		ContentType: body.ContentType,
		Data:        body.Data,
	})
	out := capability.SensitiveScanResult{
		Findings: make([]capability.SensitiveFinding, 0, len(res.Findings)),
		Errors:   make([]capability.SensitiveSourceError, 0, len(res.Errors)),
	}
	for _, f := range res.Findings {
		out.Findings = append(out.Findings, capability.SensitiveFinding{
			RuleID:       f.RuleID,
			RuleName:     f.RuleName,
			Provider:     f.Provider,
			Severity:     f.Severity,
			Confidence:   f.Confidence,
			FromURL:      f.FromURL,
			Redacted:     f.Redacted,
			Context:      f.Context,
			EvidenceHash: f.EvidenceHash,
			SecretValue:  f.SecretValue(), // trusted internal path only
		})
	}
	for _, e := range res.Errors {
		out.Errors = append(out.Errors, capability.SensitiveSourceError{Source: e.Source, Err: e.Err})
	}
	return out
}
