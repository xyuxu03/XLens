package capability

import (
	"sort"
	"strings"
)

// HeaderPairs renders an auth header map as "Key: Value" strings, sorted for
// deterministic order. Engines that take a header list (katana/httpx/nuclei
// -H) consume this; the Cookie value is passed as a normal header entry.
func HeaderPairs(headers map[string]string) []string {
	if len(headers) == 0 {
		return nil
	}
	keys := make([]string, 0, len(headers))
	for k := range headers {
		if k = strings.TrimSpace(k); k != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if v := strings.TrimSpace(headers[k]); v != "" {
			out = append(out, k+": "+v)
		}
	}
	return out
}
