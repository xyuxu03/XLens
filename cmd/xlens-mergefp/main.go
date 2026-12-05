// Command xlens-mergefp merges the ARL webapp.json corpus and the existing
// fscan.json into a single unified webapp.json (fscan format). ARL's word
// matchers are a strict subset of fscan's word matcher, so the conversion is
// lossless; the unified file replaces both inputs.
//
// Usage:
//
//	xlens-mergefp -arl <ARL checkout>/backend/app/dicts/webapp.json \
//	              -fscan internal/rules-data/fingerprints/webapp.json \
//	              -out internal/rules-data/fingerprints/webapp.json
//
// The output is fscan-format ({rules:[{id,name,tags,condition,matchers:[...]}]}).
// Each ARL product becomes one rule with matchers derived from its html/title/
// headers/favicon_hash fields. Each existing fscan rule is kept as-is.
// Rules are deduplicated by lowercased name.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

type arlRule struct {
	HTML        []string `json:"html"`
	Title       []string `json:"title"`
	Headers     []string `json:"headers"`
	FaviconHash []int    `json:"favicon_hash"`
}

type fscanFile struct {
	Rules []fscanRuleSpec `json:"rules"`
}

type fscanRuleSpec struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	Tags      []string           `json:"tags,omitempty"`
	Condition string             `json:"condition,omitempty"`
	Matchers  []fscanMatcherSpec `json:"matchers"`
}

type fscanMatcherSpec struct {
	Type      string   `json:"type"`
	Part      string   `json:"part,omitempty"`
	Words     []string `json:"words,omitempty"`
	Patterns  []string `json:"patterns,omitempty"`
	Hashes    []string `json:"hashes,omitempty"`
	Condition string   `json:"condition,omitempty"`
}

func main() {
	var arlPath, fscanPath, outPath string
	for i := 1; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "-arl":
			arlPath = os.Args[i+1]
			i++
		case "-fscan":
			fscanPath = os.Args[i+1]
			i++
		case "-out":
			outPath = os.Args[i+1]
			i++
		case "-h", "--help":
			fmt.Println("xlens-mergefp -arl <webapp.json> -fscan <fscan.json> -out <webapp.json>")
			return
		}
	}
	if outPath == "" {
		fmt.Fprintln(os.Stderr, "error: -out is required")
		os.Exit(1)
	}

	// Load ARL corpus.
	arlRules := map[string]arlRule{}
	if arlPath != "" {
		data, err := os.ReadFile(arlPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: read arl: %v\n", err)
			os.Exit(1)
		}
		if err := json.Unmarshal(data, &arlRules); err != nil {
			fmt.Fprintf(os.Stderr, "error: parse arl: %v\n", err)
			os.Exit(1)
		}
	}

	// Load existing fscan rules.
	var existing fscanFile
	if fscanPath != "" {
		data, err := os.ReadFile(fscanPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: read fscan: %v\n", err)
			os.Exit(1)
		}
		if err := json.Unmarshal(data, &existing); err != nil {
			fmt.Fprintf(os.Stderr, "error: parse fscan: %v\n", err)
			os.Exit(1)
		}
	}

	// Merge: dedupe by lowercased name. Existing fscan rules take priority
	// (they may carry regex matchers the ARL conversion cannot represent).
	merged := map[string]fscanRuleSpec{}
	for _, r := range existing.Rules {
		key := strings.ToLower(strings.TrimSpace(r.Name))
		if key == "" {
			continue
		}
		merged[key] = r
	}

	// Convert ARL rules to fscan format and add if not already present.
	arlAdded, arlSkipped := 0, 0
	for name, r := range arlRules {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" {
			continue
		}
		if _, exists := merged[key]; exists {
			arlSkipped++
			continue
		}
		rule := arlToFscan(name, r)
		if len(rule.Matchers) == 0 {
			arlSkipped++
			continue
		}
		merged[key] = rule
		arlAdded++
	}

	// Sort by name for stable output.
	out := fscanFile{Rules: make([]fscanRuleSpec, 0, len(merged))}
	for _, r := range merged {
		out.Rules = append(out.Rules, r)
	}
	sort.Slice(out.Rules, func(i, j int) bool {
		return strings.ToLower(out.Rules[i].Name) < strings.ToLower(out.Rules[j].Name)
	})

	// Write output.
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: marshal: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "error: write: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("merged: %d ARL added, %d ARL skipped (dup), %d existing fscan, %d total → %s\n",
		arlAdded, arlSkipped, len(existing.Rules), len(out.Rules), outPath)
}

// arlToFscan converts one ARL rule to fscan format. ARL's html/title/headers
// are word matchers (substring, case-insensitive). title maps to part=body
// (fscan has no separate title part; the title text appears inside <title>
// in the body). favicon_hash ints become string hashes.
func arlToFscan(name string, r arlRule) fscanRuleSpec {
	rule := fscanRuleSpec{
		ID:        "arl_" + sanitizeID(name),
		Name:      name,
		Tags:      []string{"arl"},
		Condition: "or",
	}
	// Combine html + title into one body word matcher (both are body matches).
	var bodyWords []string
	bodyWords = append(bodyWords, r.HTML...)
	bodyWords = append(bodyWords, r.Title...)
	if len(bodyWords) > 0 {
		rule.Matchers = append(rule.Matchers, fscanMatcherSpec{
			Type:      "word",
			Part:      "body",
			Words:     bodyWords,
			Condition: "or",
		})
	}
	if len(r.Headers) > 0 {
		rule.Matchers = append(rule.Matchers, fscanMatcherSpec{
			Type:      "word",
			Part:      "header",
			Words:     r.Headers,
			Condition: "or",
		})
	}
	if len(r.FaviconHash) > 0 {
		hashes := make([]string, 0, len(r.FaviconHash))
		for _, h := range r.FaviconHash {
			hashes = append(hashes, strconv.Itoa(h))
		}
		rule.Matchers = append(rule.Matchers, fscanMatcherSpec{
			Type:   "favicon",
			Hashes: hashes,
		})
	}
	return rule
}

func sanitizeID(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}
