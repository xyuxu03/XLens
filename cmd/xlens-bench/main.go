// Command xlens-bench is a development-only benchmark harness for the XLens
// public attack-surface scanner. It drives the running REST API (it does not
// embed the scanner) so the same binary and configuration under test are the
// ones a user runs.
//
// The harness creates one scan per target, waits for a terminal state, and
// records coverage + timing metrics. It is deliberately excluded from the
// release build (`make release` builds ./cmd/xlens only).
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/target"
)

const (
	defaultBaseURL = "http://127.0.0.1:8080"
	defaultTimeout = 60 * time.Minute
	defaultPoll    = 10 * time.Second
)

type options struct {
	baseURL   string
	token     string
	targets   string
	name      string
	strategy  string
	preset    string
	projectID string
	out       string
	baseline  string
	timeout   time.Duration
	poll      time.Duration
	dryRun    bool
}

type scanResponse struct {
	Scan                 *model.Scan     `json:"scan"`
	RequiresConfirmation bool            `json:"requires_confirmation"`
	Skipped              json.RawMessage `json:"skipped,omitempty"`
}

type summaryResponse struct {
	ScanID      string         `json:"scan_id"`
	AssetCounts map[string]int `json:"asset_counts"`
}

type targetMetric struct {
	Target             string         `json:"target"`
	ScanID             string         `json:"scan_id,omitempty"`
	Status             string         `json:"status"`
	Error              string         `json:"error,omitempty"`
	DurationSeconds    float64        `json:"duration_seconds"`
	FirstResultSeconds *float64       `json:"first_result_seconds,omitempty"`
	AssetCounts        map[string]int `json:"asset_counts,omitempty"`
	TotalAssets        int            `json:"total_assets"`
}

type report struct {
	GeneratedAt string         `json:"generated_at"`
	BaseURL     string         `json:"base_url"`
	Strategy    string         `json:"strategy"`
	Preset      string         `json:"preset"`
	Targets     []targetMetric `json:"targets"`
	Totals      map[string]int `json:"totals"`
}

type bench struct {
	opts   options
	client *http.Client
}

func main() {
	opts := parseFlags()
	if err := run(opts); err != nil {
		fmt.Fprintln(os.Stderr, "xlens-bench:", err)
		os.Exit(1)
	}
}

func parseFlags() options {
	var o options
	flag.StringVar(&o.baseURL, "base-url", envOr("XLENS_BASE_URL", defaultBaseURL), "XLens REST base URL")
	flag.StringVar(&o.token, "token", os.Getenv("XLENS_TOKEN"), "Bearer token (omit for no-auth local mode)")
	flag.StringVar(&o.targets, "targets", "bench/targets.txt", "target list file (one target per line, # comments)")
	flag.StringVar(&o.name, "name", "xlens-bench", "project/scan name prefix")
	flag.StringVar(&o.strategy, "strategy", "web", "discovery strategy: subdomain|web|network|full|tls")
	flag.StringVar(&o.preset, "preset", "normal", "velocity preset: stealth|normal|aggressive|custom")
	flag.StringVar(&o.projectID, "project-id", "", "reuse an existing project (created when empty)")
	flag.StringVar(&o.out, "out", "bench/report.md", "report path (.md or .json)")
	flag.StringVar(&o.baseline, "baseline", "", "optional previous report.json for delta comparison")
	flag.DurationVar(&o.timeout, "timeout", defaultTimeout, "per-target wait timeout")
	flag.DurationVar(&o.poll, "poll", defaultPoll, "poll interval")
	flag.BoolVar(&o.dryRun, "dry-run", false, "parse targets and print the plan without creating scans")
	flag.Parse()
	o.baseURL = strings.TrimRight(o.baseURL, "/")
	return o
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func run(o options) error {
	targets, err := readTargets(o.targets)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return errors.New("no targets in " + o.targets)
	}
	if o.dryRun {
		for _, t := range targets {
			fmt.Println(t)
		}
		return nil
	}

	b := &bench{opts: o, client: &http.Client{Timeout: 60 * time.Second}}
	if err := b.checkHealth(); err != nil {
		return fmt.Errorf("health check failed: %w", err)
	}
	projectID := o.projectID
	if projectID == "" {
		projectID, err = b.createProject(targets)
		if err != nil {
			return fmt.Errorf("create project: %w", err)
		}
	}
	fmt.Printf("project: %s\ntargets: %d\nstrategy=%s preset=%s\n\n", projectID, len(targets), o.strategy, o.preset)

	rep := report{
		GeneratedAt: time.Now().Format(time.RFC3339),
		BaseURL:     o.baseURL,
		Strategy:    o.strategy,
		Preset:      o.preset,
		Totals:      map[string]int{},
	}
	for i, t := range targets {
		fmt.Printf("[%d/%d] %s ... ", i+1, len(targets), t)
		m := b.runTarget(projectID, t)
		if m.Error != "" {
			fmt.Printf("%s (%s)\n", m.Status, m.Error)
		} else {
			fmt.Printf("%s, %d assets, %.1fs\n", m.Status, m.TotalAssets, m.DurationSeconds)
		}
		rep.Targets = append(rep.Targets, m)
		for typ, n := range m.AssetCounts {
			rep.Totals[typ] += n
		}
		rep.Totals["total_assets"] += m.TotalAssets
	}
	var baseline *report
	if o.baseline != "" {
		b, err := loadReport(o.baseline)
		if err != nil {
			return fmt.Errorf("load baseline: %w", err)
		}
		baseline = b
	}
	return writeReport(o.out, rep, baseline)
}

func loadReport(path string) (*report, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- operator-supplied report path
	if err != nil {
		return nil, err
	}
	var rep report
	if err := json.Unmarshal(raw, &rep); err != nil {
		return nil, err
	}
	return &rep, nil
}

func readTargets(path string) ([]string, error) {
	f, err := os.Open(path) // #nosec G304 -- operator-supplied benchmark target file
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var out []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 4096), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.Contains(line, "#") {
			line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		}
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		out = append(out, line)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, sc.Err()
}

func (b *bench) checkHealth() error {
	var body map[string]any
	return b.do(http.MethodGet, "/api/v1/health", nil, &body)
}

func (b *bench) createProject(targets []string) (string, error) {
	scopeDomains, scopeCIDRs := projectScope(targets)
	req := map[string]any{
		"name":          fmt.Sprintf("%s-%s", b.opts.name, time.Now().Format("20060102-150405")),
		"scope_domains": scopeDomains,
		"scope_cidrs":   scopeCIDRs,
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := b.do(http.MethodPost, "/api/v1/projects", req, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("project response missing id")
	}
	return out.ID, nil
}

func projectScope(targets []string) ([]string, []string) {
	var domains, cidrs []string
	seenD, seenC := map[string]bool{}, map[string]bool{}
	parsed, _ := target.Parse(targets)
	for _, t := range parsed {
		switch t.Type {
		case model.TargetDomain, model.TargetSubdomain, model.TargetURL:
			host := t.Value
			if t.Type == model.TargetURL {
				if u, err := url.Parse(t.Value); err == nil {
					host = u.Hostname()
				}
			}
			if host != "" && !seenD[host] {
				seenD[host] = true
				domains = append(domains, host)
			}
		case model.TargetIP:
			c := t.Value
			if !strings.Contains(c, "/") {
				c += "/32"
			}
			if !seenC[c] {
				seenC[c] = true
				cidrs = append(cidrs, c)
			}
		case model.TargetCIDR, model.TargetIPRange:
			if !seenC[t.Value] {
				seenC[t.Value] = true
				cidrs = append(cidrs, t.Value)
			}
		default:
			// ASN and other expansive types are left to project scope
			// validation; the bench target file should prefer explicit
			// domains/CIDRs.
			if !seenD[t.Value] {
				seenD[t.Value] = true
				domains = append(domains, t.Value)
			}
		}
	}
	sort.Strings(domains)
	sort.Strings(cidrs)
	return domains, cidrs
}

func (b *bench) runTarget(projectID, targetValue string) targetMetric {
	m := targetMetric{Target: targetValue, Status: "created"}
	start := time.Now()

	var created scanResponse
	req := map[string]any{
		"project_id": projectID,
		"name":       fmt.Sprintf("%s-%s", b.opts.name, sanitizeName(targetValue)),
		"targets":    []string{targetValue},
		"strategy":   b.opts.strategy,
		"preset":     b.opts.preset,
		"confirm":    true,
	}
	if err := b.do(http.MethodPost, "/api/v1/scans", req, &created); err != nil {
		m.Status = "create_failed"
		m.Error = err.Error()
		m.DurationSeconds = time.Since(start).Seconds()
		return m
	}
	if created.Scan == nil || created.Scan.ID == "" {
		m.Status = "create_failed"
		m.Error = "scan response missing id"
		m.DurationSeconds = time.Since(start).Seconds()
		return m
	}
	m.ScanID = created.Scan.ID
	m.Status = string(created.Scan.Status)

	deadline := time.Now().Add(b.opts.timeout)
	for {
		if time.Now().After(deadline) {
			_ = b.do(http.MethodPost, "/api/v1/scans/"+m.ScanID+"/cancel", nil, nil)
			m.Status = "timeout"
			m.Error = "wait timeout"
			break
		}
		time.Sleep(b.opts.poll)

		var sc model.Scan
		if err := b.do(http.MethodGet, "/api/v1/scans/"+m.ScanID, nil, &sc); err != nil {
			m.Status = "poll_failed"
			m.Error = err.Error()
			break
		}
		m.Status = string(sc.Status)
		var sum summaryResponse
		if err := b.do(http.MethodGet, "/api/v1/scans/"+m.ScanID+"/summary", nil, &sum); err == nil {
			if sum.AssetCounts != nil {
				m.AssetCounts = sum.AssetCounts
				total := 0
				for _, n := range sum.AssetCounts {
					total += n
				}
				m.TotalAssets = total
				if m.FirstResultSeconds == nil && total > 0 {
					first := time.Since(start).Seconds()
					m.FirstResultSeconds = &first
				}
			}
		}
		if sc.Status.Terminal() {
			if sc.Error != "" {
				m.Error = sc.Error
			}
			break
		}
	}
	m.DurationSeconds = time.Since(start).Seconds()
	return m
}

func sanitizeName(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, ":", "_")
	s = strings.Trim(s, "._-")
	if len(s) > 40 {
		s = s[:40]
	}
	if s == "" {
		return "target"
	}
	return s
}

func (b *bench) do(method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, b.opts.baseURL+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if b.opts.token != "" {
		req.Header.Set("Authorization", "Bearer "+b.opts.token)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return fmt.Errorf("%s %s: HTTP %d: %s", method, path, resp.StatusCode, msg)
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func writeReport(path string, rep report, baseline *report) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	raw, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	jsonPath := path
	if strings.HasSuffix(strings.ToLower(path), ".md") {
		jsonPath = strings.TrimSuffix(path, filepath.Ext(path)) + ".json"
	}
	if err := os.WriteFile(jsonPath, raw, 0o600); err != nil {
		return err
	}
	if strings.HasSuffix(strings.ToLower(path), ".json") {
		fmt.Printf("\nreport: %s\n", path)
		return nil
	}
	if err := os.WriteFile(path, []byte(markdown(rep, baseline)), 0o600); err != nil {
		return err
	}
	fmt.Printf("\nreport: %s\njson:   %s\n", path, jsonPath)
	return nil
}

func markdown(rep report, baseline *report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# XLens benchmark\n\n")
	fmt.Fprintf(&b, "- generated: %s\n- base_url: %s\n- strategy: %s\n- preset: %s\n\n",
		rep.GeneratedAt, rep.BaseURL, rep.Strategy, rep.Preset)
	b.WriteString("| Target | Status | Assets | First result (s) | Duration (s) | Error |\n")
	b.WriteString("|---|---|---:|---:|---:|---|\n")
	for _, m := range rep.Targets {
		first := "-"
		if m.FirstResultSeconds != nil {
			first = fmt.Sprintf("%.1f", *m.FirstResultSeconds)
		}
		errText := m.Error
		if len(errText) > 80 {
			errText = errText[:80]
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %s | %.1f | %s |\n",
			m.Target, m.Status, m.TotalAssets, first, m.DurationSeconds, errText)
	}
	b.WriteString("\n## Totals by asset type\n\n")
	b.WriteString("| Type | Count |\n|---|---:|\n")
	keys := make([]string, 0, len(rep.Totals))
	for k := range rep.Totals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "| %s | %d |\n", k, rep.Totals[k])
	}
	if baseline != nil {
		b.WriteString("\n## Baseline delta\n\n")
		fmt.Fprintf(&b, "baseline generated: %s\n\n", baseline.GeneratedAt)
		b.WriteString("| Type | Baseline | Current | Delta |\n|---|---:|---:|---:|\n")
		all := map[string]bool{}
		for k := range baseline.Totals {
			all[k] = true
		}
		for k := range rep.Totals {
			all[k] = true
		}
		deltaKeys := make([]string, 0, len(all))
		for k := range all {
			deltaKeys = append(deltaKeys, k)
		}
		sort.Strings(deltaKeys)
		for _, k := range deltaKeys {
			old, cur := baseline.Totals[k], rep.Totals[k]
			fmt.Fprintf(&b, "| %s | %d | %d | %+d |\n", k, old, cur, cur-old)
		}
	}
	return b.String()
}
