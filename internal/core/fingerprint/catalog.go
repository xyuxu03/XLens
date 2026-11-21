// Package fingerprint exposes the embedded rule corpora (ARL webapp.json and
// the normalized fscan dataset) as a browsable catalog. Matching stays in
// builtin.go/fscan.go; this file only flattens the corpora for the read-only
// "fingerprint library" view in the console.
package fingerprint

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// CatalogRule is one flattened built-in pattern. Field is a match-field
// constant (or "favicon"); Regex reports whether Pattern is a regular
// expression.
type CatalogRule struct {
	Name    string `json:"name"`
	Field   string `json:"field"`
	Pattern string `json:"pattern"`
	Regex   bool   `json:"regex"`
}

var (
	catalogOnce  sync.Once
	catalogRules []CatalogRule
)

// Catalog returns the deduplicated built-in rule set (same name, field and
// pattern collapse to one entry) sorted by name, field and pattern. The slice
// must not be modified.
func Catalog() []CatalogRule {
	catalogOnce.Do(buildCatalog)
	return catalogRules
}

func buildCatalog() {
	seen := make(map[string]struct{})
	add := func(rule CatalogRule) {
		rule.Name = strings.TrimSpace(rule.Name)
		rule.Pattern = strings.TrimSpace(rule.Pattern)
		if rule.Name == "" || rule.Pattern == "" {
			return
		}
		key := collationKey(rule.Name, rule.Field, rule.Pattern)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		catalogRules = append(catalogRules, rule)
	}

	if builtinLoader != nil {
		if data, _ := builtinLoader.ReadFile(arlWebappJSONPath); data != nil {
			var arl map[string]arlRule
			if err := json.Unmarshal(data, &arl); err == nil {
				for name, rule := range arl {
					for _, p := range rule.HTML {
						add(CatalogRule{Name: name, Field: FieldBody, Pattern: p})
					}
					for _, p := range rule.Title {
						add(CatalogRule{Name: name, Field: FieldTitle, Pattern: p})
					}
					for _, p := range rule.Headers {
						add(CatalogRule{Name: name, Field: FieldHeaders, Pattern: p})
					}
					for _, h := range rule.FaviconHash {
						add(CatalogRule{Name: name, Field: "favicon", Pattern: strconv.Itoa(h)})
					}
				}
			}
		}

		if data, _ := builtinLoader.ReadFile(fscanJSONPath); data != nil {
			var fscan fscanFile
			if err := json.Unmarshal(data, &fscan); err == nil {
				for _, rule := range fscan.Rules {
					for _, matcher := range rule.Matchers {
						switch matcher.Type {
						case "word":
							for _, w := range matcher.Words {
								add(CatalogRule{Name: rule.Name, Field: catalogField(matcher.Part), Pattern: w})
							}
						case "regex":
							for _, p := range matcher.Patterns {
								add(CatalogRule{Name: rule.Name, Field: catalogField(matcher.Part), Pattern: p, Regex: true})
							}
						case "favicon":
							for _, h := range matcher.Hashes {
								add(CatalogRule{Name: rule.Name, Field: "favicon", Pattern: h})
							}
						}
					}
				}
			}
		}
	}

	sort.Slice(catalogRules, func(i, j int) bool {
		if catalogRules[i].Name != catalogRules[j].Name {
			return catalogRules[i].Name < catalogRules[j].Name
		}
		if catalogRules[i].Field != catalogRules[j].Field {
			return catalogRules[i].Field < catalogRules[j].Field
		}
		return catalogRules[i].Pattern < catalogRules[j].Pattern
	})
}

// collationKey dedupes rules regardless of corpus: the same product/pattern
// ported from ARL and fscan is one library entry.
func collationKey(name, field, pattern string) string {
	return strings.ToLower(strings.TrimSpace(name)) + "|" + field + "|" + pattern
}

// CatalogRules converts the embedded catalog into operator-library rules. The
// seeder imports these on first boot; afterwards the console owns the set and
// edits/deletes are honoured by the scanner.
func CatalogRules() []Rule {
	items := Catalog()
	out := make([]Rule, 0, len(items))
	for _, item := range items {
		out = append(out, Rule{Name: item.Name, Field: item.Field, Pattern: item.Pattern, Regex: item.Regex})
	}
	return out
}

func catalogField(part string) string {
	if strings.EqualFold(strings.TrimSpace(part), "headers") || strings.EqualFold(strings.TrimSpace(part), "header") {
		return FieldHeaders
	}
	return FieldBody
}
