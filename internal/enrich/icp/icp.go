// Package icp queries the MIIT ICP filing registry (beian.miit.gov.cn).
//
// The public query API is protected by an auth token, a slider captcha and a
// WAF in front of it. The flow mirrors the ARL osint service: obtain a
// short-lived token, fetch a captcha image pair, locate the square gap,
// submit the offset, then query by domain.
//
// Avoiding a ban is the primary design constraint:
//   - requests are serialized and spaced (2.6–3.2s direct, 0.4–0.8s via
//     proxy, with jitter);
//   - a WAF/business rate-limit response trips a cooldown for the egress that
//     caused it (5 minutes, like ARL) instead of retrying into the ban;
//   - optional proxy and local-IPv6 pools rotate egress; a blocked proxy or
//     address is parked for the cooldown window;
//   - successful lookups are cached, so repeat console/MCP queries never hit
//     the registry.
package icp

import (
	"bytes"
	"context"
	"crypto/md5"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultBaseURL        = "https://hlwicpfwc.miit.gov.cn/icpproject_query/api"
	defaultTimeout        = 30 * time.Second
	defaultInterval       = 2700 * time.Millisecond
	defaultProxiedIntvl   = 600 * time.Millisecond
	defaultWAFCooldown    = 5 * time.Minute
	defaultCacheTTL       = 12 * time.Hour
	defaultCacheSize      = 512
	defaultPageSize       = 50
	defaultMaxAttempts    = 8
	userAgent             = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36"
	requestBodyLimitBytes = 8 << 20
)

// ErrBlocked is returned when the MIIT WAF (or its business rate limiter)
// rejects the request. Retrying immediately only extends the ban; callers
// should surface it to the operator and wait for Cooldown().
var ErrBlocked = errors.New("miit blocked the request (waf)")

// Config configures a Client. Zero values pick conservative defaults.
type Config struct {
	BaseURL string
	// Proxy is an optional single outbound proxy (http:// or socks5://).
	Proxy string
	// Proxies is an optional rotation pool. Any configured proxy takes
	// precedence over Proxy, and a blocked proxy is parked for WAFCooldown.
	Proxies []string
	// Interval is the minimum spacing between direct requests (default 2.7s).
	// The registry WAF bans clients that burst even a handful of requests.
	Interval time.Duration
	// ProxiedInterval is the spacing when requests leave through a proxy or a
	// rotated local IPv6 address (default 600ms).
	ProxiedInterval time.Duration
	Timeout         time.Duration
	// WAFCooldown parks a blocked egress for this long (default 5m).
	WAFCooldown time.Duration
	// CacheTTL bounds how long a successful query is reused. Zero disables
	// caching.
	CacheTTL time.Duration
	// MaxAttempts caps captcha retries per query (default 8).
	MaxAttempts int
	// UseLocalIPv6 rotates over the host's global IPv6 addresses. Disabled by
	// default because most deployments do not have a usable pool.
	UseLocalIPv6 bool
}

// ServiceType is the MIIT filing category.
type ServiceType int

const (
	ServiceWeb      ServiceType = 1 // 网站
	ServiceApp      ServiceType = 6 // APP
	ServiceMiniApp  ServiceType = 7 // 小程序
	ServiceQuickApp ServiceType = 8 // 快应用
)

// ParseServiceType accepts the console's short names (web|app|mapp|kapp).
func ParseServiceType(name string) (ServiceType, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "web", "website":
		return ServiceWeb, nil
	case "app":
		return ServiceApp, nil
	case "mapp", "mini", "miniapp":
		return ServiceMiniApp, nil
	case "kapp", "quick", "quickapp":
		return ServiceQuickApp, nil
	}
	return 0, fmt.Errorf("unsupported icp query type %q", name)
}

func (s ServiceType) String() string {
	switch s {
	case ServiceApp:
		return "app"
	case ServiceMiniApp:
		return "mapp"
	case ServiceQuickApp:
		return "kapp"
	default:
		return "web"
	}
}

// Record is one normalized ICP filing row.
type Record struct {
	Domain           string         `json:"domain"`
	ServiceName      string         `json:"service_name,omitempty"`
	PackageName      string         `json:"package_name,omitempty"`
	Version          string         `json:"version,omitempty"`
	AppName          string         `json:"app_name,omitempty"`
	UnitName         string         `json:"unit_name,omitempty"`
	NatureName       string         `json:"nature_name,omitempty"`
	MainLicence      string         `json:"main_licence,omitempty"`
	ServiceLicence   string         `json:"service_licence,omitempty"`
	ContentTypeName  string         `json:"content_type_name,omitempty"`
	UpdateRecordTime string         `json:"update_record_time,omitempty"`
	LimitAccess      string         `json:"limit_access,omitempty"`
	Raw              map[string]any `json:"raw,omitempty"`
}

// Result is the response of one query.
type Result struct {
	Query     string    `json:"query"`
	Total     int       `json:"total"`
	Records   []Record  `json:"records"`
	FetchedAt time.Time `json:"fetched_at"`
	Cached    bool      `json:"cached"`
	Pages     int       `json:"pages,omitempty"`
}

type cacheEntry struct {
	result  *Result
	expires time.Time
}

// Client is safe for concurrent use; queries are serialized internally.
type Client struct {
	cfg   Config
	mu    sync.Mutex
	cache map[string]cacheEntry

	lastAt      time.Time
	lastEgress  egress
	token       string
	tokenExpiry time.Time
	cookie      string
	sign        string

	proxies      []string
	proxyIdx     int
	proxyBlocked map[string]time.Time
	ipv6         []net.IP
	ipv6Idx      int
	ipv6Blocked  map[string]time.Time
	directUntil  time.Time
}

// New builds a client. A nil-ish Config is valid.
func New(cfg Config) (*Client, error) {
	if cfg.BaseURL == "" {
		cfg.BaseURL = strings.TrimRight(defaultBaseURL, "/")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	if cfg.Interval <= 0 {
		cfg.Interval = defaultInterval
	}
	if cfg.ProxiedInterval <= 0 {
		cfg.ProxiedInterval = defaultProxiedIntvl
	}
	if cfg.WAFCooldown <= 0 {
		cfg.WAFCooldown = defaultWAFCooldown
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = defaultMaxAttempts
	}
	if cfg.CacheTTL == 0 {
		cfg.CacheTTL = defaultCacheTTL
	}
	proxies := make([]string, 0, len(cfg.Proxies)+1)
	for _, raw := range append([]string{cfg.Proxy}, cfg.Proxies...) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		pu, err := url.Parse(raw)
		if err != nil || pu.Scheme == "" || pu.Host == "" {
			return nil, fmt.Errorf("invalid icp proxy %q", raw)
		}
		proxies = append(proxies, pu.String())
	}
	c := &Client{
		cfg:          cfg,
		cache:        make(map[string]cacheEntry),
		proxies:      proxies,
		proxyBlocked: make(map[string]time.Time),
		ipv6Blocked:  make(map[string]time.Time),
	}
	if cfg.UseLocalIPv6 {
		c.ipv6 = localIPv6Addrs()
	}
	return c, nil
}

// NormalizeKeyword turns an asset value (URL, host, domain) into the registry
// query string.
func NormalizeKeyword(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return ""
	}
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.Index(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	if h, _, ok := strings.Cut(s, ":"); ok && strings.Count(s, ":") == 1 {
		s = h
	}
	return strings.TrimSuffix(s, ".")
}

// Cooldown reports how long the caller should wait before trying again. Zero
// means no active block is known.
func (c *Client) Cooldown() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	var until time.Time
	if c.directUntil.After(now) {
		until = c.directUntil
	}
	for _, t := range c.proxyBlocked {
		if t.After(now) && t.After(until) {
			until = t
		}
	}
	for _, t := range c.ipv6Blocked {
		if t.After(now) && t.After(until) {
			until = t
		}
	}
	if until.IsZero() {
		return 0
	}
	return time.Until(until)
}

// Query looks up ICP filings for a domain or entity name.
func (c *Client) Query(ctx context.Context, keyword string) (*Result, error) {
	keyword = NormalizeKeyword(keyword)
	if keyword == "" {
		return nil, errors.New("icp query is empty")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cached, ok := c.lookup(keyword, time.Now()); ok {
		cached.Cached = true
		return cached, nil
	}
	res, err := c.queryPage(ctx, keyword, ServiceWeb, 1, defaultPageSize)
	if err != nil {
		return nil, err
	}
	c.store(keyword, res)
	return res, nil
}

// QueryPageType fetches one page of a given filing category.
func (c *Client) QueryPageType(ctx context.Context, keyword string, st ServiceType, pageNum, pageSize int) (*Result, error) {
	keyword = normalizeQueryForType(keyword, st)
	if keyword == "" {
		return nil, errors.New("icp query is empty")
	}
	if pageNum < 1 {
		pageNum = 1
	}
	if pageSize < 1 {
		pageSize = defaultPageSize
	}
	if pageSize > 26 {
		pageSize = 26
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.queryPage(ctx, keyword, st, pageNum, pageSize)
}

func normalizeQueryForType(raw string, st ServiceType) string {
	raw = strings.TrimSpace(raw)
	if st == ServiceWeb {
		return NormalizeKeyword(raw)
	}
	return raw
}

// QueryPage fetches one page without using or filling the result cache.
// pageNum starts at 1; pageSize is capped by the upstream API at 26.
func (c *Client) QueryPage(ctx context.Context, keyword string, pageNum, pageSize int) (*Result, error) {
	keyword = NormalizeKeyword(keyword)
	if keyword == "" {
		return nil, errors.New("icp query is empty")
	}
	if pageNum < 1 {
		pageNum = 1
	}
	if pageSize < 1 {
		pageSize = defaultPageSize
	}
	if pageSize > 26 {
		pageSize = 26
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.queryPage(ctx, keyword, ServiceWeb, pageNum, pageSize)
}

// QueryAll fetches up to maxPages pages. The registry requires a fresh slider
// challenge for every page, so this is deliberately bounded; a failed later
// page keeps the pages already collected instead of discarding them.
func (c *Client) QueryAll(ctx context.Context, keyword string, maxPages int) (*Result, error) {
	return c.QueryAllType(ctx, keyword, ServiceWeb, maxPages)
}

// QueryAllType is QueryAll for a specific filing category. APP/小程序/快应用
// rows are enriched with their detail endpoint (bounded by the page size) so
// the console shows package/version/company fields.
func (c *Client) QueryAllType(ctx context.Context, keyword string, st ServiceType, maxPages int) (*Result, error) {
	keyword = normalizeQueryForType(keyword, st)
	if keyword == "" {
		return nil, errors.New("icp query is empty")
	}
	if maxPages <= 0 {
		maxPages = 10
	}
	const pageSize = 26
	c.mu.Lock()
	defer c.mu.Unlock()

	first, err := c.queryPage(ctx, keyword, st, 1, pageSize)
	if err != nil {
		return nil, err
	}
	out := *first
	out.Pages = 1
	totalPages := (first.Total + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}
	if totalPages > maxPages {
		totalPages = maxPages
	}
	for page := 2; page <= totalPages; page++ {
		res, err := c.queryPage(ctx, keyword, st, page, pageSize)
		if err != nil {
			// Partial collection is still useful; stop before a block can
			// turn into a longer ban.
			break
		}
		out.Records = append(out.Records, res.Records...)
		out.Pages = page
		if len(res.Records) < pageSize {
			break
		}
	}
	out.Total = len(out.Records)
	if first.Total > out.Total {
		out.Total = first.Total
	}
	return &out, nil
}

func (c *Client) lookup(key string, now time.Time) (*Result, bool) {
	if c.cfg.CacheTTL <= 0 {
		return nil, false
	}
	entry, ok := c.cache[key]
	if !ok || now.After(entry.expires) {
		return nil, false
	}
	copied := *entry.result
	copied.Records = append([]Record(nil), entry.result.Records...)
	return &copied, true
}

func (c *Client) store(key string, res *Result) {
	if c.cfg.CacheTTL <= 0 {
		return
	}
	if len(c.cache) >= defaultCacheSize {
		for k := range c.cache {
			delete(c.cache, k)
			break
		}
	}
	copyRes := *res
	copyRes.Records = append([]Record(nil), res.Records...)
	c.cache[key] = cacheEntry{result: &copyRes, expires: time.Now().Add(c.cfg.CacheTTL)}
}

func (c *Client) queryPage(ctx context.Context, keyword string, st ServiceType, pageNum, pageSize int) (*Result, error) {
	var lastErr error
	for attempt := 0; attempt < c.cfg.MaxAttempts; attempt++ {
		if attempt > 0 {
			if err := sleepCtx(ctx, captchaBackoff(attempt)); err != nil {
				return nil, err
			}
		}
		if err := c.checkCooldown(); err != nil {
			return nil, err
		}
		token, err := c.auth(ctx)
		if err != nil {
			lastErr = err
			// A stale token is the one auth failure worth retrying.
			c.token = ""
			if !c.canContinue(err) || ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		uuid, imageErr := c.fetchCaptcha(ctx, token)
		if imageErr != nil {
			lastErr = imageErr
			if !c.canContinue(imageErr) || ctx.Err() != nil {
				return nil, imageErr
			}
			continue
		}
		list, total, err := c.queryByCondition(ctx, token, uuid, keyword, st, pageNum, pageSize)
		if err != nil {
			lastErr = err
			if !c.canContinue(err) || ctx.Err() != nil {
				return nil, err
			}
			// Force a fresh token: a rejected sign can also mean an expired
			// token on the next call.
			c.token = ""
			continue
		}
		if st != ServiceWeb && len(list) > 0 {
			c.enrichAppDetails(ctx, token, uuid, st, list)
		}
		out := &Result{
			Query:     keyword,
			Total:     total,
			Records:   make([]Record, 0, len(list)),
			FetchedAt: time.Now().UTC(),
		}
		for _, item := range list {
			out.Records = append(out.Records, normalizeRecord(item))
		}
		return out, nil
	}
	if lastErr == nil {
		lastErr = errors.New("icp query failed")
	}
	return nil, fmt.Errorf("icp query failed after %d attempts: %w", c.cfg.MaxAttempts, lastErr)
}

func captchaBackoff(attempt int) time.Duration {
	// Small extra delay on top of the normal request interval; keeps a run of
	// failed slider submissions from looking like a burst.
	d := time.Duration(attempt) * 400 * time.Millisecond
	if d > 3*time.Second {
		return 3 * time.Second
	}
	return d + time.Duration(mrand.IntN(200))*time.Millisecond
}

func (c *Client) checkCooldown() error {
	now := time.Now()
	if c.directUntil.After(now) && len(c.healthyProxies(now)) == 0 && len(c.healthyIPv6(now)) == 0 {
		return fmt.Errorf("%w: cooling down for %s", ErrBlocked, time.Until(c.directUntil).Round(time.Second))
	}
	return nil
}

// canContinue decides whether an ErrBlocked failure is worth another attempt:
// only when another egress (proxy, IPv6 or a still-healthy direct path) can
// carry it. Non-block errors are always retried within MaxAttempts.
func (c *Client) canContinue(err error) bool {
	if !errors.Is(err, ErrBlocked) {
		return true
	}
	now := time.Now()
	if len(c.healthyProxies(now)) > 0 || len(c.healthyIPv6(now)) > 0 {
		return true
	}
	return !c.directUntil.After(now)
}

func (c *Client) auth(ctx context.Context) (string, error) {
	if c.token != "" && time.Now().Before(c.tokenExpiry.Add(-30*time.Second)) {
		return c.token, nil
	}
	ts := time.Now().UnixMilli()
	sum := md5.Sum([]byte("testtest" + strconv.FormatInt(ts, 10)))
	form := url.Values{}
	form.Set("authKey", hex.EncodeToString(sum[:]))
	form.Set("timeStamp", strconv.FormatInt(ts, 10))
	body, err := c.postForm(ctx, "/auth", form)
	if err != nil {
		return "", err
	}
	var resp struct {
		Success bool   `json:"success"`
		Msg     string `json:"msg"`
		Params  struct {
			Bussiness string      `json:"bussiness"`
			Expire    json.Number `json:"expire"`
		} `json:"params"`
	}
	if err := json.Unmarshal(body, &resp); err != nil || resp.Params.Bussiness == "" {
		return "", fmt.Errorf("icp auth: unexpected response")
	}
	expire := int64(300000)
	if n, err := resp.Params.Expire.Int64(); err == nil && n > 0 {
		expire = n
	}
	c.token = resp.Params.Bussiness
	c.tokenExpiry = time.Now().Add(time.Duration(expire) * time.Millisecond)
	return c.token, nil
}

type captcha struct {
	UUID       string          `json:"uuid"`
	BigImage   string          `json:"bigImage"`
	SmallImage string          `json:"smallImage"`
	Params     json.RawMessage `json:"params"`
}

// fetchCaptcha requests a slider pair, solves it, and returns the uuid that
// the final query must echo together with the sign received on success.
func (c *Client) fetchCaptcha(ctx context.Context, token string) (string, error) {
	payload := []byte(`{"clientUid":"point-` + randomUUID() + `"}`)
	body, err := c.postJSON(ctx, "/image/getCheckImagePoint", payload, captchaHeaders(token))
	if err != nil {
		return "", err
	}
	var resp struct {
		Success bool    `json:"success"`
		Msg     string  `json:"msg"`
		Params  captcha `json:"params"`
	}
	if err := json.Unmarshal(body, &resp); err != nil || resp.Params.UUID == "" {
		return "", fmt.Errorf("icp captcha: unexpected response")
	}
	offset, err := SolveSlider(resp.Params.SmallImage, resp.Params.BigImage)
	if err != nil {
		return "", fmt.Errorf("icp captcha: %w", err)
	}
	check, _ := json.Marshal(map[string]string{"key": resp.Params.UUID, "value": strconv.Itoa(offset)})
	body, err = c.postJSON(ctx, "/image/checkImage", check, captchaHeaders(token))
	if err != nil {
		return "", err
	}
	var checked struct {
		Success bool            `json:"success"`
		Msg     string          `json:"msg"`
		Params  json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(body, &checked); err != nil {
		return "", fmt.Errorf("icp captcha: unexpected check response")
	}
	if !checked.Success {
		if checked.Msg == "" {
			checked.Msg = "slider rejected"
		}
		return "", fmt.Errorf("icp captcha: %s", checked.Msg)
	}
	// params is the per-query sign (a quoted string in the upstream API).
	var sign string
	if err := json.Unmarshal(checked.Params, &sign); err != nil {
		sign = strings.Trim(string(checked.Params), `"`)
	}
	c.sign = sign
	return resp.Params.UUID, nil
}

func (c *Client) queryByCondition(ctx context.Context, token, uuid, keyword string, st ServiceType, pageNum, pageSize int) ([]map[string]any, int, error) {
	if pageNum < 1 {
		pageNum = 1
	}
	if pageSize < 1 || pageSize > 26 {
		pageSize = 26
	}
	payload, _ := json.Marshal(map[string]any{
		"pageNum":     strconv.Itoa(pageNum),
		"pageSize":    strconv.Itoa(pageSize),
		"unitName":    keyword,
		"serviceType": int(st),
	})
	headers := captchaHeaders(token)
	headers.Set("uuid", uuid)
	headers.Set("sign", c.sign)
	body, err := c.postJSON(ctx, "/icpAbbreviateInfo/queryByCondition", payload, headers)
	if err != nil {
		return nil, 0, err
	}
	var resp struct {
		Success bool   `json:"success"`
		Code    int    `json:"code"`
		Msg     string `json:"msg"`
		Params  struct {
			Total int              `json:"total"`
			List  []map[string]any `json:"list"`
		} `json:"params"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, 0, fmt.Errorf("icp query: unexpected response: %w", err)
	}
	if !resp.Success {
		if isRateLimitMessage(resp.Msg) {
			c.trip()
			return nil, 0, fmt.Errorf("%w: %s", ErrBlocked, resp.Msg)
		}
		if resp.Msg == "" {
			resp.Msg = "empty response"
		}
		return nil, 0, fmt.Errorf("icp query: %s", resp.Msg)
	}
	total := resp.Params.Total
	if total == 0 {
		total = len(resp.Params.List)
	}
	return resp.Params.List, total, nil
}

// enrichAppDetails fills APP/小程序/快应用 rows from the detail endpoint.
// The list API only returns the filing header; package/version/company live
// behind one request per row, so this is best-effort and stops on a WAF block.
func (c *Client) enrichAppDetails(ctx context.Context, token, uuid string, st ServiceType, list []map[string]any) {
	for _, item := range list {
		if ctx.Err() != nil {
			return
		}
		dataID := firstString(item, "dataId", "dataID", "id")
		if dataID == "" {
			continue
		}
		payload, _ := json.Marshal(map[string]any{"dataId": dataID, "serviceType": int(st)})
		headers := captchaHeaders(token)
		headers.Set("uuid", uuid)
		headers.Set("sign", c.sign)
		body, err := c.postJSON(ctx, "/icpAbbreviateInfo/queryDetailByAppAndMiniId", payload, headers)
		if err != nil {
			if errors.Is(err, ErrBlocked) {
				return
			}
			continue
		}
		var resp struct {
			Success bool           `json:"success"`
			Msg     string         `json:"msg"`
			Params  map[string]any `json:"params"`
		}
		if err := json.Unmarshal(body, &resp); err != nil || !resp.Success {
			continue
		}
		for k, v := range resp.Params {
			if _, exists := item[k]; !exists || item[k] == nil || item[k] == "" {
				item[k] = v
			}
		}
	}
}

func captchaHeaders(token string) http.Header {
	h := http.Header{}
	h.Set("User-Agent", userAgent)
	h.Set("Accept", "application/json, text/plain, */*")
	h.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	h.Set("Origin", "https://beian.miit.gov.cn")
	h.Set("Referer", "https://beian.miit.gov.cn/")
	h.Set("Content-Type", "application/json")
	h.Set("token", token)
	return h
}

func (c *Client) postForm(ctx context.Context, path string, form url.Values) ([]byte, error) {
	h := http.Header{}
	h.Set("User-Agent", userAgent)
	h.Set("Accept", "application/json, text/plain, */*")
	h.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	h.Set("Origin", "https://beian.miit.gov.cn")
	h.Set("Referer", "https://beian.miit.gov.cn/")
	h.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(ctx, http.MethodPost, path, []byte(form.Encode()), h)
}

func (c *Client) postJSON(ctx context.Context, path string, payload []byte, headers http.Header) ([]byte, error) {
	return c.do(ctx, http.MethodPost, path, payload, headers)
}

func (c *Client) do(ctx context.Context, method, path string, payload []byte, headers http.Header) ([]byte, error) {
	e, err := c.pickEgress(time.Now())
	if err != nil {
		return nil, err
	}
	if err := c.wait(ctx, e); err != nil {
		return nil, err
	}
	c.lastEgress = e
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	for k, values := range headers {
		for _, v := range values {
			req.Header.Add(k, v)
		}
	}
	if c.cookie == "" {
		c.cookie = randomHex(16)
	}
	req.Header.Set("Cookie", "__jsluid_s="+c.cookie)

	resp, err := c.httpClient(e).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, requestBodyLimitBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests || isBlocked(body) {
		c.markBlocked(e)
		return nil, ErrBlocked
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("icp http %d", resp.StatusCode)
	}
	return body, nil
}

// trip parks the egress used by the most recent request. Business-level
// rate-limit JSON responses do not carry an HTTP error code, so this is the
// only way to attribute them.
func (c *Client) trip() {
	c.markBlocked(c.lastEgress)
}

func (c *Client) wait(ctx context.Context, e egress) error {
	interval := c.cfg.Interval
	if !e.direct() {
		interval = c.cfg.ProxiedInterval
	}
	// 0–15% upward jitter so retries never line up on a fixed cadence; never
	// shorten the configured floor.
	interval += time.Duration(mrand.Float64() * 0.15 * float64(interval))
	if !c.lastAt.IsZero() {
		if d := interval - time.Since(c.lastAt); d > 0 {
			if err := sleepCtx(ctx, d); err != nil {
				return err
			}
		}
	}
	c.lastAt = time.Now()
	return nil
}

func (c *Client) pickEgress(now time.Time) (egress, error) {
	for _, p := range c.healthyProxies(now) {
		return egress{proxy: p}, nil
	}
	for _, ip := range c.healthyIPv6(now) {
		return egress{ip: ip}, nil
	}
	if c.directUntil.After(now) {
		return egress{}, fmt.Errorf("%w: cooling down for %s", ErrBlocked, time.Until(c.directUntil).Round(time.Second))
	}
	return egress{}, nil
}

func (c *Client) healthyProxies(now time.Time) []string {
	out := make([]string, 0, len(c.proxies))
	for i := 0; i < len(c.proxies); i++ {
		idx := (c.proxyIdx + i) % len(c.proxies)
		p := c.proxies[idx]
		if until, blocked := c.proxyBlocked[p]; blocked && until.After(now) {
			continue
		}
		out = append(out, p)
	}
	if len(out) > 0 {
		c.proxyIdx = (c.proxyIdx + 1) % len(c.proxies)
	}
	return out
}

func (c *Client) healthyIPv6(now time.Time) []net.IP {
	out := make([]net.IP, 0, len(c.ipv6))
	for i := 0; i < len(c.ipv6); i++ {
		idx := (c.ipv6Idx + i) % len(c.ipv6)
		ip := c.ipv6[idx]
		if until, blocked := c.ipv6Blocked[ip.String()]; blocked && until.After(now) {
			continue
		}
		out = append(out, ip)
	}
	if len(out) > 0 {
		c.ipv6Idx = (c.ipv6Idx + 1) % len(c.ipv6)
	}
	return out
}

func (c *Client) markBlocked(e egress) {
	until := time.Now().Add(c.cfg.WAFCooldown)
	switch {
	case e.proxy != "":
		c.proxyBlocked[e.proxy] = until
	case e.ip != nil:
		c.ipv6Blocked[e.ip.String()] = until
	default:
		c.directUntil = until
	}
}

type egress struct {
	proxy string
	ip    net.IP
}

func (e egress) direct() bool { return e.proxy == "" && e.ip == nil }

func (c *Client) httpClient(e egress) *http.Client {
	transport := &http.Transport{
		MaxIdleConns:          4,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: c.cfg.Timeout,
	}
	switch {
	case e.proxy != "":
		pu, _ := url.Parse(e.proxy)
		transport.Proxy = http.ProxyURL(pu)
	case e.ip != nil:
		dialer := &net.Dialer{
			Timeout:   15 * time.Second,
			LocalAddr: &net.TCPAddr{IP: e.ip},
		}
		transport.DialContext = dialer.DialContext
	default:
		transport.Proxy = http.ProxyFromEnvironment
	}
	return &http.Client{Timeout: c.cfg.Timeout, Transport: transport}
}

func localIPv6Addrs() []net.IP {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []net.IP
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := ipnet.IP
		if ip.To4() != nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsPrivate() {
			continue
		}
		if ip.IsGlobalUnicast() {
			out = append(out, ip)
		}
	}
	return out
}

func isBlocked(body []byte) bool {
	return bytes.Contains(body, []byte("创宇盾")) ||
		bytes.Contains(body, []byte("疑似黑客")) ||
		bytes.Contains(body, []byte("error_403_type"))
}

func isRateLimitMessage(msg string) bool {
	for _, hint := range []string{"频次过高", "访问频繁", "稍后再试", "请求过快", "操作频繁", "访问过于频繁"} {
		if strings.Contains(msg, hint) {
			return true
		}
	}
	return false
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := crand.Read(b); err != nil {
		return strings.Repeat("0", n*2)
	}
	return hex.EncodeToString(b)
}

func randomUUID() string {
	b := make([]byte, 16)
	_, _ = crand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func normalizeRecord(raw map[string]any) Record {
	return Record{
		Domain:           firstString(raw, "domain", "domainName"),
		ServiceName:      firstString(raw, "serviceName", "websiteName"),
		PackageName:      firstString(raw, "packageName", "package"),
		Version:          firstString(raw, "version", "versionName"),
		AppName:          firstString(raw, "appName", "serviceName"),
		UnitName:         firstString(raw, "unitName", "companyName"),
		NatureName:       firstString(raw, "natureName"),
		MainLicence:      firstString(raw, "mainLicence", "liscense"),
		ServiceLicence:   firstString(raw, "serviceLicence", "serviceFilingNumber"),
		ContentTypeName:  firstString(raw, "contentTypeName"),
		UpdateRecordTime: firstString(raw, "updateRecordTime", "examineDate"),
		LimitAccess:      firstString(raw, "limitAccess"),
		Raw:              raw,
	}
}

func firstString(raw map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := raw[k]; ok {
			switch t := v.(type) {
			case string:
				if t != "" {
					return t
				}
			case json.Number:
				return t.String()
			case float64:
				return strconv.FormatFloat(t, 'f', -1, 64)
			}
		}
	}
	return ""
}
