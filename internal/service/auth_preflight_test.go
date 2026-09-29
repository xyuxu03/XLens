package service

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

// TestPreflightAuth guards 批次 A4: an expired session must surface as an
// auth_invalid scan event instead of a silently green scan.
func TestPreflightAuth(t *testing.T) {
	newStore := func() *mem.Store {
		st := mem.New()
		require.NoError(t, st.CreateProject(context.Background(), &asset.Project{ID: "p1", Name: "one"}))
		require.NoError(t, st.CreateScan(context.Background(), &model.Scan{
			ID: "s1", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "dns",
			Status: model.ScanRunning,
		}))
		return st
	}
	auth := policy.AuthOptions{Cookies: "session=expired"}
	log := slog.Default()

	t.Run("rejected cookie fires auth_invalid", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Cookie") != "session=valid" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(srv.Close)
		st := newStore()
		preflightAuth(context.Background(), st, "s1", srv.Listener.Addr().String(), auth, log)
		evs, err := st.ListEvents(context.Background(), "s1", 0, 10)
		require.NoError(t, err)
		require.NotEmpty(t, evs, "auth_invalid event must land")
		require.Equal(t, EvAuthInvalid, evs[0].Type)
		require.EqualValues(t, http.StatusUnauthorized, evs[0].Payload["status"])
	})

	t.Run("valid cookie stays silent", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Cookie") != "session=expired" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(srv.Close)
		st := newStore()
		preflightAuth(context.Background(), st, "s1", srv.Listener.Addr().String(), auth, log)
		evs, err := st.ListEvents(context.Background(), "s1", 0, 10)
		require.NoError(t, err)
		require.Empty(t, evs)
	})

	t.Run("no listener is not an error", func(t *testing.T) {
		st := newStore()
		preflightAuth(context.Background(), st, "s1", "127.0.0.1:1", auth, log)
		_, err := st.ListEvents(context.Background(), "s1", 0, 10)
		require.NoError(t, err)
	})
}
