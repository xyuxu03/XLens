// Model discovery for the AI configuration surface ("一键获取模型").
//
// The endpoint the form currently shows is interrogated with
// `GET {baseURL}/models` using OpenAI-compatible bearer auth, so what the user
// is editing — including a base URL or key not yet saved — is what gets asked.
// The reply is parsed from the standard OpenAI listing shape (`data: []`) and
// the enriched `models` map some gateways (OpenRouter, one-api, vLLM proxies)
// expose instead, because vLLM/Ollama/LiteLLM deployments all answer in one of
// those two shapes.
//
// Nothing here is persisted: discovery returns candidates for the form to
// adopt, never configuration written behind the user's back.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Discover asks the endpoint for its model catalog. The request may carry a
// draft form: non-empty fields of draft override the saved config (a key
// typed but not yet saved works, and ClearAPIKey drops the stored one), so
// "点获取"不需要先保存。
func (s *Service) DiscoverModels(ctx context.Context, draft Config) ([]DiscoveredModel, error) {
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	previousOrigin := modelOrigin(cfg.BaseURL)
	if strings.TrimSpace(draft.BaseURL) != "" {
		cfg.BaseURL = strings.TrimRight(strings.TrimSpace(draft.BaseURL), "/")
		if modelOrigin(cfg.BaseURL) != previousOrigin {
			// A blank draft key never authorizes reuse at a new origin.
			cfg.APIKey = ""
		}
	}
	if strings.TrimSpace(draft.APIKey) != "" {
		cfg.APIKey = draft.APIKey
	} else if draft.ClearAPIKey {
		cfg.APIKey = ""
	}
	if draft.AllowPrivate {
		cfg.AllowPrivate = true
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	return DiscoverModels(ctx, cfg)
}

// DiscoveredModel is one model an endpoint reports about itself. Every field
// but Id is optional because most listings disclose an id and nothing else.
type DiscoveredModel struct {
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	ContextWindow int    `json:"context_window,omitempty"`
	MaxTokens     int    `json:"max_tokens,omitempty"`
}

// maxDiscoveryBody bounds how much of a listing we are willing to trust: a
// user-supplied base URL may point at anything, including something that
// streams junk. 4MB covers the largest known gateway catalogs with room.
const maxDiscoveryBody = 4 << 20

var (
	errDiscoveryUnavailable = errors.New("该端点未返回可用模型列表")
	errDiscoveryTooLarge    = fmt.Errorf("模型列表响应超过 %d 字节上限", maxDiscoveryBody)
)

// DiscoverModels asks ONE user-visible endpoint for its model catalog using
// exactly the base URL and key it gets handed — which, for a draft form, means
// the saved config overlaid with whatever the form currently shows (the caller
// already resolved that merge).
func DiscoverModels(ctx context.Context, cfg Config) ([]DiscoveredModel, error) {
	if cfg.Provider != "openai" {
		return nil, fmt.Errorf("%w: 仅支持 OpenAI 兼容端点", ErrInvalidInput)
	}
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return nil, fmt.Errorf("%w: 请先填写 Base URL", ErrInvalidInput)
	}
	url := strings.TrimRight(cfg.BaseURL, "/") + "/models"
	callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "XLens-ai-discovery")
	if key := strings.TrimSpace(cfg.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	client := NewModelHTTPClient(cfg.AllowPrivate, 20*time.Second)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, fmt.Errorf("模型列表请求被 %s（请检查 API Key 与端点权限）", resp.Status)
	default:
		return nil, fmt.Errorf("模型列表请求失败：%s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDiscoveryBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxDiscoveryBody {
		return nil, errDiscoveryTooLarge
	}
	models, err := parseModelListing(body)
	if err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, errDiscoveryUnavailable
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models, nil
}

// listingEntry is one entry of either listing shape; fields use the union of
// common spellings across OpenAI-compatible gateways.
type listingEntry struct {
	ID            *string `json:"id"`
	Name          *string `json:"name"`
	DisplayName   *string `json:"display_name"`
	ContextWindow *int    `json:"context_window"`
	// context_length 有些网关返回 "1024k" 这类字符串（金山 kspmas 即如此），
	// 数字与 K/M 缩写都要接得住。
	ContextWindowK *flexInt `json:"context_length"`
	MaxTokens      *int     `json:"max_tokens"`
	MaxOutput      *int     `json:"max_output_tokens"`
	// 金山等网关把 max_completion_tokens 直接挂在条目顶层
	MaxCompletion *flexInt `json:"max_completion_tokens"`
	Limit         *struct {
		Context *int `json:"context"`
		Output  *int `json:"output"`
	} `json:"limit"`
	TopProvider *struct {
		MaxCompletionTokens *flexInt `json:"max_completion_tokens"`
	} `json:"top_provider"`
}

// flexInt 兼容数字与 "1024k"/"256K"/"1M" 这类非标准数值字符串；
// 无法解析时保持 0（不参与后续选择），不让整个 listing 解析失败。
type flexInt int

func (f *flexInt) UnmarshalJSON(b []byte) error {
	var n int
	if err := json.Unmarshal(b, &n); err == nil {
		*f = flexInt(n)
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return nil
	}
	s = strings.TrimSpace(strings.ToUpper(s))
	switch {
	case strings.HasSuffix(s, "K"):
		var n float64
		if _, err := fmt.Sscanf(s, "%fK", &n); err == nil && n > 0 {
			*f = flexInt(int(n * 1024))
		}
	case strings.HasSuffix(s, "M"):
		var n float64
		if _, err := fmt.Sscanf(s, "%fM", &n); err == nil && n > 0 {
			*f = flexInt(int(n * 1024 * 1024))
		}
	default:
		var n int
		if _, err := fmt.Sscanf(s, "%d", &n); err == nil {
			*f = flexInt(n)
		}
	}
	return nil
}

func (f *flexInt) int() int { return int(*f) }

func intPtr(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func flexPtr(p *flexInt) int {
	if p == nil {
		return 0
	}
	return p.int()
}

// parseModelListing accepts the standard `{"data": [...]}` array and the
// enriched `{"models": {id: {...}}}` map; the array wins when both exist.
// Null entries (gateway metadata rows like `"info": null`) are skipped rather
// than promoted to fake models.
func parseModelListing(body []byte) ([]DiscoveredModel, error) {
	var doc struct {
		Data   []*listingEntry          `json:"data"`
		Models map[string]*listingEntry `json:"models"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("端点未返回可解析的模型列表 JSON：%w", err)
	}
	out := make([]DiscoveredModel, 0, len(doc.Data)+len(doc.Models))
	appendEntry := func(id string, e *listingEntry) {
		if e == nil {
			return
		}
		if id == "" && e.ID != nil {
			id = *e.ID
		}
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		m := DiscoveredModel{ID: id}
		switch {
		case e.Name != nil && strings.TrimSpace(*e.Name) != "":
			m.Name = strings.TrimSpace(*e.Name)
		case e.DisplayName != nil && strings.TrimSpace(*e.DisplayName) != "":
			m.Name = strings.TrimSpace(*e.DisplayName)
		}
		for _, c := range []int{intPtr(e.ContextWindow), flexPtr(e.ContextWindowK)} {
			if c > 0 {
				m.ContextWindow = c
				break
			}
		}
		if m.ContextWindow == 0 && e.Limit != nil && e.Limit.Context != nil && *e.Limit.Context > 0 {
			m.ContextWindow = *e.Limit.Context
		}
		for _, c := range []int{intPtr(e.MaxOutput), intPtr(e.MaxTokens), flexPtr(e.MaxCompletion)} {
			if c > 0 {
				m.MaxTokens = c
				break
			}
		}
		if m.MaxTokens == 0 && e.Limit != nil && e.Limit.Output != nil && *e.Limit.Output > 0 {
			m.MaxTokens = *e.Limit.Output
		}
		if m.MaxTokens == 0 && e.TopProvider != nil && e.TopProvider.MaxCompletionTokens != nil && e.TopProvider.MaxCompletionTokens.int() > 0 {
			m.MaxTokens = e.TopProvider.MaxCompletionTokens.int()
		}
		if m.Name == "" {
			m.Name = id
		}
		out = append(out, m)
	}
	for _, e := range doc.Data {
		appendEntry("", e)
	}
	for id, e := range doc.Models {
		appendEntry(id, e)
	}
	if len(out) == 0 && len(doc.Data) == 0 && len(doc.Models) == 0 {
		return nil, errDiscoveryUnavailable
	}
	seen := map[string]int{}
	dedup := out[:0]
	for _, m := range out {
		if _, ok := seen[m.ID]; ok {
			continue
		}
		seen[m.ID] = 1
		dedup = append(dedup, m)
	}
	return dedup, nil
}
