package storage_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// TestObservationProjectScopeAndBounds exercises the optional ProjectID
// filter directly against PostgreSQL. Observations carry no project column, so
// the store scopes them through the owning scan; a same-named subject in
// another project must never leak into the result.
func TestObservationProjectScopeAndBounds(t *testing.T) {
	st, ctx := newStore(t)
	now := time.Now().UTC()

	projects := []string{"p1", "p2"}
	for _, pid := range projects {
		require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: pid, Name: pid, CreatedAt: now}))
		tsID := "ts-" + pid
		require.NoError(t, st.CreateTargetSet(ctx, &model.TargetSet{
			ID: tsID, ProjectID: pid, Name: tsID, Origin: "inline", CreatedAt: now,
		}, nil))
		require.NoError(t, st.CreateScan(ctx, &model.Scan{
			ID: "sc-" + pid, ProjectID: pid, TargetSetID: tsID,
			Pipeline: "dns", Status: model.ScanCompleted, CreatedAt: now,
		}))
	}
	for i, pid := range projects {
		require.NoError(t, st.RecordObservation(ctx, &model.Observation{
			ID: "o-" + pid, ScanID: "sc-" + pid, StageID: "st", Capability: "resolve",
			SubjectType: asset.TypeSubdomain, SubjectValue: "www.example.com",
			State: "alive", ObservedAt: now.Add(time.Duration(i) * time.Minute),
		}))
	}

	all, err := st.ListObservations(ctx, model.ObservationQuery{SubjectValue: "www.example.com"})
	require.NoError(t, err)
	require.Len(t, all, 2, "unscoped read sees both projects")

	onlyP1, err := st.ListObservations(ctx, model.ObservationQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Len(t, onlyP1, 1)
	require.Equal(t, "sc-p1", onlyP1[0].ScanID)

	// ProjectID composes with the other filters instead of replacing them.
	none, err := st.ListObservations(ctx, model.ObservationQuery{ProjectID: "p1", Capability: "port_scan"})
	require.NoError(t, err)
	require.Empty(t, none)

	// Limit is bounded and a negative offset is normalized to zero.
	bounded, err := st.ListObservations(ctx, model.ObservationQuery{ProjectID: "p1", Limit: 1, Offset: -5})
	require.NoError(t, err)
	require.Len(t, bounded, 1)
	require.Equal(t, "o-p1", bounded[0].ID)
}
