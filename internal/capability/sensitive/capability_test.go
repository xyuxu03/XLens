package sensitive

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

// customRuleEngine builds an engine with one custom rule (the provider seam
// is exercised end to end with user rules).
func customRuleEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := NewEngine(Config{CustomRules: []RuleSpec{{
		ID: "corp-internal-token", Name: "Corp internal token",
		Pattern:  `corp_[a-z0-9]{16}`,
		Keywords: []string{"corp_"},
		Severity: "high", ValueGroup: 0,
	}}})
	require.NoError(t, err)
	return e
}

// TestCapabilityEngineMapsFindings pins the seam: the raw match rides
// SecretValue for the trusted storage path, Redacted/Context stay masked,
// and the provider/evidence fields survive.
func TestCapabilityEngineMapsFindings(t *testing.T) {
	eng := AsCapabilityEngine(customRuleEngine(t))
	body := "token corp_abcdefghijklmnop in config"
	res := eng.ScanSensitive(context.Background(), capability.SensitiveBody{
		URL: "https://app.example.com/config.js", ContentType: "text/javascript", Data: []byte(body),
	})
	require.Empty(t, res.Errors)
	require.Len(t, res.Findings, 1)
	f := res.Findings[0]
	require.Equal(t, "corp-internal-token", f.RuleID)
	require.Equal(t, "custom", f.Provider)
	require.Equal(t, "high", f.Severity)
	require.Equal(t, "corp_abcdefghijklmnop", f.SecretValue, "raw match for the trusted storage path")
	require.NotEqual(t, f.SecretValue, f.Redacted, "display form must be masked")
	require.NotContains(t, f.Context, "corp_abcdefghijklmnop", "context must be masked")
	require.NotEmpty(t, f.EvidenceHash)
	require.Equal(t, "https://app.example.com/config.js", f.FromURL)
}

// TestCapabilityEnginePDFBytesStayBytes pins the binary-safe boundary: a
// PDF body is scanned through the extraction path with NO string round-trip
// in the adapter — the raw bytes are handed to the engine as-is.
func TestCapabilityEnginePDFBytesStayBytes(t *testing.T) {
	eng := AsCapabilityEngine(customRuleEngine(t))
	// Minimal %PDF-1.4 header so the engine takes the PDF path; the
	// extraction fails on garbage content and must surface a PDF source
	// error instead of silently reporting a clean scan.
	res := eng.ScanSensitive(context.Background(), capability.SensitiveBody{
		URL: "https://app.example.com/doc.pdf", ContentType: "application/pdf",
		Data: []byte("%PDF-1.4\nnot-a-real-pdf-body"),
	})
	require.NotEmpty(t, res.Errors, "PDF parse failure must be an explicit error")
	var sawPDF bool
	for _, e := range res.Errors {
		if e.Source == ErrSourcePDF {
			sawPDF = true
		}
	}
	require.True(t, sawPDF)
	require.Empty(t, res.Findings)
}

// TestCapabilityEngineSkipsBinary keeps media out of the detection path.
func TestCapabilityEngineSkipsBinary(t *testing.T) {
	eng := AsCapabilityEngine(customRuleEngine(t))
	res := eng.ScanSensitive(context.Background(), capability.SensitiveBody{
		URL: "https://app.example.com/logo.png", ContentType: "image/png",
		Data: []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01},
	})
	require.NotEmpty(t, res.Errors, "binary blob is an explicit skip, not a clean scan")
	require.Empty(t, res.Findings)
}
