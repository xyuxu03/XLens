// Package cve searches the NVD CVE database. NVD's 2.0 API is free; an API
// key is optional and only raises the rate limit.
package cve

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
	defaultBaseURL = "https://services.nvd.nist.gov/rest/json/cves/2.0"
	defaultTimeout = 30 * time.Second
	userAgent      = "xlens-osint"
)

type Config struct {
	APIKey  string
	BaseURL string
	Timeout time.Duration
}

type Item struct {
	ID           string    `json:"id"`
	Published    time.Time `json:"published,omitempty"`
	LastModified time.Time `json:"last_modified,omitempty"`
	Severity     string    `json:"severity,omitempty"`
	Score        float64   `json:"score,omitempty"`
	Description  string    `json:"description"`
	URL          string    `json:"url"`
	CWE          string    `json:"cwe,omitempty"`
}

type Result struct {
	Query     string    `json:"query"`
	Total     int       `json:"total"`
	Items     []Item    `json:"items"`
	FetchedAt time.Time `json:"fetched_at"`
}

type Client struct {
	cfg    Config
	http   *http.Client
	mu     sync.RWMutex
	apiKey string
}

func New(cfg Config) *Client {
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}, apiKey: strings.TrimSpace(cfg.APIKey)}
}

// SetAPIKey updates the NVD key at runtime (console-managed setting).
func (c *Client) SetAPIKey(key string) {
	c.mu.Lock()
	c.apiKey = strings.TrimSpace(key)
	c.mu.Unlock()
}

func (c *Client) Search(ctx context.Context, query string, limit int) (*Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("query is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	u, err := url.Parse(c.cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("keywordSearch", query)
	q.Set("resultsPerPage", strconv.Itoa(limit))
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	c.mu.RLock()
	apiKey := c.apiKey
	c.mu.RUnlock()
	if apiKey != "" {
		req.Header.Set("apiKey", apiKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, errors.New("NVD 接口限流，请稍后重试或配置 enrich.cve.api_key")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("nvd http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var payload struct {
		TotalResults int `json:"totalResults"`
		Vulns        []struct {
			CVE struct {
				ID           string `json:"id"`
				Published    string `json:"published"`
				LastModified string `json:"lastModified"`
				Descriptions []struct {
					Lang  string `json:"lang"`
					Value string `json:"value"`
				} `json:"descriptions"`
				Metrics struct {
					V31 []struct {
						Data struct {
							BaseScore    float64 `json:"baseScore"`
							BaseSeverity string  `json:"baseSeverity"`
						} `json:"cvssData"`
					} `json:"cvssMetricV31"`
					V30 []struct {
						Data struct {
							BaseScore    float64 `json:"baseScore"`
							BaseSeverity string  `json:"baseSeverity"`
						} `json:"cvssData"`
					} `json:"cvssMetricV30"`
					V2 []struct {
						Data struct {
							BaseScore float64 `json:"baseScore"`
						} `json:"cvssData"`
					} `json:"cvssMetricV2"`
				} `json:"metrics"`
				References []struct {
					URL string `json:"url"`
				} `json:"references"`
				Weaknesses []struct {
					Description []struct {
						Value string `json:"value"`
					} `json:"description"`
				} `json:"weaknesses"`
			} `json:"cve"`
		} `json:"vulnerabilities"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("nvd response: %w", err)
	}
	out := &Result{Query: query, Total: payload.TotalResults, FetchedAt: time.Now().UTC()}
	for _, v := range payload.Vulns {
		item := Item{ID: v.CVE.ID}
		item.Published = parseNVDTime(v.CVE.Published)
		item.LastModified = parseNVDTime(v.CVE.LastModified)
		for _, d := range v.CVE.Descriptions {
			if d.Lang == "en" {
				item.Description = d.Value
				break
			}
		}
		switch {
		case len(v.CVE.Metrics.V31) > 0:
			item.Score = v.CVE.Metrics.V31[0].Data.BaseScore
			item.Severity = v.CVE.Metrics.V31[0].Data.BaseSeverity
		case len(v.CVE.Metrics.V30) > 0:
			item.Score = v.CVE.Metrics.V30[0].Data.BaseScore
			item.Severity = v.CVE.Metrics.V30[0].Data.BaseSeverity
		case len(v.CVE.Metrics.V2) > 0:
			item.Score = v.CVE.Metrics.V2[0].Data.BaseScore
			item.Severity = severityFromScore(item.Score)
		}
		if len(v.CVE.References) > 0 {
			item.URL = v.CVE.References[0].URL
		}
		if item.URL == "" {
			item.URL = "https://nvd.nist.gov/vuln/detail/" + v.CVE.ID
		}
		if len(v.CVE.Weaknesses) > 0 && len(v.CVE.Weaknesses[0].Description) > 0 {
			item.CWE = v.CVE.Weaknesses[0].Description[0].Value
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func parseNVDTime(raw string) time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05.000", time.RFC3339} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func severityFromScore(score float64) string {
	switch {
	case score >= 9:
		return "CRITICAL"
	case score >= 7:
		return "HIGH"
	case score >= 4:
		return "MEDIUM"
	case score > 0:
		return "LOW"
	default:
		return ""
	}
}
