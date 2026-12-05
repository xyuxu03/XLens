package scan

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/netx"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestPreflightAuth guards 批次 A4: an expired session must surface as an
// auth_invalid scan event instead of a silently green scan.
func TestPreflightAuth(t *testing.T) {
	newStore := func(t *testing.T) *storage.Store {
		// storagetest.Open skips via the passed t when PostgreSQL is not
		// configured, so it must receive the SUBTEST's t — skipping the
		// parent from a subtest corrupts the runner.
		st := storagetest.Open(t)
		require.NoError(t, st.CreateProject(context.Background(), &asset.Project{ID: "p1", Name: "one"}))
		require.NoError(t, st.CreateTargetSet(context.Background(), &model.TargetSet{
			ID: "ts1", ProjectID: "p1", Name: "ts1", Origin: "inline", CreatedAt: time.Now(),
		}, nil))
		require.NoError(t, st.CreateScan(context.Background(), &model.Scan{
			ID: "s1", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "dns",
			Status: model.ScanRunning,
		}))
		return st
	}
	auth := policy.AuthOptions{Cookies: "session=expired"}
	log := slog.Default()
	allowLocal := netx.WithRules(context.Background(), netx.Rules{
		AllowIP: func(netip.Addr) bool { return true },
	})

	t.Run("rejected cookie fires auth_invalid", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Cookie") != "session=valid" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(srv.Close)
		st := newStore(t)
		preflightAuth(allowLocal, st, "s1", srv.Listener.Addr().String(), auth, log)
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
		st := newStore(t)
		preflightAuth(allowLocal, st, "s1", srv.Listener.Addr().String(), auth, log)
		evs, err := st.ListEvents(context.Background(), "s1", 0, 10)
		require.NoError(t, err)
		require.Empty(t, evs)
	})

	t.Run("no listener is not an error", func(t *testing.T) {
		st := newStore(t)
		preflightAuth(allowLocal, st, "s1", "127.0.0.1:1", auth, log)
		_, err := st.ListEvents(context.Background(), "s1", 0, 10)
		require.NoError(t, err)
	})

	t.Run("default policy denies loopback before dialing", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
		}))
		t.Cleanup(srv.Close)
		st := newStore(t)
		preflightAuth(context.Background(), st, "s1", srv.Listener.Addr().String(), auth, log)
		require.Zero(t, hits.Load())
		evs, err := st.ListEvents(context.Background(), "s1", 0, 10)
		require.NoError(t, err)
		require.Empty(t, evs)
	})
}
