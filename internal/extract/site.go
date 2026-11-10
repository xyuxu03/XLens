package extract

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// Site discovery bounds. A public site can ship hundreds of chunks; the goal
// is representative JS/API surface, not downloading a CDN.
const (
	DefaultMaxScriptsPerSite = 50
	maxInlineJSBytes         = 512 << 10
)

// DiscoverSiteRecords fetches each live web root, parses its HTML, and
// returns:
//   - one page record (so form/response extractors can mine it), with inline
//     <script> bodies attached as InlineJS;
//   - one record per same/foreign-origin script URL (so JS, secret and domain
//     extractors fetch the bundles).
//
// This is the ARL WebInfoHunter-equivalent input path: extraction no longer
// depends on katana having crawled the page or its JS first.
func DiscoverSiteRecords(ctx context.Context, client *http.Client, sites []string, maxScripts int) []Record {
	if maxScripts <= 0 {
		maxScripts = DefaultMaxScriptsPerSite
	}
	seenPage := map[string]bool{}
	var out []Record
	for _, raw := range sites {
		if ctx.Err() != nil {
			break
		}
		site := normalizeSite(raw)
		if site == "" || seenPage[site] {
			continue
		}
		seenPage[site] = true
		body, ctype, ok := fetch(ctx, client, site)
		if !ok {
			continue
		}
		if ctype != "" && !strings.Contains(strings.ToLower(ctype), "html") &&
			!strings.Contains(strings.ToLower(string(body)), "<html") &&
			!strings.Contains(strings.ToLower(string(body)), "<script") {
			continue
		}
		page, scripts := parsePageScripts(site, string(body), maxScripts)
		out = append(out, page)
		out = append(out, scripts...)
	}
	return out
}

func normalizeSite(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	u.Fragment = ""
	return u.String()
}

func parsePageScripts(pageURL, page string, maxScripts int) (Record, []Record) {
	pageRec := Record{URL: pageURL, Method: http.MethodGet, StatusCode: http.StatusOK}
	var scripts []Record
	seenScript := map[string]bool{}

	z := html.NewTokenizer(strings.NewReader(page))
	inScript := false
	var src string
	var inline strings.Builder

	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		switch tt {
		case html.StartTagToken:
			name, hasAttr := z.TagName()
			if string(name) != "script" {
				continue
			}
			inScript = true
			src = ""
			inline.Reset()
			for hasAttr {
				var k, v []byte
				k, v, hasAttr = z.TagAttr()
				if strings.EqualFold(string(k), "src") {
					src = strings.TrimSpace(string(v))
				}
			}
		case html.TextToken:
			if inScript && inline.Len() < maxInlineJSBytes {
				_, _ = inline.Write(z.Text())
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if string(name) != "script" || !inScript {
				continue
			}
			inScript = false
			if src != "" {
				if u := resolveScriptURL(pageURL, src); u != "" && !seenScript[u] && len(scripts) < maxScripts {
					seenScript[u] = true
					scripts = append(scripts, Record{URL: u, Method: http.MethodGet, StatusCode: http.StatusOK})
				}
				continue
			}
			if text := strings.TrimSpace(inline.String()); text != "" {
				pageRec.InlineJS = append(pageRec.InlineJS, text)
			}
		}
	}
	return pageRec, scripts
}

func resolveScriptURL(pageURL, src string) string {
	base, err := url.Parse(pageURL)
	if err != nil {
		return ""
	}
	ref, err := url.Parse(strings.TrimSpace(src))
	if err != nil {
		return ""
	}
	u := base.ResolveReference(ref)
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	u.Fragment = ""
	return u.String()
}
