// Package massdns wraps the optional external massdns binary as a bulk
// resolve accelerator (ADR 0012 §B): a resolve batch above the size
// threshold is piped through massdns (A records, stdin domain list, temp
// resolvers file) and only the resulting hits are enriched individually by
// the native dnsx client. The accelerator is strictly opt-in — configured
// massdns_path only — and every failure falls back to the native path.
package massdns

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Accelerator resolves large name batches through the external binary.
type Accelerator struct {
	path string
	log  *slog.Logger
}

// New builds the accelerator; path is the validated massdns binary.
func New(path string, log *slog.Logger) *Accelerator {
	if log == nil {
		log = slog.Default()
	}
	return &Accelerator{path: path, log: log}
}

// BulkResolve resolves names (A records) and returns the hits as name →
// IPs. Names are piped on stdin; resolvers are written to a temp file
// (massdns takes a path). An empty resolver list falls back to the binary's
// bundled set.
func (a *Accelerator) BulkResolve(ctx context.Context, names, resolvers []string) (map[string][]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	resFile, err := writeResolvers(resolvers)
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(resFile) }()

	args := []string{"-r", resFile, "-t", "A", "-o", "Sn", "-q"}
	// massdns drops privileges to "nobody" by default and refuses to run as
	// root without --root; production xlens typically runs as root.
	if os.Geteuid() == 0 {
		args = append(args, "--root")
	}
	// The binary path is operator config, validated at boot (executable
	// file); the arguments are fixed.
	// #nosec G204 -- config-gated path, validated at boot
	cmd := exec.CommandContext(ctx, a.path, args...)
	cmd.Stdin = strings.NewReader(strings.Join(dedupe(names), "\n") + "\n")
	var out, errOut strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("massdns %s: %w: %s", a.path, err, strings.TrimSpace(errOut.String()))
	}
	return parseSimpleAnswer(out.String())
}

// writeResolvers materializes the resolver list (host[:port] → host:53) in a
// temp file next to nothing — massdns requires a path.
func writeResolvers(resolvers []string) (string, error) {
	f, err := os.CreateTemp("", "xlens-massdns-resolvers-*.txt")
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	w := bufio.NewWriter(f)
	for _, r := range resolvers {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if _, _, err := net.SplitHostPort(r); err != nil {
			r = net.JoinHostPort(r, "53")
		}
		if _, err := fmt.Fprintln(w, r); err != nil {
			return "", err
		}
	}
	if err := w.Flush(); err != nil {
		return "", err
	}
	return f.Name(), nil
}

// parseSimpleAnswer parses massdns -o Sn output: one answer-section record
// per line, "domain. ttl IN A ip" (trailing dot on the domain). Non-A
// records (CNAME etc.) mark the name as a hit without IPs; the enriching
// dnsx query still runs for it.
func parseSimpleAnswer(out string) (map[string][]string, error) {
	hits := map[string][]string{}
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[2] != "IN" {
			continue
		}
		name := strings.ToLower(strings.TrimSuffix(fields[0], "."))
		if name == "" {
			continue
		}
		switch fields[3] {
		case "A":
			hits[name] = append(hits[name], fields[4])
		case "CNAME":
			if _, ok := hits[name]; !ok {
				hits[name] = nil
			}
		}
	}
	if len(hits) == 0 {
		return hits, fmt.Errorf("massdns produced no parsable answer records")
	}
	return hits, nil
}

// dedupe lowercases and dedupes the input names (massdns skips duplicates
// anyway, but the stdin volume shrinks).
func dedupe(names []string) []string {
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "" {
			continue
		}
		if _, ok := seen[n]; ok {
			continue
		}
		seen[n] = struct{}{}
		out = append(out, n)
	}
	return out
}

// Path returns the configured binary path (diagnostics).
func (a *Accelerator) Path() string { return filepath.ToSlash(a.path) }
