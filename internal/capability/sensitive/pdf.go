package sensitive

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"path"
	"strings"

	pdf "github.com/ledongthuc/pdf"
)

// PDF handling. The extraction library is ledongthuc/pdf: pure Go, no CGO,
// zero transitive dependencies — the same choice the upstream Scope project
// made, integrated independently here. Extraction is page-by-page so the
// context is honored between pages and the extracted text is capped.
//
// Failure semantics: a body classified as PDF that fails to open or parse
// produces an explicit error — it is never treated as an empty body, which
// would silently mask leaks behind a green scan.

// pdfMagic is the leading signature of every PDF file.
const pdfMagic = "%PDF-"

// isPDF classifies one body as a PDF using three independent signals:
// the declared Content-Type, the URL's file extension and the %PDF- magic
// sniff. Any of the three claiming PDF routes the body to the PDF path —
// declaring application/pdf on binary junk yields the explicit parse error
// (mislabelling must be loud, not silently skipped).
func (e *Engine) isPDF(body Body) bool {
	if strings.Contains(strings.ToLower(body.ContentType), "application/pdf") {
		return true
	}
	if strings.HasSuffix(strings.ToLower(path.Ext(strings.TrimSpace(body.URL))), ".pdf") {
		return true
	}
	return sniffContentType(body.Data) == "application/pdf"
}

// sniffContentType returns the detected MIME type of the data, including the
// %PDF- magic that net/http's table shares with browsers.
func sniffContentType(data []byte) string {
	if len(data) >= len(pdfMagic) && bytes.HasPrefix(data, []byte(pdfMagic)) {
		return "application/pdf"
	}
	return http.DetectContentType(data)
}

// isSkippableBlob reports whether the body is a binary media type that can
// never yield text findings and would only burn scanning budget: images,
// audio, video, archives, executables. PDF is NOT here — it has its own
// extraction path.
func (e *Engine) isSkippableBlob(body Body) bool {
	if e.isPDF(body) {
		return false
	}
	switch ct := sniffContentType(body.Data); {
	case strings.HasPrefix(ct, "image/"),
		strings.HasPrefix(ct, "audio/"),
		strings.HasPrefix(ct, "video/"),
		strings.Contains(ct, "zip"),
		strings.Contains(ct, "executable"),
		strings.Contains(ct, "octet-stream"):
		return true
	}
	return false
}

// extractPDFText pulls the text out of one in-memory PDF, page by page:
//
//   - files above MaxPDFFileBytes are rejected before parsing;
//   - the context is checked between pages (cancel/timeout stops cleanly);
//   - extraction stops at MaxPDFTextBytes and reports a truncation note;
//   - per-page failures abort with an explicit error naming the page.
//
// The returned notes are informational (never contain document text), the
// returned error is the reason no text could be produced.
func extractPDFText(ctx context.Context, data []byte, limits Limits) (text string, notes []string, err error) {
	if len(data) > limits.MaxPDFFileBytes {
		return "", nil, fmt.Errorf("pdf file is %d bytes, exceeds limit %d", len(data), limits.MaxPDFFileBytes)
	}
	if len(data) == 0 {
		return "", nil, fmt.Errorf("pdf body is empty")
	}
	reader, perr := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if perr != nil {
		return "", nil, fmt.Errorf("parse pdf: %w", perr)
	}
	pages := reader.NumPage()
	if pages <= 0 {
		return "", nil, fmt.Errorf("parse pdf: document has no pages")
	}

	var buf strings.Builder
	fonts := map[string]*pdf.Font{}
	for page := 1; page <= pages; page++ {
		if cerr := ctx.Err(); cerr != nil {
			return "", nil, fmt.Errorf("pdf extraction canceled on page %d: %w", page, cerr)
		}
		p := reader.Page(page)
		if !p.V.IsNull() {
			// Cache fonts per document exactly like the upstream
			// GetPlainText helper the library itself provides.
			for _, name := range p.Fonts() {
				if _, ok := fonts[name]; !ok {
					f := p.Font(name)
					fonts[name] = &f
				}
			}
		}
		pageText, perr := p.GetPlainText(fonts)
		if perr != nil {
			return "", nil, fmt.Errorf("extract pdf page %d: %w", page, perr)
		}
		if buf.Len() >= limits.MaxPDFTextBytes {
			// Already over budget: stop reading pages entirely.
			if len(notes) == 0 {
				notes = append(notes, fmt.Sprintf("pdf text truncated after %d of %d pages: text limit %d bytes", page-1, pages, limits.MaxPDFTextBytes))
			}
			break
		}
		buf.WriteString(pageText)
	}
	if buf.Len() > limits.MaxPDFTextBytes {
		out := buf.String()[:limits.MaxPDFTextBytes]
		notes = append(notes, fmt.Sprintf("pdf text truncated to %d bytes", limits.MaxPDFTextBytes))
		return out, notes, nil
	}
	return buf.String(), notes, nil
}
