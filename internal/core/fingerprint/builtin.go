// Package fingerprint built-in rules ported from ARL-Next's webapp.json.
//
// The unified corpus is loaded from <data>/rules/fingerprints/webapp.json at
// runtime (installed by the release rule bundle); it is no longer embedded in
// the binary. A missing file degrades to an empty built-in matcher.
package fingerprint

import (
	"encoding/json"
	"regexp"
	"strings"
	"sync"

	"github.com/cloudflare/ahocorasick"
	"github.com/xyuxu/xlens/internal/rulesdata"
)

// arlWebappJSONPath is the rule-data-relative path to the unified fingerprint
// corpus (ARL+fscan merged into one webapp.json) under fingerprints/.
const arlWebappJSONPath = "fingerprints/webapp.json"

type arlRule struct {
	HTML        []string `json:"html"`
	Title       []string `json:"title"`
	Headers     []string `json:"headers"`
	FaviconHash []int    `json:"favicon_hash"`
	Website     string   `json:"website"`
}

type patternMeta struct {
	names  []string
	strong bool
}

type builtinMatcher struct {
	body, title, headers          *ahocorasick.Matcher
	bodyMeta, titleMeta, headMeta []patternMeta
	favicon                       map[string]string
}

var (
	builtinOnce sync.Once
	builtin     *builtinMatcher
	builtinErr  error
)

// builtinLoader is the rule-data loader used to read webapp.json. Set once
// via SetRuleLoader; nil degrades to an empty built-in matcher.
var builtinLoader *rulesdata.Loader

// SetRuleLoader installs the rule-data loader for the fingerprint package.
// Called once from cmd/xlens after the data directory is resolved.
func SetRuleLoader(loader *rulesdata.Loader) {
	builtinLoader = loader
	// Reset the once so a re-init (tests) re-reads with the new loader.
	builtinOnce = sync.Once{}
}

func loadBuiltin() *builtinMatcher {
	builtinOnce.Do(func() {
		if builtinLoader == nil {
			return
		}
		data, err := builtinLoader.ReadFile(arlWebappJSONPath)
		if err != nil || data == nil {
			if err != nil {
				builtinErr = err
			}
			return
		}
		var raw map[string]arlRule
		if err := json.Unmarshal(data, &raw); err != nil {
			return
		}
		bodySet := map[string][]string{}
		titleSet := map[string][]string{}
		headSet := map[string][]string{}
		fav := map[string]string{}
		add := func(dst map[string][]string, pat, name string) {
			pat = strings.ToLower(strings.TrimSpace(pat))
			if len([]rune(pat)) < 2 {
				return
			}
			dst[pat] = append(dst[pat], name)
		}
		for name, r := range raw {
			for _, p := range r.HTML {
				add(bodySet, p, name)
			}
			for _, p := range r.Title {
				add(titleSet, p, name)
			}
			for _, p := range r.Headers {
				add(headSet, p, name)
			}
			for _, h := range r.FaviconHash {
				fav[itoa(h)] = name
			}
		}
		build := func(set map[string][]string) (*ahocorasick.Matcher, []patternMeta) {
			dict := make([]string, 0, len(set))
			metas := make([]patternMeta, 0, len(set))
			for p, ns := range set {
				dict = append(dict, p)
				metas = append(metas, patternMeta{names: ns, strong: strongPattern(p)})
			}
			return ahocorasick.NewStringMatcher(dict), metas
		}
		bm, bmeta := build(bodySet)
		tm, tmeta := build(titleSet)
		hm, hmeta := build(headSet)
		builtin = &builtinMatcher{body: bm, bodyMeta: bmeta, title: tm, titleMeta: tmeta, headers: hm, headMeta: hmeta, favicon: fav}
	})
	return builtin
}

// strongPattern rejects short generic words like Turbo/Pico/Hue that make
// ARL's raw webapp.json noisy. Paths, assignments, quotes and longer
// vendor-specific strings are high-confidence.
func strongPattern(pat string) bool {
	runes := []rune(pat)
	if len(runes) >= 4 && !isASCIIWord(pat) {
		return true
	}
	for _, marker := range []string{"/", "=", "(", ")", "_", "<!--", "var ", "@", ":", ".php", ".aspx", ".jsp"} {
		if strings.Contains(pat, marker) {
			return true
		}
	}
	return false
}

func isASCIIWord(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

type evidence struct {
	count  int
	strong bool
}

func matchSet(m *ahocorasick.Matcher, metas []patternMeta, text string, fieldStrong bool, out map[string]*evidence) {
	if m == nil || text == "" {
		return
	}
	for _, idx := range m.Match([]byte(strings.ToLower(text))) {
		if idx < 0 || idx >= len(metas) {
			continue
		}
		meta := metas[idx]
		for _, name := range meta.names {
			e := out[name]
			if e == nil {
				e = &evidence{}
				out[name] = e
			}
			e.count++
			if meta.strong || fieldStrong {
				e.strong = true
			}
		}
	}
}

// MatchBuiltinAttrs matches the unified fingerprint corpus (ARL+fscan merged
// into one webapp.json) against http_probe attrs.
func MatchBuiltinAttrs(attrs map[string]any) []string {
	return matchFscan(attrs)
}

var titleRE = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// MatchBuiltinHTML matches body/title rules against browser-rendered HTML.
func MatchBuiltinHTML(html string) []string {
	return matchFscanHTML(html)
}

func collect(ev map[string]*evidence) []string {
	out := make([]string, 0, len(ev))
	for name, e := range ev {
		// Only high-confidence evidence survives. Generic body words no
		// longer create technology assets.
		if !e.strong {
			continue
		}
		out = append(out, name)
	}
	return dedupe(out)
}

func dedupe(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := in[:0]
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
