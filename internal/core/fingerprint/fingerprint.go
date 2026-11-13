// Package fingerprint implements the user-managed fingerprint rule library
// (ARL-Next 指纹管理对齐): rules are matched against http_probe response
// attributes and hits become technology assets.
package fingerprint

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Fields a rule can match against (http_probe attrs).
const (
	FieldBody    = "body"
	FieldTitle   = "title"
	FieldServer  = "server"
	FieldHeaders = "headers"
	FieldURL     = "url"
	FieldCert    = "cert"
	FieldFavicon = "favicon"
)

// Rule is one fingerprint entry. Pattern is a case-insensitive substring by
// default, or a regular expression when Regex is set.
type Rule struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Field     string    `json:"field"`
	Pattern   string    `json:"pattern"`
	Regex     bool      `json:"regex"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Validate normalizes and checks a rule before persistence.
func (r *Rule) Validate() error {
	r.Name = strings.TrimSpace(r.Name)
	r.Pattern = strings.TrimSpace(r.Pattern)
	if r.Name == "" {
		return fmt.Errorf("name is required")
	}
	if r.Pattern == "" {
		return fmt.Errorf("pattern is required")
	}
	switch r.Field {
	case FieldBody, FieldTitle, FieldServer, FieldHeaders, FieldURL, FieldCert, FieldFavicon:
	default:
		r.Field = FieldBody
	}
	if r.Regex {
		if _, err := regexp.Compile(r.Pattern); err != nil {
			return fmt.Errorf("invalid regex: %w", err)
		}
	}
	return nil
}

// Match returns the names of rules matching the given attribute set.
// attrs values may be strings or maps (headers); maps are serialized.
func Match(rules []Rule, attrs map[string]any) []string {
	if len(rules) == 0 || len(attrs) == 0 {
		return nil
	}
	var out []string
	for _, rule := range rules {
		hay := attrText(attrs, rule.Field)
		if hay == "" {
			continue
		}
		if rule.Regex {
			if re, err := regexp.Compile(rule.Pattern); err == nil && re.MatchString(hay) {
				out = append(out, rule.Name)
			}
			continue
		}
		if strings.Contains(strings.ToLower(hay), strings.ToLower(rule.Pattern)) {
			out = append(out, rule.Name)
		}
	}
	return out
}

func attrText(attrs map[string]any, field string) string {
	if field == FieldFavicon {
		field = "favicon_hash"
	}
	v, ok := attrs[field]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case fmt.Stringer:
		return t.String()
	case map[string]string:
		var b strings.Builder
		for k, val := range t {
			b.WriteString(k)
			b.WriteString(": ")
			b.WriteString(val)
			b.WriteString("\n")
		}
		return b.String()
	default:
		return fmt.Sprintf("%v", t)
	}
}
