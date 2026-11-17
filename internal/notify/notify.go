// Package notify delivers event notifications to external channels (M11):
// a generic signed webhook plus the common Chinese IM robots (Feishu, DingTalk,
// WeCom, ServerChan) and Telegram. Each sender takes a channel kind + config
// map and posts a rendered message.
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/netx"
)

// Channel kinds.
const (
	KindWebhook    = "webhook"
	KindFeishu     = "feishu"
	KindDingTalk   = "dingtalk"
	KindWeCom      = "wecom"
	KindServerChan = "serverchan"
	KindTelegram   = "telegram"
	// KindWPS is the WPS 协作 webhook robot (markdown payload + optional
	// Content-Md5/Date/Authorization signature).
	KindWPS = "wps"
)

// Kinds lists the supported channel kinds.
func Kinds() []string {
	return []string{KindWebhook, KindFeishu, KindDingTalk, KindWeCom, KindServerChan, KindTelegram, KindWPS}
}

// configSpec is a channel kind's config contract: every key the sender reads,
// split into required and optional (all values must be strings).
type configSpec struct {
	required []string
	optional []string
}

// configSpecs is the per-kind contract, kept next to the senders so a config
// key can never drift between validation and delivery.
var configSpecs = map[string]configSpec{
	KindWebhook:    {required: []string{"url"}, optional: []string{"secret"}},
	KindFeishu:     {required: []string{"webhook_url"}, optional: []string{"secret"}},
	KindDingTalk:   {required: []string{"webhook_url"}, optional: []string{"secret"}},
	KindWeCom:      {required: []string{"webhook_url"}},
	KindServerChan: {required: []string{"key"}},
	KindTelegram:   {required: []string{"bot_token", "chat_id"}},
	KindWPS:        {required: []string{"url"}, optional: []string{"secret", "key"}},
}

// ValidateConfig checks a channel config against its kind's contract: every
// key must be known, required keys must be present non-empty strings. It is
// enforced at create/update time so a misconfigured channel (the classic
// webhook-with-webhook_url mixup) fails with a 422 immediately instead of at
// the first delivery.
func ValidateConfig(kind string, cfg map[string]any) error {
	spec, ok := configSpecs[kind]
	if !ok {
		return fmt.Errorf("unknown channel kind %q", kind)
	}
	allowed := make(map[string]bool, len(spec.required)+len(spec.optional))
	for _, k := range spec.required {
		allowed[k] = true
		v, ok := cfg[k]
		if !ok {
			return fmt.Errorf("config key %q is required for %s", k, kind)
		}
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("config key %q must be a string", k)
		}
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("config key %q must not be empty", k)
		}
	}
	for _, k := range spec.optional {
		allowed[k] = true
	}
	for k, v := range cfg {
		if !allowed[k] {
			return fmt.Errorf("unknown config key %q for %s", k, kind)
		}
		if _, ok := v.(string); !ok {
			return fmt.Errorf("config key %q must be a string", k)
		}
	}
	return nil
}

// Message is a rendered notification.
type Message struct {
	Event string   `json:"event"`
	Title string   `json:"title"`
	Lines []string `json:"lines"`
	URL   string   `json:"url,omitempty"`
}

// Text renders the message as plain multi-line text.
func (m Message) Text() string {
	var b strings.Builder
	b.WriteString(m.Title)
	for _, l := range m.Lines {
		b.WriteString("\n")
		b.WriteString(l)
	}
	if m.URL != "" {
		b.WriteString("\n")
		b.WriteString(m.URL)
	}
	return b.String()
}

// Markdown renders the message as markdown (IM robots).
func (m Message) Markdown() string {
	var b strings.Builder
	b.WriteString("**")
	b.WriteString(m.Title)
	b.WriteString("**")
	for _, l := range m.Lines {
		b.WriteString("\n- ")
		b.WriteString(l)
	}
	if m.URL != "" {
		b.WriteString("\n[查看详情](")
		b.WriteString(m.URL)
		b.WriteString(")")
	}
	return b.String()
}

// Send dispatches a message to one channel configuration. Notification egress
// is public-only by default, including DNS answers and every redirect hop.
func Send(ctx context.Context, hc *http.Client, kind string, cfg map[string]any, msg Message) error {
	return SendWithRules(ctx, hc, kind, cfg, msg, netx.PublicOnlyRules())
}

// SendWithRules allows an explicitly controlled private destination while
// preserving the same DNS and redirect checks as the public-only default.
func SendWithRules(ctx context.Context, hc *http.Client, kind string, cfg map[string]any, msg Message, rules netx.Rules) error {
	guarded, err := netx.GuardedClient(hc, rules.ProxyURL, rules)
	if err != nil {
		return err
	}
	hc = guarded
	switch kind {
	case KindWebhook:
		return sendWebhook(ctx, hc, cfg, msg)
	case KindFeishu:
		return sendFeishu(ctx, hc, cfg, msg)
	case KindDingTalk:
		return sendDingTalk(ctx, hc, cfg, msg)
	case KindWeCom:
		return sendWeCom(ctx, hc, cfg, msg)
	case KindServerChan:
		return sendServerChan(ctx, hc, cfg, msg)
	case KindTelegram:
		return sendTelegram(ctx, hc, cfg, msg)
	case KindWPS:
		return sendWPS(ctx, hc, cfg, msg)
	default:
		return fmt.Errorf("unknown channel kind %q", kind)
	}
}

func str(cfg map[string]any, key string) string {
	if v, ok := cfg[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func postJSON(ctx context.Context, hc *http.Client, rawURL string, body any, headers map[string]string) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return postRaw(ctx, hc, rawURL, "application/json", b, headers)
}

func postRaw(ctx context.Context, hc *http.Client, rawURL, contentType string, body []byte, headers map[string]string) error {
	u, parseErr := url.Parse(rawURL)
	if parseErr != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("notification destination must be an http(s) URL without userinfo")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		peek, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("channel returned %d: %s", resp.StatusCode, strings.TrimSpace(string(peek)))
	}
	return nil
}

// sendWebhook posts a JSON payload, signing it when a secret is configured.
func sendWebhook(ctx context.Context, hc *http.Client, cfg map[string]any, msg Message) error {
	u := str(cfg, "url")
	if u == "" {
		return fmt.Errorf("webhook url is required")
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	headers := map[string]string{"X-XLens-Event": msg.Event}
	if secret := str(cfg, "secret"); secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		headers["X-XLens-Signature"] = "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}
	return postRaw(ctx, hc, u, "application/json", body, headers)
}

func sendFeishu(ctx context.Context, hc *http.Client, cfg map[string]any, msg Message) error {
	u := str(cfg, "webhook_url")
	if u == "" {
		return fmt.Errorf("feishu webhook_url is required")
	}
	body := map[string]any{"msg_type": "text", "content": map[string]any{"text": msg.Text()}}
	if secret := str(cfg, "secret"); secret != "" {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(ts+"\n"+secret))
		mac.Write(nil)
		body["timestamp"] = ts
		body["sign"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	}
	return postJSON(ctx, hc, u, body, nil)
}

func sendDingTalk(ctx context.Context, hc *http.Client, cfg map[string]any, msg Message) error {
	u := str(cfg, "webhook_url")
	if u == "" {
		return fmt.Errorf("dingtalk webhook_url is required")
	}
	if secret := str(cfg, "secret"); secret != "" {
		ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(ts + "\n" + secret))
		sign := url.QueryEscape(base64.StdEncoding.EncodeToString(mac.Sum(nil)))
		sep := "?"
		if strings.Contains(u, "?") {
			sep = "&"
		}
		u += sep + "timestamp=" + ts + "&sign=" + sign
	}
	body := map[string]any{
		"msgtype":  "markdown",
		"markdown": map[string]any{"title": msg.Title, "text": msg.Markdown()},
	}
	return postJSON(ctx, hc, u, body, nil)
}

func sendWeCom(ctx context.Context, hc *http.Client, cfg map[string]any, msg Message) error {
	u := str(cfg, "webhook_url")
	if u == "" {
		return fmt.Errorf("wecom webhook_url is required")
	}
	body := map[string]any{"msgtype": "markdown", "markdown": map[string]any{"content": msg.Markdown()}}
	return postJSON(ctx, hc, u, body, nil)
}

func sendServerChan(ctx context.Context, hc *http.Client, cfg map[string]any, msg Message) error {
	key := str(cfg, "key")
	if key == "" {
		return fmt.Errorf("serverchan key is required")
	}
	form := url.Values{}
	form.Set("title", msg.Title)
	form.Set("desp", msg.Markdown())
	return postRaw(ctx, hc, "https://sctapi.ftqq.com/"+key+".send", "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
}

func sendTelegram(ctx context.Context, hc *http.Client, cfg map[string]any, msg Message) error {
	token := str(cfg, "bot_token")
	chat := str(cfg, "chat_id")
	if token == "" || chat == "" {
		return fmt.Errorf("telegram bot_token and chat_id are required")
	}
	body := map[string]any{"chat_id": chat, "text": msg.Text(), "disable_web_page_preview": true}
	return postJSON(ctx, hc, "https://api.telegram.org/bot"+token+"/sendMessage", body, nil)
}

// sendWPS posts a WPS 协作 webhook robot markdown message. With a secret the
// request carries the WPS signature headers (Content-Md5, Date,
// Authorization = key:sha1(secret + contentMD5 + contentType + date)).
func sendWPS(ctx context.Context, hc *http.Client, cfg map[string]any, msg Message) error {
	rawURL := str(cfg, "url")
	if rawURL == "" {
		return fmt.Errorf("wps webhook url is required")
	}
	text := msg.Markdown()
	if runes := []rune(text); len(runes) > 4900 {
		text = string(runes[:4900]) + "…"
	}
	body, err := json.Marshal(map[string]any{
		"msgtype":  "markdown",
		"markdown": map[string]any{"text": text},
	})
	if err != nil {
		return err
	}
	contentType := "application/json"
	contentMD5 := md5.Sum(body)
	md5Hex := hex.EncodeToString(contentMD5[:])
	date := time.Now().UTC().Format(http.TimeFormat)
	headers := map[string]string{
		"Content-Type": contentType,
		"Content-Md5":  md5Hex,
		"Date":         date,
	}
	if secret := str(cfg, "secret"); secret != "" {
		key := str(cfg, "key")
		if key == "" {
			if u, err := url.Parse(rawURL); err == nil {
				key = u.Query().Get("key")
			}
		}
		sig := sha1.Sum([]byte(secret + md5Hex + contentType + date))
		headers["Authorization"] = key + ":" + hex.EncodeToString(sig[:])
	}
	return postRaw(ctx, hc, rawURL, contentType, body, headers)
}
