// Package ffuf wraps the external ffuf binary for directory/content fuzzing.
// It follows the massdns precedent (ADR 0012 §B): an optional external binary
// invoked via os/exec, with stdout parsed into typed results. The adapter is
// disabled when no binary path is configured — the platform stays single-
// binary; operators who want fuzzing install ffuf and point adapters.ffuf.binary_path at it.
package ffuf

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/netx"
)

// Config wires the ffuf adapter.
type Config struct {
	// BinaryPath is the path to the ffuf executable. Empty = adapter disabled
	// (the fuzz capability is dropped from the exec map at boot, like asn).
	BinaryPath string
	// Wordlist is a file path to a custom wordlist; empty = the embedded
	// common-paths wordlist (DefaultWordlist).
	Wordlist string
	// Extensions appended to candidates (e.g. ".php,.bak"); empty = none.
	Extensions string
	// Threads per root (ffuf -t).
	Threads int
	// MaxTime per root (ffuf -maxtime), in seconds.
	MaxTime time.Duration
}

// Adapter wraps the external ffuf binary.
type Adapter struct {
	cfg Config
	log *slog.Logger
}

// New builds an Adapter. The caller must check Configured() before wiring the
// fuzz executor; a missing binary path is not an error here (opt-in feature).
func New(cfg Config, log *slog.Logger) *Adapter {
	if cfg.Threads <= 0 {
		cfg.Threads = 40
	}
	if cfg.MaxTime <= 0 {
		cfg.MaxTime = 30 * time.Second
	}
	if log == nil {
		log = slog.Default()
	}
	return &Adapter{cfg: cfg, log: log}
}

// Configured reports whether the adapter can run (binary path set and the
// binary is executable). Used by main to decide whether to wire the fuzz
// executor, mirroring the asn adapter's nil-drop pattern.
func (a *Adapter) Configured() bool {
	if a == nil || a.cfg.BinaryPath == "" {
		return false
	}
	if p, err := exec.LookPath(a.cfg.BinaryPath); err == nil && p != "" {
		return true
	}
	// absolute path: check the file directly
	if filepath.IsAbs(a.cfg.BinaryPath) {
		if info, err := os.Stat(a.cfg.BinaryPath); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

// Fuzz runs ffuf against each root, streaming matched paths via emit. One
// ffuf process per root; the job context bounds the whole batch. ffuf writes
// JSON to stdout (-of json -o -), which we parse into FuzzResult records.
func (a *Adapter) Fuzz(ctx context.Context, q capability.FuzzQuery, emit func(capability.FuzzResult) error) error {
	if !a.Configured() {
		return fmt.Errorf("ffuf binary not configured (set adapters.ffuf.binary_path)")
	}
	wordlist := q.Wordlist
	if wordlist == "" {
		// Use the embedded default; write it to a temp file ffuf can read.
		wl, cleanup, err := writeDefaultWordlist()
		if err != nil {
			return fmt.Errorf("write default wordlist: %w", err)
		}
		defer cleanup()
		wordlist = wl
	}
	// A relative wordlist path is left as-is: ffuf resolves it from the
	// server cwd, and operators typically pass absolute paths in config.
	threads := q.Rate
	if threads <= 0 {
		threads = a.cfg.Threads
	}
	maxTime := q.MaxTime
	if maxTime <= 0 {
		maxTime = a.cfg.MaxTime
	}
	extensions := q.Extensions
	if extensions == "" {
		extensions = a.cfg.Extensions
	}
	method := q.Method
	if method == "" {
		method = "GET"
	}

	var emitMu sync.Mutex
	var emitErr error
	safeEmit := func(r capability.FuzzResult) {
		emitMu.Lock()
		defer emitMu.Unlock()
		if emitErr == nil {
			if err := emit(r); err != nil {
				emitErr = err
			}
		}
	}

	for _, root := range q.Roots {
		if err := ctx.Err(); err != nil {
			return err
		}
		root = strings.TrimRight(strings.TrimSpace(root), "/")
		if root == "" {
			continue
		}
		if err := a.fuzzOne(ctx, root, wordlist, extensions, method, threads, maxTime, q.Headers, q.Proxy, safeEmit); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// one root failing should not abort the whole job (a 500 root
			// is common during fuzzing); log and continue.
			a.log.Warn("ffuf root failed", "root", root, "err", err)
		}
	}
	emitMu.Lock()
	defer emitMu.Unlock()
	return emitErr
}

// fuzzOne runs a single ffuf process against one root.
func (a *Adapter) fuzzOne(ctx context.Context, root, wordlist, extensions, method string, threads int, maxTime time.Duration, headers map[string]string, proxy string, emit func(capability.FuzzResult)) error {
	args := []string{
		"-u", root + "/FUZZ",
		"-w", wordlist,
		"-of", "json",
		"-o", "-", // JSON to stdout
		"-mc", "200-299,301,302,307,401,403,405,500",
		"-t", itoa(threads),
		"-maxtime", itoa(int(maxTime.Seconds())),
		"-method", method,
		"-noninteractive",
		"-quiet", // suppress the live progress banner
		"-ac",    // auto-calibration: filters soft-404 responses (ARL fileLeak equivalent — sends a random nonexistent path, matches similar responses as false positives)
		"-acc",   // auto-calibration clusters: group similar responses to catch variant soft-404s
	}
	if extensions != "" {
		args = append(args, "-e", extensions)
	}
	if proxy != "" {
		switch netx.Scheme(proxy) {
		case "http", "https", "socks5":
			args = append(args, "-x", proxy)
		default:
			a.log.Warn("ffuf proxy scheme unsupported; fuzzing direct", "scheme", netx.Scheme(proxy), "proxy", proxy)
		}
	}
	for k, v := range headers {
		args = append(args, "-H", k+": "+v)
	}

	// The binary path is operator config (resolved via LookPath/stat at
	// adapter init); args are built programmatically — no shell involved.
	// #nosec G204 -- config-gated path, args are programmatic
	cmd := exec.CommandContext(ctx, a.cfg.BinaryPath, args...)
	cmd.Env = append(os.Environ(), "FFUF_DISABLE_COLOR=1")
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// ffuf exits non-zero on timeout/maxtime too; treat stderr-bearing
		// errors as real only when no output was produced.
		if len(out) == 0 {
			return fmt.Errorf("ffuf exec: %w", err)
		}
	}
	return parseJSONResults(out, emit)
}

// jsonOutput is the ffuf -of json envelope (pkg/output/file_json.go).
type jsonOutput struct {
	Results []jsonResult `json:"results"`
}
type jsonResult struct {
	URL              string `json:"url"`
	StatusCode       int64  `json:"status"`
	ContentLength    int64  `json:"length"`
	ContentWords     int64  `json:"words"`
	ContentLines     int64  `json:"lines"`
	ContentType      string `json:"content-type"`
	RedirectLocation string `json:"redirectlocation"`
}

func parseJSONResults(data []byte, emit func(capability.FuzzResult)) error {
	var out jsonOutput
	if err := json.Unmarshal(data, &out); err != nil {
		return fmt.Errorf("parse ffuf json: %w (len=%d)", err, len(data))
	}
	for _, r := range out.Results {
		if r.URL == "" {
			continue
		}
		emit(capability.FuzzResult{
			URL:              r.URL,
			StatusCode:       int(r.StatusCode),
			ContentLength:    r.ContentLength,
			ContentWords:     r.ContentWords,
			ContentLines:     r.ContentLines,
			ContentType:      r.ContentType,
			RedirectLocation: r.RedirectLocation,
		})
	}
	return nil
}

// writeDefaultWordlist writes the embedded DefaultWordlist to a temp file and
// returns the path + a cleanup func. ffuf reads wordlists from disk.
func writeDefaultWordlist() (string, func(), error) {
	f, err := os.CreateTemp("", "xlens-ffuf-wl-*.txt")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.Remove(f.Name()) }
	if _, err := f.WriteString(strings.Join(DefaultWordlist(), "\n")); err != nil {
		_ = f.Close()
		cleanup()
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	return f.Name(), cleanup, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
