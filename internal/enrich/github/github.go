// Package github searches public GitHub code for leaked assets. It is the
// free half of ARL's GitHub leak monitor: code search needs a token for
// rate limits, but no paid API.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultBaseURL = "https://api.github.com"
	defaultTimeout = 30 * time.Second
	userAgent      = "xlens-osint"
)

var ErrNotConfigured = errors.New("github token is not configured")

type Config struct {
	Token   string
	BaseURL string
	Timeout time.Duration
}

type Item struct {
	Name    string  `json:"name"`
	Path    string  `json:"path"`
	HTMLURL string  `json:"html_url"`
	SHA     string  `json:"sha"`
	Score   float64 `json:"score,omitempty"`
	Repo    string  `json:"repo"`
	RepoURL string  `json:"repo_url"`
	Private bool    `json:"private"`
}

type Result struct {
	Query      string    `json:"query"`
	Total      int       `json:"total"`
	Incomplete bool      `json:"incomplete_results"`
	Items      []Item    `json:"items"`
	Remaining  int       `json:"rate_limit_remaining"`
	ResetAt    time.Time `json:"rate_limit_reset,omitempty"`
	FetchedAt  time.Time `json:"fetched_at"`
}

type Client struct {
	cfg   Config
	http  *http.Client
	mu    sync.RWMutex
	token string
}

func New(cfg Config) *Client {
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}, token: strings.TrimSpace(cfg.Token)}
}

// SetToken updates the GitHub token at runtime (console-managed setting).
func (c *Client) SetToken(token string) {
	c.mu.Lock()
	c.token = strings.TrimSpace(token)
	c.mu.Unlock()
}

func (c *Client) Configured() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.token != ""
}

func (c *Client) Search(ctx context.Context, query string, limit int) (*Result, error) {
	if !c.Configured() {
		return nil, ErrNotConfigured
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("query is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	u, err := url.Parse(strings.TrimRight(c.cfg.BaseURL, "/") + "/search/code")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("q", query)
	q.Set("per_page", strconv.Itoa(limit))
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	c.mu.RLock()
	token := c.token
	c.mu.RUnlock()
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, errors.New("github token 无效或已过期")
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("github 搜索限流，重置时间 %s", resp.Header.Get("X-RateLimit-Reset"))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("github http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var payload struct {
		TotalCount int  `json:"total_count"`
		Incomplete bool `json:"incomplete_results"`
		Items      []struct {
			Name       string  `json:"name"`
			Path       string  `json:"path"`
			HTMLURL    string  `json:"html_url"`
			SHA        string  `json:"sha"`
			Score      float64 `json:"score"`
			Repository struct {
				FullName string `json:"full_name"`
				HTMLURL  string `json:"html_url"`
				Private  bool   `json:"private"`
			} `json:"repository"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("github response: %w", err)
	}
	out := &Result{
		Query:      query,
		Total:      payload.TotalCount,
		Incomplete: payload.Incomplete,
		Items:      make([]Item, 0, len(payload.Items)),
		Remaining:  parseHeaderInt(resp.Header.Get("X-RateLimit-Remaining")),
		FetchedAt:  time.Now().UTC(),
	}
	if reset := parseHeaderInt64(resp.Header.Get("X-RateLimit-Reset")); reset > 0 {
		out.ResetAt = time.Unix(reset, 0).UTC()
	}
	for _, it := range payload.Items {
		out.Items = append(out.Items, Item{
			Name: it.Name, Path: it.Path, HTMLURL: it.HTMLURL, SHA: it.SHA, Score: it.Score,
			Repo: it.Repository.FullName, RepoURL: it.Repository.HTMLURL, Private: it.Repository.Private,
		})
	}
	return out, nil
}

func parseHeaderInt(raw string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(raw))
	return n
}

func parseHeaderInt64(raw string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	return n
}
