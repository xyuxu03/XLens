package api

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/platform"
	"github.com/xyuxu/xlens/internal/service/scan"
)

const maskedCredential = "******"

// projectView deliberately does not expose Project.Config.auth. Authentication
// material is write-only for viewers; the boolean keeps the UI able to show
// whether a scan will use configured credentials.
type projectView struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Group          string         `json:"group,omitempty"`
	Seq            int            `json:"seq"`
	ScopeDomains   []string       `json:"scope_domains"`
	ScopeCIDRs     []string       `json:"scope_cidrs"`
	EgressPolicy   map[string]any `json:"egress_policy,omitempty"`
	Config         map[string]any `json:"config,omitempty"`
	AuthConfigured bool           `json:"auth_configured,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
}

func viewerProject(p *asset.Project) *projectView {
	if p == nil {
		return nil
	}
	out := &projectView{
		ID: p.ID, Name: p.Name, Group: p.Group, Seq: p.Seq,
		ScopeDomains: p.ScopeDomains, ScopeCIDRs: p.ScopeCIDRs,
		EgressPolicy: p.EgressPolicy, CreatedAt: p.CreatedAt,
	}
	if len(p.Config) > 0 {
		out.Config = make(map[string]any, len(p.Config))
		for k, v := range p.Config {
			if strings.EqualFold(k, "auth") {
				out.AuthConfigured = authBlockConfigured(v)
				continue
			}
			out.Config[k] = redactJSONValue(v, k)
		}
		if len(out.Config) == 0 {
			out.Config = nil
		}
	}
	return out
}

func viewerProjects(items []*asset.Project) []*projectView {
	out := make([]*projectView, 0, len(items))
	for _, p := range items {
		out = append(out, viewerProject(p))
	}
	return out
}

func authBlockConfigured(v any) bool {
	switch a := v.(type) {
	case map[string]any:
		return len(a) > 0
	default:
		return v != nil
	}
}

// scanDetailView mirrors ScanDetail's flattened JSON shape while owning a
// redacted copy of every snapshot; stored models are never modified.
type scanDetailView struct {
	*model.Scan
	Stages []*model.Stage `json:"stages"`
}

func viewerScanDetail(d *scan.ScanDetail) *scanDetailView {
	if d == nil {
		return nil
	}
	return &scanDetailView{Scan: viewerScan(d.Scan), Stages: viewerStages(d.Stages)}
}

func viewerScan(sc *model.Scan) *model.Scan {
	if sc == nil {
		return nil
	}
	out := *sc
	out.Policy = redactRawJSON(sc.Policy)
	return &out
}

func viewerScans(items []*model.Scan) []*model.Scan {
	out := make([]*model.Scan, 0, len(items))
	for _, sc := range items {
		out = append(out, viewerScan(sc))
	}
	return out
}

func viewerStages(items []*model.Stage) []*model.Stage {
	out := make([]*model.Stage, 0, len(items))
	for _, st := range items {
		if st == nil {
			out = append(out, nil)
			continue
		}
		copy := *st
		copy.Policy = redactRawJSON(st.Policy)
		out = append(out, &copy)
	}
	return out
}

// viewerScanDetailSummary applies viewer redaction to the summary view. The
// header carries no policy snapshot by construction; stage snapshots are
// defensively redacted because the fallback stage read can include them.
func viewerScanDetailSummary(s *scan.ScanDetailSummary) *scan.ScanDetailSummary {
	if s == nil {
		return nil
	}
	out := *s
	out.Stages = viewerStages(s.Stages)
	return &out
}

// viewerEventWindow deep-copies each payload before masking secret discoveries,
// so a shared/decoded map is never mutated. Only the viewer-visible secret
// value is masked; every other event type passes through unchanged.
func viewerEventWindow(w *scan.EventWindow) *scan.EventWindow {
	if w == nil {
		return nil
	}
	out := *w
	out.Items = make([]scan.EventWindowItem, len(w.Items))
	for i, item := range w.Items {
		copied := item
		if item.Payload != nil {
			payload := make(map[string]any, len(item.Payload))
			for k, v := range item.Payload {
				payload[k] = v
			}
			if item.Type == "asset_discovered" && payload["asset_type"] == string(asset.TypeSecret) {
				if value, ok := payload["value"].(string); ok {
					payload["value"] = asset.MaskSecretValue(value)
				}
			}
			copied.Payload = payload
		}
		out.Items[i] = copied
	}
	return &out
}

type proxyView struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Scheme    string    `json:"scheme"`
	Enabled   bool      `json:"enabled"`
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func viewerProxy(p *model.Proxy) *proxyView {
	if p == nil {
		return nil
	}
	return &proxyView{
		ID: p.ID, Name: p.Name, URL: platform.RedactProxyURL(p.URL), Scheme: p.Scheme,
		Enabled: p.Enabled, Note: p.Note, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func viewerProxies(items []*model.Proxy) []*proxyView {
	out := make([]*proxyView, 0, len(items))
	for _, p := range items {
		out = append(out, viewerProxy(p))
	}
	return out
}

func viewerDefaultProxy(p *platform.DefaultProxyView) *platform.DefaultProxyView {
	if p == nil {
		return nil
	}
	out := *p
	out.URL = platform.RedactProxyURL(p.URL)
	return &out
}

func viewerPolicy(p *model.PolicyDefinition) *model.PolicyDefinition {
	if p == nil {
		return nil
	}
	out := *p
	out.Spec = redactRawJSON(p.Spec)
	return &out
}

func viewerPolicies(items []*model.PolicyDefinition) []*model.PolicyDefinition {
	out := make([]*model.PolicyDefinition, 0, len(items))
	for _, p := range items {
		out = append(out, viewerPolicy(p))
	}
	return out
}

func redactRawJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		// Fail closed for a malformed persisted snapshot: never echo it.
		return json.RawMessage(`{}`)
	}
	out, err := json.Marshal(redactJSONValue(v, ""))
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return out
}

func redactJSONValue(v any, key string) any {
	if credentialKey(key) {
		return maskedCredential
	}
	if strings.EqualFold(key, "auth") {
		return map[string]any{"configured": authBlockConfigured(v)}
	}
	if strings.EqualFold(key, "headers") {
		if values, ok := v.(map[string]any); ok {
			masked := make(map[string]any, len(values))
			for name := range values {
				masked[name] = maskedCredential
			}
			return masked
		}
	}
	switch value := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for k, item := range value {
			out[k] = redactJSONValue(item, k)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = redactJSONValue(item, key)
		}
		return out
	case string:
		if urlKey(key) {
			return redactURLCredentials(value)
		}
		return value
	default:
		return value
	}
}

func credentialKey(key string) bool {
	normalized := normalizeSecretKey(key)
	switch normalized {
	case "password", "passwd", "secret", "token", "accesstoken", "refreshtoken",
		"apikey", "key", "authorization", "cookie", "cookies", "credential",
		"credentials", "bottoken", "session", "sessionid", "signature":
		return true
	default:
		return false
	}
}

func normalizeSecretKey(key string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, key)
}

func urlKey(key string) bool {
	k := strings.ToLower(key)
	return strings.Contains(k, "url") || strings.Contains(k, "proxy") || strings.Contains(k, "webhook")
}

// redactURLCredentials removes userinfo and credential-bearing query values.
// It is also used for proxy audit details, where a redacted destination remains
// useful operationally without preserving a reusable credential.
func redactURLCredentials(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		if credentialKey(raw) {
			return maskedCredential
		}
		return raw
	}
	u.User = nil
	q := u.Query()
	changed := false
	for key := range q {
		if credentialKey(key) || normalizeSecretKey(key) == "auth" || normalizeSecretKey(key) == "sig" {
			q.Set(key, maskedCredential)
			changed = true
		}
	}
	if changed {
		u.RawQuery = q.Encode()
	}
	return u.String()
}
