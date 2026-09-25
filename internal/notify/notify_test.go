package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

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
	require.NoError(t, Send(context.Background(), srv.Client(), KindWebhook, cfg, msg))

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
	err := Send(context.Background(), srv.Client(), KindWebhook, map[string]any{"url": srv.URL}, Message{Title: "x"})
	require.Error(t, err)
}

func TestFeishuAndDingTalkShapes(t *testing.T) {
	var feishu map[string]any
	fs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&feishu)
	}))
	defer fs.Close()
	require.NoError(t, Send(context.Background(), fs.Client(), KindFeishu, map[string]any{"webhook_url": fs.URL}, Message{Title: "完成", Lines: []string{"1"}}))
	require.Equal(t, "text", feishu["msg_type"])

	// DingTalk with a secret appends sign + timestamp to the URL.
	var seenURL string
	ds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenURL = r.URL.String()
	}))
	defer ds.Close()
	require.NoError(t, Send(context.Background(), ds.Client(), KindDingTalk, map[string]any{"webhook_url": ds.URL, "secret": "SEC"}, Message{Title: "t", Lines: []string{"l"}}))
	require.Contains(t, seenURL, "timestamp=")
	require.Contains(t, seenURL, "sign=")
}

func TestUnknownKind(t *testing.T) {
	require.Error(t, Send(context.Background(), http.DefaultClient, "sms", nil, Message{}))
	require.Error(t, Send(context.Background(), http.DefaultClient, KindWebhook, map[string]any{}, Message{}))
}
