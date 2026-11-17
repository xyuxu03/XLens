package ai_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/ai"
)

// savedConfigSettings gives the Service a settings store pre-loaded with one
// saved OpenAI config, so DiscoverModels must apply the draft-overlay merge.
type savedConfigSettings map[string]string

func (m savedConfigSettings) GetSetting(_ context.Context, key string) (string, bool, error) {
	v, ok := m[key]
	return v, ok, nil
}
func (m savedConfigSettings) SetSetting(_ context.Context, key, value string) error {
	m[key] = value
	return nil
}

func TestDiscoverModelsUsesDraftOverlay(t *testing.T) {
	var gotAuth string
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"data":[{"id":"m-new"},{"id":"m-old"}]}`)
	}))
	defer srv.Close()

	saved := ai.Config{
		Enabled: true, Provider: "openai",
		BaseURL: "https://should-not-be-used.invalid/v1", Model: "m-old",
		APIKey: "saved-key", AllowPrivate: true, TimeoutSeconds: 30, MaxOutputTokens: 512,
	}
	raw, err := json.Marshal(saved)
	require.NoError(t, err)
	svc := ai.NewService(nil, savedConfigSettings{"ai.runtime": string(raw)}, nil, nil)

	// draft 覆盖 base_url 与 key（模拟表单里还没保存的新值）
	models, err := svc.DiscoverModels(context.Background(), ai.Config{BaseURL: srv.URL + "/v1", APIKey: "draft-key"})
	require.NoError(t, err)
	require.Len(t, models, 2)
	require.Equal(t, "/v1/models", gotPath)
	require.Equal(t, "Bearer draft-key", gotAuth)
	require.Equal(t, "m-new", models[0].ID)
}

func TestDiscoverModelsFallsBackToSavedKey(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"models":{"m1":{"name":"M1"}}}`)
	}))
	defer srv.Close()

	saved := ai.Config{
		Enabled: true, Provider: "openai",
		BaseURL: srv.URL, Model: "m1",
		APIKey: "saved-key", AllowPrivate: true, TimeoutSeconds: 30, MaxOutputTokens: 512,
	}
	raw, err := json.Marshal(saved)
	require.NoError(t, err)
	svc := ai.NewService(nil, savedConfigSettings{"ai.runtime": string(raw)}, nil, nil)

	// 草稿什么都不填 → 用已存的 base_url + key
	models, err := svc.DiscoverModels(context.Background(), ai.Config{})
	require.NoError(t, err)
	require.Len(t, models, 1)
	require.Equal(t, "m1", models[0].ID)
	require.Equal(t, "M1", models[0].Name)
	require.Equal(t, "Bearer saved-key", gotAuth)
}
