// Announced-prefix data source for ResolveASN. Team Cymru's as<ASN>.asn.
// cymru.com TXT record carries Org/Country/Registry metadata but NO prefix
// list, which used to leave ResolveASN with empty Prefixes and made
// service/scan's expandASNs silently expand an AS-number target into zero
// CIDRs. The RIPEstat data API (https://stat.ripe.net/data/announced-prefixes)
// is a fixed, keyless public HTTPS source for exactly that list; this file
// fetches and validates it. It is a plain data-plane query: no project scope,
// guard proxy or scan policy is involved (none of those exist at adapter
// construction time, and the capability contract has no proxy field).
package asn

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// defaultPrefixSourceURL is the fixed public data source. It is deliberately
// a constant of the product, not a per-scan knob: expanding an AS into its
// announced space must behave the same for every scan.
const defaultPrefixSourceURL = "https://stat.ripe.net/data/announced-prefixes/data.json"

const (
	defaultHTTPTimeout    = 15 * time.Second
	maxPrefixResponseBody = 4 << 20 // 4 MiB — a few thousand announced prefixes at most
	userAgent             = "xlens-asn/1.0"
)

// newPrefixFetcher builds the announced-prefixes fetch function from the
// config: the fixed RIPEstat endpoint unless overridden (tests / self-hosted
// mirrors), a direct HTTP client with the configured timeout unless a client
// was injected.
func newPrefixFetcher(cfg Config) func(ctx context.Context, asn uint32) ([]string, error) {
	source := cfg.PrefixSourceURL
	if source == "" {
		source = defaultPrefixSourceURL
	}
	client := cfg.HTTPClient
	if client == nil {
		timeout := cfg.HTTPTimeout
		if timeout <= 0 {
			timeout = defaultHTTPTimeout
		}
		client = &http.Client{Timeout: timeout}
	}
	return func(ctx context.Context, asn uint32) ([]string, error) {
		return fetchAnnouncedPrefixes(ctx, client, source, asn)
	}
}

// fetchAnnouncedPrefixes queries the data source and returns the AS's
// announced prefixes as normalized, stably de-duplicated CIDR strings.
// HTTP status, JSON envelope and every prefix are validated; an empty or
// unparsable result is an error, never a silent empty success.
func fetchAnnouncedPrefixes(ctx context.Context, client *http.Client, source string, asn uint32) ([]string, error) {
	u := source + "?resource=" + url.QueryEscape("AS"+strconv.FormatUint(uint64(asn), 10)) + "&sourceapp=xlens"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("build announced-prefixes request for AS%d: %w", asn, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch announced prefixes for AS%d: %w", asn, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch announced prefixes for AS%d: %s returned HTTP %d", asn, source, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPrefixResponseBody+1))
	if err != nil {
		return nil, fmt.Errorf("read announced prefixes for AS%d: %w", asn, err)
	}
	if len(body) > maxPrefixResponseBody {
		return nil, fmt.Errorf("announced prefixes for AS%d exceed %d bytes", asn, int64(maxPrefixResponseBody))
	}
	return parseAnnouncedPrefixes(asn, body)
}

// announcedPrefixesEnvelope is the RIPEstat data-api response shape; only
// the fields this adapter consumes are decoded.
type announcedPrefixesEnvelope struct {
	Status string `json:"status"`
	Data   struct {
		AnnouncedPrefixes []struct {
			Prefix string `json:"prefix"`
		} `json:"announced_prefixes"`
	} `json:"data"`
}

// parseAnnouncedPrefixes validates the envelope and the prefix entries.
// Malformed entries are skipped (a bad record must never fabricate a scan
// target); a result with zero valid prefixes is an error so callers never
// mistake "source answered" for "the AS announces nothing useful".
func parseAnnouncedPrefixes(asn uint32, body []byte) ([]string, error) {
	var env announcedPrefixesEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("decode announced prefixes for AS%d: %w", asn, err)
	}
	if strings.TrimSpace(env.Status) != "ok" {
		return nil, fmt.Errorf("announced prefixes for AS%d: data source status %q", asn, env.Status)
	}
	seen := make(map[string]struct{}, len(env.Data.AnnouncedPrefixes))
	out := make([]string, 0, len(env.Data.AnnouncedPrefixes))
	for _, item := range env.Data.AnnouncedPrefixes {
		p := strings.TrimSpace(item.Prefix)
		if p == "" {
			continue
		}
		// Validate only — the announced prefix is kept exactly as the source
		// reported it (no masking, no re-derivation); a malformed entry never
		// fabricates a scan target.
		if _, err := netip.ParsePrefix(p); err != nil {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("announced prefixes for AS%d: empty or unparsable result", asn)
	}
	sort.Strings(out)
	return out, nil
}
