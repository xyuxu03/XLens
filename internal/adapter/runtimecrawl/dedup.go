package runtimecrawl

import (
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// The execution-side dedup collapses traffic that differs only in volatile
// values: /user/7 and /user/9 are the same endpoint surface, and ?page=1 /
// ?page=30 must not explode the budget. The collapse is INTERNAL ONLY —
// emitted CrawlResults always carry the real observed URL, and the first
// observed variant becomes the representative.
var (
	numLike  = regexp.MustCompile(`^[0-9]+$`)
	uuidLike = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	longHex  = regexp.MustCompile(`^[0-9a-fA-F]{16,}$`)
)

// pathTemplate replaces volatile path segments with stable tokens. Purely
// numeric segments, UUIDs and long hex strings (asset hashes, cache busters)
// are the only classes collapsed; names like /users/alice stay literal.
func pathTemplate(path string) string {
	if path == "" || !strings.Contains(path, "/") {
		return path
	}
	parts := strings.Split(path, "/")
	for i, part := range parts {
		switch {
		case numLike.MatchString(part):
			parts[i] = "$n"
		case uuidLike.MatchString(part):
			parts[i] = "$id"
		case longHex.MatchString(part):
			parts[i] = "$h"
		}
	}
	return strings.Join(parts, "/")
}

// paramKeySet returns the sorted unique parameter NAMES of a query string or
// form body. Values are never part of the key.
func paramKeySet(values url.Values) []string {
	if len(values) == 0 {
		return nil
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		if k = strings.TrimSpace(k); k != "" {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	sort.Strings(keys)
	deduped := keys[:0]
	for i, k := range keys {
		if i == 0 || k != keys[i-1] {
			deduped = append(deduped, k)
		}
	}
	if len(deduped) == 0 {
		return nil
	}
	return deduped
}

// bodyParamKeys extracts parameter NAMES from a request body without ever
// retaining the body or its values. Only formats whose structure is both
// unambiguous and cheap are understood: form-urlencoded and top-level JSON
// objects. Anything else contributes no keys. Keys are sorted and unique.
func bodyParamKeys(contentType, body string) []string {
	if body == "" {
		return nil
	}
	mime := strings.ToLower(strings.TrimSpace(contentType))
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
	switch {
	case mime == "application/x-www-form-urlencoded" || strings.HasSuffix(mime, "+form-urlencoded"):
		values, err := url.ParseQuery(body)
		if err != nil {
			return nil
		}
		return paramKeySet(values)
	case mime == "application/json" || strings.HasSuffix(mime, "+json"):
		var top map[string]json.RawMessage
		if err := json.Unmarshal([]byte(body), &top); err != nil {
			return nil
		}
		values := make(url.Values, len(top))
		for k := range top {
			if k = strings.TrimSpace(k); k != "" {
				values[k] = nil
			}
		}
		return paramKeySet(values)
	default:
		return nil
	}
}

// Internal tag namespaces for the visit store. Visit claims and emission
// claims use separate stores so a page's own document can be both navigated
// and emitted.
const (
	tagVisit = "visit"
)

// dedupKey builds the execution-side dedup identity:
// scheme|method|host[:port]|path-template|query-keys|body-keys|tag.
// Parameter VALUES are deliberately excluded, and key ORDER is normalized,
// so the same surface observed from different code paths collapses. The
// tag is part of the key so complementary observations (a DOM link vs the
// fetched document vs the same path probed by XHR) each keep their richest
// representative instead of collapsing into one arbitrary record.
func dedupKey(method string, u *url.URL, tag string, bodyKeys []string) string {
	qk := paramKeySet(u.Query())
	bk := append([]string(nil), bodyKeys...)
	sort.Strings(bk)
	var b strings.Builder
	b.Grow(64)
	b.WriteString(strings.ToLower(u.Scheme))
	b.WriteByte('|')
	b.WriteString(strings.ToUpper(strings.TrimSpace(method)))
	b.WriteByte('|')
	b.WriteString(u.Host)
	b.WriteString(pathTemplate(u.Path))
	b.WriteString("|q=")
	for i, k := range qk {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(k)
	}
	b.WriteString("|b=")
	for i, k := range bk {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(k)
	}
	b.WriteString("|t=")
	b.WriteString(tag)
	return b.String()
}

// seenStore remembers the first-seen representative for each dedup key.
// Later requests hitting the same key are merged: they are not re-emitted,
// not re-navigated, and only counted. Memory is one entry per key.
type seenStore struct {
	mu        sync.Mutex
	represent map[string]string
	merged    map[string]int
}

func newSeenStore() *seenStore {
	return &seenStore{
		represent: make(map[string]string),
		merged:    make(map[string]int),
	}
}

// claim records observed under key. If the key was seen before, it returns
// the original representative and merged=true — the caller drops or skips
// the new variant without fabrication.
func (s *seenStore) claim(key, observed string) (representative string, merged bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rep, ok := s.represent[key]; ok {
		s.merged[key]++
		return rep, true
	}
	s.represent[key] = observed
	return observed, false
}

// mergedForKey reports how many variants were collapsed into key.
func (s *seenStore) mergedForKey(key string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.merged[key]
}

// uniqueCount reports the number of distinct keys claimed.
func (s *seenStore) uniqueCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.represent)
}
