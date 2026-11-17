package ai_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/ai"
)

func TestModelEndpointRequiresAllowPrivateAndRefusesRedirect(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = fmt.Fprint(w, `{"data":[{"id":"m1"}]}`)
	}))
	defer srv.Close()
	_, err := ai.DiscoverModels(context.Background(), ai.Config{Provider: "openai", BaseURL: srv.URL})
	require.ErrorIs(t, err, ai.ErrInvalidInput)
	require.Zero(t, hits.Load())

	models, err := ai.DiscoverModels(context.Background(), ai.Config{Provider: "openai", BaseURL: srv.URL, AllowPrivate: true})
	require.NoError(t, err)
	require.Len(t, models, 1)
	require.Equal(t, int32(1), hits.Load())

	var redirectedHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirectedHits.Add(1)
		_, _ = fmt.Fprint(w, `{"data":[{"id":"should-not-load"}]}`)
	}))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirect.Close()
	_, err = ai.DiscoverModels(context.Background(), ai.Config{Provider: "openai", BaseURL: redirect.URL, AllowPrivate: true})
	require.Error(t, err)
	require.Zero(t, redirectedHits.Load())
}

func TestSavedModelKeyIsBoundToOrigin(t *testing.T) {
	var authorization string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		_, _ = fmt.Fprint(w, `{"data":[{"id":"m1"}]}`)
	}))
	defer srv.Close()
	saved := ai.Config{
		Enabled: true, Provider: "openai", BaseURL: "https://old.example.com/v1", Model: "m1",
		APIKey: "old-secret", AllowPrivate: true, TimeoutSeconds: 30, MaxOutputTokens: 512,
	}
	raw, err := json.Marshal(saved)
	require.NoError(t, err)
	settings := savedConfigSettings{"ai.runtime": string(raw)}
	svc := ai.NewService(nil, settings, nil, nil)
	updated, err := svc.UpdateConfig(context.Background(), ai.Config{
		Enabled: true, Provider: "openai", BaseURL: srv.URL + "/v1", Model: "m1",
		AllowPrivate: true, TimeoutSeconds: 30, MaxOutputTokens: 512,
	})
	require.NoError(t, err)
	require.False(t, updated.APIKeySet)
	_, err = svc.DiscoverModels(context.Background(), ai.Config{})
	require.NoError(t, err)
	require.Empty(t, authorization)

	// A path-only update at the same origin may retain a key.
	settings = savedConfigSettings{}
	svc = ai.NewService(nil, settings, nil, nil)
	_, err = svc.UpdateConfig(context.Background(), ai.Config{
		Enabled: true, Provider: "openai", BaseURL: srv.URL + "/v1", Model: "m1", APIKey: "same-origin",
		AllowPrivate: true, TimeoutSeconds: 30, MaxOutputTokens: 512,
	})
	require.NoError(t, err)
	updated, err = svc.UpdateConfig(context.Background(), ai.Config{
		Enabled: true, Provider: "openai", BaseURL: srv.URL + "/v2", Model: "m1",
		AllowPrivate: true, TimeoutSeconds: 30, MaxOutputTokens: 512,
	})
	require.NoError(t, err)
	require.True(t, updated.APIKeySet)
}
