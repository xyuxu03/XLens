package sensitive

import (
	"context"
	"strings"
	"testing"
)

// makeTestPDF assembles a minimal, spec-valid single-page PDF whose content
// stream draws the given text, with correct xref offsets — entirely
// deterministic and in-memory (the suite never touches real files).
func makeTestPDF(text string) []byte {
	escaped := strings.Map(func(r rune) rune {
		if r == '(' || r == ')' || r == '\\' {
			return -1
		}
		return r
	}, text)
	var objs []string
	objs = append(objs,
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
	)
	content := "BT /F1 12 Tf 72 720 Td (" + escaped + ") Tj ET"
	objs = append(objs, "<< /Length "+itoa(len(content))+" >>\nstream\n"+content+"\nendstream")
	objs = append(objs, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")

	var buf strings.Builder
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = bufLen(&buf)
		buf.WriteString(itoa(i+1) + " 0 obj\n" + o + "\nendobj\n")
	}
	xrefAt := bufLen(&buf)
	buf.WriteString("xref\n0 " + itoa(len(objs)+1) + "\n")
	buf.WriteString("0000000000 65535 f \n")
	for _, off := range offsets {
		buf.WriteString(pad10(off) + " 00000 n \n")
	}
	buf.WriteString("trailer\n<< /Size " + itoa(len(objs)+1) + " /Root 1 0 R >>\nstartxref\n" + itoa(xrefAt) + "\n%%EOF\n")
	return []byte(buf.String())
}

func bufLen(b *strings.Builder) int { return b.Len() }
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var out []byte
	for n > 0 {
		out = append([]byte{byte('0' + n%10)}, out...)
		n /= 10
	}
	return string(out)
}
func pad10(n int) string {
	s := itoa(n)
	for len(s) < 10 {
		s = "0" + s
	}
	return s
}

func TestPDFScannedLikeText(t *testing.T) {
	e := mustEngine(t, Config{})
	pdfBody := makeTestPDF(`AWS key AKIAIOSFODNN7EXAMPLE inside a document`)
	res := e.Scan(context.Background(), Body{
		URL:         "https://x.example.com/report.pdf",
		Data:        pdfBody,
		ContentType: "application/pdf",
	})
	if res.HasErrors() {
		t.Fatalf("pdf scan errors: %+v", res.Errors)
	}
	var aws *Finding
	for i := range res.Findings {
		if res.Findings[i].RuleID == "aws-access-key-id" {
			aws = &res.Findings[i]
		}
	}
	if aws == nil {
		t.Fatalf("pdf text not scanned; findings=%v errors=%v", ruleIDs(res.Findings), res.Errors)
	}
	if aws.SecretValue() != "AKIAIOSFODNN7EXAMPLE" {
		t.Errorf("pdf-extracted secret mismatch: %q", aws.SecretValue())
	}
}

func TestPDFDetectionSignals(t *testing.T) {
	e := mustEngine(t, Config{})
	pdfBody := makeTestPDF("plain page, no secrets")

	// Declared content type only (URL says html, no magic yet — still PDF
	// content: header claims win first).
	if !e.isPDF(Body{ContentType: "application/pdf", Data: pdfBody}) {
		t.Error("declared content-type not honored")
	}
	// Extension only.
	if !e.isPDF(Body{URL: "https://x.example.com/files/report.PDF", Data: pdfBody, ContentType: "application/octet-stream"}) {
		t.Error(".pdf extension not honored (case-insensitive)")
	}
	// Magic only.
	if !e.isPDF(Body{URL: "https://x.example.com/download?id=1", Data: pdfBody, ContentType: ""}) {
		t.Error("%PDF- magic sniff not honored")
	}
	// None of the three: a plain JS body is not a PDF.
	if e.isPDF(Body{URL: "https://x.example.com/app.js", Data: []byte("var x=1"), ContentType: "application/javascript"}) {
		t.Error("plain JS misclassified as PDF")
	}
}

func TestPDFParseFailureIsExplicitError(t *testing.T) {
	e := mustEngine(t, Config{})
	res := e.Scan(context.Background(), Body{
		URL:         "https://x.example.com/corrupt.pdf",
		Data:        []byte("%PDF-1.4 definitely not a real xref or objects"),
		ContentType: "application/pdf",
	})
	if len(res.Findings) != 0 {
		t.Fatalf("corrupt pdf produced findings: %v", ruleIDs(res.Findings))
	}
	var pdfErr bool
	for _, se := range res.Errors {
		if se.Source == ErrSourcePDF && strings.Contains(se.Err, "pdf") {
			pdfErr = true
		}
		if strings.Contains(se.Err, "definitely not a real") {
			t.Error("pdf error leaked document text")
		}
	}
	if !pdfErr {
		t.Fatalf("corrupt pdf did not produce a pdf-source error; errors=%v", res.Errors)
	}
}

func TestPDFSizeCaps(t *testing.T) {
	limits := DefaultLimits()
	limits.MaxPDFFileBytes = 1 << 10 // 1 KiB
	e := mustEngine(t, Config{Limits: limits})

	big := makeTestPDF(strings.Repeat("x", 2048))
	res := e.Scan(context.Background(), Body{URL: "https://x.example.com/big.pdf", Data: big, ContentType: "application/pdf"})
	if len(res.Findings) != 0 {
		t.Fatalf("oversized pdf findings: %v", ruleIDs(res.Findings))
	}
	if !res.HasErrors() || !strings.Contains(res.Errors[0].Err, "exceeds limit") {
		t.Fatalf("oversized pdf error missing: %+v", res.Errors)
	}

	// Text cap: a small file whose extracted text exceeds a tiny budget
	// stops with a truncation note, not a failure.
	small := limits
	small.MaxPDFFileBytes = 8 << 20
	small.MaxPDFTextBytes = 2048
	e2 := mustEngine(t, Config{Limits: small})
	res = e2.Scan(context.Background(), Body{URL: "https://x.example.com/t.pdf", Data: makeTestPDF(strings.Repeat("y", 6000)), ContentType: "application/pdf"})
	var truncated bool
	for _, se := range res.Errors {
		if strings.Contains(se.Err, "truncated") {
			truncated = true
		}
	}
	if !truncated {
		t.Fatalf("expected truncation note, got %+v", res.Errors)
	}
}

func TestPDFExtractionHonorsContext(t *testing.T) {
	// A canceled context surfaces as an explicit pdf-source error path
	// (deterministic: parse itself is fast, so cancel before extracting).
	limits := DefaultLimits()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := extractPDFText(ctx, makeTestPDF("cancel me"), limits)
	if err == nil {
		t.Fatal("canceled context must yield an extraction error")
	}
	if !strings.Contains(err.Error(), "cancel") && !strings.Contains(err.Error(), "context") {
		t.Errorf("unexpected error text: %v", err)
	}
}

func TestEmptyPDFBody(t *testing.T) {
	e := mustEngine(t, Config{})
	res := e.Scan(context.Background(), Body{URL: "https://x.example.com/empty.pdf", ContentType: "application/pdf"})
	var sawErr bool
	for _, se := range res.Errors {
		if se.Source == ErrSourcePDF {
			sawErr = true
		}
	}
	if !sawErr {
		t.Fatalf("empty pdf body must be an explicit pdf error, got %+v", res.Errors)
	}
}

func TestBinaryBlobSkippedWithNote(t *testing.T) {
	e := mustEngine(t, Config{})
	// A GIF header: definitely not text, definitely not PDF.
	gif := []byte("GIF89a" + strings.Repeat("\x00\x01\x02", 128))
	res := e.Scan(context.Background(), Body{URL: "https://x.example.com/icon.png", Data: gif, ContentType: "image/gif"})
	if len(res.Findings) != 0 {
		t.Fatalf("binary blob findings: %v", ruleIDs(res.Findings))
	}
	if !res.HasErrors() || !strings.Contains(res.Errors[0].Err, "skipped binary") {
		t.Fatalf("expected skip note, got %+v", res.Errors)
	}
}

func TestBodySizeLimitRejectsInput(t *testing.T) {
	limits := DefaultLimits()
	limits.MaxBodyBytes = 4096
	e := mustEngine(t, Config{Limits: limits})
	res := e.Scan(context.Background(), Body{URL: "https://x.example.com/big.js", Data: []byte(strings.Repeat("x", 5000))})
	if len(res.Findings) != 0 || !res.HasErrors() {
		t.Fatalf("oversized body: findings=%v errs=%v", res.Findings, res.Errors)
	}
}

func TestContextCancellationBeforeScan(t *testing.T) {
	e := mustEngine(t, Config{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := e.Scan(ctx, Body{Data: []byte(fixtureBody())})
	if len(res.Findings) != 0 {
		t.Fatalf("canceled scan still returned findings: %v", ruleIDs(res.Findings))
	}
	var canceled bool
	for _, se := range res.Errors {
		if strings.Contains(se.Err, "context canceled") {
			canceled = true
		}
	}
	if !canceled {
		t.Fatalf("canceled scan missing context error: %+v", res.Errors)
	}
}

func TestFindingsCapStopsScanEarly(t *testing.T) {
	limits := DefaultLimits()
	limits.MaxFindings = 3
	e := mustEngine(t, Config{Limits: limits, CustomRules: []RuleSpec{{
		ID: "hits", Name: "Many hits", Pattern: "hit-[0-9]+", ValueGroup: 0,
	}}})
	var b strings.Builder
	for i := range 100 {
		b.WriteString("hit-")
		b.WriteString(itoa(i))
		b.WriteString(" ")
	}
	res := e.Scan(context.Background(), Body{Data: []byte(b.String())})
	if len(res.Findings) != 3 {
		t.Fatalf("findings = %d, want the cap 3", len(res.Findings))
	}
	var truncated bool
	for _, se := range res.Errors {
		if strings.Contains(se.Err, "truncated") {
			truncated = true
		}
	}
	if !truncated {
		t.Fatalf("cap without truncation note: %+v", res.Errors)
	}
}
