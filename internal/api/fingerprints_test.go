package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/fingerprint"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/rules"
)

type fpMemStore struct{ items []fingerprint.Rule }

func (s *fpMemStore) ListFingerprintRules(context.Context) ([]fingerprint.Rule, error) {
	return s.items, nil
}
func (s *fpMemStore) CreateFingerprintRule(_ context.Context, rule *fingerprint.Rule) error {
	s.items = append(s.items, *rule)
	return nil
}
func (s *fpMemStore) UpdateFingerprintRule(context.Context, *fingerprint.Rule) error { return nil }
func (s *fpMemStore) DeleteFingerprintRules(context.Context, []string) (int, error)  { return 0, nil }
func (s *fpMemStore) BulkCreateFingerprintRules(_ context.Context, rules []fingerprint.Rule) (int, error) {
	s.items = append(s.items, rules...)
	return len(rules), nil
}

// TestListFingerprintsPaginatesAndSearches verifies the console library is
// served from the operator-managed table (seeded on first boot) with
// server-side search and pagination.
func TestListFingerprintsPaginatesAndSearches(t *testing.T) {
	now := time.Now().UTC()
	store := &fpMemStore{items: []fingerprint.Rule{
		{ID: "fp_1", Name: "WordPress", Field: fingerprint.FieldBody, Pattern: "/wp-content/", CreatedAt: now, UpdatedAt: now},
		{ID: "fp_2", Name: "Nginx", Field: fingerprint.FieldServer, Pattern: "nginx", CreatedAt: now, UpdatedAt: now},
	}}
	router := &Router{svc: &service.Services{Fingerprints: rules.NewFingerprintService(store)}}

	ctx, recorder := ruleTestContext(http.MethodGet, "/?limit=50&offset=0", nil)
	router.listFingerprints(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)

	var page struct {
		Items []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Field   string `json:"field"`
			Pattern string `json:"pattern"`
		} `json:"items"`
		Total int `json:"total"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &page))
	require.Equal(t, 2, page.Total)
	require.Len(t, page.Items, 2)

	ctx, recorder = ruleTestContext(http.MethodGet, "/?q=wordpress&limit=50", nil)
	router.listFingerprints(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &page))
	require.Equal(t, 1, page.Total)
	require.Equal(t, "fp_1", page.Items[0].ID)
	require.Contains(t, strings.ToLower(page.Items[0].Name), "wordpress")
}
