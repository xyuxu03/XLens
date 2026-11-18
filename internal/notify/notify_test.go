package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"

	"strings"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/netx"
)

func sendLocal(ctx context.Context, hc *http.Client, kind string, cfg map[string]any, msg Message) error {
	return SendWithRules(ctx, hc, kind, cfg, msg, netx.Rules{AllowIP: func(netip.Addr) bool { return true }})
}

func TestWebhookSigned(t *testing.T) {
	var gotBody []byte
	var gotSig, gotEvent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		gotSig = r.Header.Get("X-XLens-Signature")
		gotEvent = r.Header.Get("X-XLens-Event")
	}))
	defer srv.Close()

	msg := Message{Event: "new_assets", Title: "t", Lines: []string{"a", "b"}}
	cfg := map[string]any{"url": srv.URL, "secret": "s3cr3t"}
	require.NoError(t, sendLocal(context.Background(), srv.Client(), KindWebhook, cfg, msg))

	mac := hmac.New(sha256.New, []byte("s3cr3t"))
	mac.Write(gotBody)
	require.Equal(t, "sha256="+hex.EncodeToString(mac.Sum(nil)), gotSig)
	require.Equal(t, "new_assets", gotEvent)

	var decoded Message
	require.NoError(t, json.Unmarshal(gotBody, &decoded))
	require.Equal(t, "t", decoded.Title)
	require.Len(t, decoded.Lines, 2)
}

func TestWebhookErrorOnNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	err := sendLocal(context.Background(), srv.Client(), KindWebhook, map[string]any{"url": srv.URL}, Message{Title: "x"})
	require.Error(t, err)
}

func TestFeishuAndDingTalkShapes(t *testing.T) {
	var feishu map[string]any
	fs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&feishu)
	}))
	defer fs.Close()
	require.NoError(t, sendLocal(context.Background(), fs.Client(), KindFeishu, map[string]any{"webhook_url": fs.URL}, Message{Title: "完成", Lines: []string{"1"}}))
	require.Equal(t, "text", feishu["msg_type"])

	// DingTalk with a secret appends sign + timestamp to the URL.
	var seenURL string
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenURL = r.URL.String()
	}))
	defer ds.Close()
	require.NoError(t, sendLocal(context.Background(), ds.Client(), KindDingTalk, map[string]any{"webhook_url": ds.URL, "secret": "SEC"}, Message{Title: "t", Lines: []string{"l"}}))
	require.Contains(t, seenURL, "timestamp=")
	require.Contains(t, seenURL, "sign=")
}

func TestWPSPayloadAndSignature(t *testing.T) {
	var body []byte
	var headers http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		headers = r.Header.Clone()
	}))
	defer srv.Close()

	msg := Message{Event: "intel_new", Title: "监控", Lines: []string{"发现 1 条"}}
	require.NoError(t, sendLocal(context.Background(), srv.Client(), KindWPS, map[string]any{
		"url": srv.URL + "?key=ROBOT", "secret": "s3cr3t",
	}, msg))

	var payload struct {
		MsgType  string `json:"msgtype"`
		Markdown struct {
			Text string `json:"text"`
		} `json:"markdown"`
	}
	require.NoError(t, json.Unmarshal(body, &payload))
	require.Equal(t, "markdown", payload.MsgType)
	require.Contains(t, payload.Markdown.Text, "监控")
	require.NotEmpty(t, headers.Get("Content-Md5"))
	require.True(t, strings.HasPrefix(headers.Get("Authorization"), "ROBOT:"))
}

func TestNotificationSSRFBlockedBeforeRequest(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	err := Send(context.Background(), srv.Client(), KindWebhook, map[string]any{"url": srv.URL}, Message{Title: "x"})
	require.ErrorIs(t, err, netx.DestinationDenied)
	require.Zero(t, hits.Load())
}

func TestNotificationRedirectIsValidated(t *testing.T) {
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirect.Close()
	rules := netx.Rules{
		AllowHost: func(hostport string) bool { return strings.HasPrefix(hostport, "allowed.test:") },
		AllowIP:   func(ip netip.Addr) bool { return ip.IsLoopback() },
		LookupIPAddr: func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
		},
	}
	raw := strings.Replace(redirect.URL, "127.0.0.1", "allowed.test", 1)
	err := SendWithRules(context.Background(), redirect.Client(), KindWebhook, map[string]any{"url": raw}, Message{Title: "x"}, rules)
	require.ErrorIs(t, err, netx.DestinationDenied)
	require.Zero(t, hits.Load())
}

func TestUnknownKind(t *testing.T) {
	require.Error(t, sendLocal(context.Background(), http.DefaultClient, "sms", nil, Message{}))
	require.Error(t, sendLocal(context.Background(), http.DefaultClient, KindWebhook, map[string]any{}, Message{}))
}

func TestValidateConfig(t *testing.T) {
	// Every kind's happy path (the exact keys the senders read).
	require.NoError(t, ValidateConfig(KindWebhook, map[string]any{"url": "http://x", "secret": "s"}))
	require.NoError(t, ValidateConfig(KindWebhook, map[string]any{"url": "http://x"}))
	require.NoError(t, ValidateConfig(KindFeishu, map[string]any{"webhook_url": "http://x", "secret": "s"}))
	require.NoError(t, ValidateConfig(KindDingTalk, map[string]any{"webhook_url": "http://x"}))
	require.NoError(t, ValidateConfig(KindWeCom, map[string]any{"webhook_url": "http://x"}))
	require.NoError(t, ValidateConfig(KindServerChan, map[string]any{"key": "SCT"}))
	require.NoError(t, ValidateConfig(KindTelegram, map[string]any{"bot_token": "123:abc", "chat_id": "42"}))

	// The classic mixup: webhook kind configured with the IM-style key.
	err := ValidateConfig(KindWebhook, map[string]any{"webhook_url": "http://x"})
	require.ErrorContains(t, err, `"url" is required`)

	// Missing required, unknown key, non-string value.
	require.ErrorContains(t, ValidateConfig(KindTelegram, map[string]any{"bot_token": "t"}), `"chat_id" is required`)
	require.ErrorContains(t, ValidateConfig(KindWebhook, map[string]any{"url": "http://x", "token": "t"}), `unknown config key "token"`)
	require.ErrorContains(t, ValidateConfig(KindServerChan, map[string]any{"key": 123}), `must be a string`)
	require.ErrorContains(t, ValidateConfig(KindWebhook, map[string]any{"url": "  "}), `must not be empty`)
	require.ErrorContains(t, ValidateConfig("sms", map[string]any{}), `unknown channel kind`)
}
