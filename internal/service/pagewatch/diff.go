package pagewatch

import (
	"fmt"
	"strings"
)

const (
	// MaxDiffBytes caps the bodies compared/diffed. Larger bodies can still
	// be fetched via GetObservationContent; Diff reports Truncated=true.
	MaxDiffBytes = 1 << 20
	// MaxDiffLines caps each side of the bounded line diff.
	MaxDiffLines = 2_000
)

// BoundedDiff builds a small, bounded unified-style hunk using common
// prefix/suffix and the changed middle. It never runs an O(n*m) LCS. The
// second return value is true when the input was too large or too many lines
// to diff safely; callers can still show the hashes/lengths or fetch bodies.
func BoundedDiff(previous, current string, maxLines int) (string, bool) {
	if maxLines <= 0 {
		maxLines = MaxDiffLines
	}
	if maxLines > 10_000 {
		maxLines = 10_000
	}
	if previous == current {
		return "", false
	}
	if len(previous) > MaxDiffBytes || len(current) > MaxDiffBytes {
		return "", true
	}
	prevLines := strings.Split(NormalizeWhitespace(previous), "\n")
	curLines := strings.Split(NormalizeWhitespace(current), "\n")
	if len(prevLines) > maxLines || len(curLines) > maxLines {
		return "", true
	}
	if len(prevLines) == 1 && prevLines[0] == "" {
		prevLines = nil
	}
	if len(curLines) == 1 && curLines[0] == "" {
		curLines = nil
	}

	prefix := 0
	for prefix < len(prevLines) && prefix < len(curLines) && prevLines[prefix] == curLines[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(prevLines)-prefix && suffix < len(curLines)-prefix &&
		prevLines[len(prevLines)-1-suffix] == curLines[len(curLines)-1-suffix] {
		suffix++
	}
	removed := prevLines[prefix : len(prevLines)-suffix]
	added := curLines[prefix : len(curLines)-suffix]

	var b strings.Builder
	fmt.Fprintf(&b, "--- previous\n+++ current\n@@ -%d,%d +%d,%d @@\n",
		prefix+1, len(removed), prefix+1, len(added))
	for _, line := range removed {
		b.WriteString("-")
		b.WriteString(line)
		b.WriteString("\n")
	}
	for _, line := range added {
		b.WriteString("+")
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String(), false
}
