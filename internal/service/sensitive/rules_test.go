package sensitive_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sens "github.com/xyuxu/xlens/internal/capability/sensitive"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service/sensitive"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func newRuleFixture(t *testing.T) (*sensitive.RuleService, *storage.Store, *sql.DB, context.Context) {
	t.Helper()
	store, db := storagetest.OpenWithDB(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: now}))
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p2", Name: "p2", CreatedAt: now}))
	svc := sensitive.NewRuleService(storage.NewSensitiveRuleRepo(db), sensitive.WithClock(func() time.Time { return now }))
	return svc, store, db, ctx
}

func customSpec(id, name, pattern string) sens.RuleSpec {
	return sens.RuleSpec{
		ID: id, Name: name, Pattern: pattern,
		Severity: "high", Description: "test rule",
	}
}

func ids(engine *sens.Engine) map[string]bool {
	out := map[string]bool{}
	for _, rule := range engine.Rules() {
		out[rule.ID] = true
	}
	return out
}

func TestRuleCRUDAndProjectIsolation(t *testing.T) {
	svc, _, _, ctx := newRuleFixture(t)
	p1, p2 := "p1", "p2"

	global, err := svc.CreateRule(ctx, nil, customSpec("global-token", "Global Token", `GLOBAL-[0-9]{4}`))
	require.NoError(t, err)
	require.Nil(t, global.ProjectID)

	r1, err := svc.CreateRule(ctx, &p1, customSpec("p1-token", "Project Token", `P1-[0-9]{4}`))
	require.NoError(t, err)
	require.NotNil(t, r1.ProjectID)
	require.Equal(t, "p1", *r1.ProjectID)

	// Duplicate names are scoped globally/project-locally.
	_, err = svc.CreateRule(ctx, &p1, customSpec("p1-token-2", "Project Token", `P1B-[0-9]{4}`))
	require.ErrorIs(t, err, sensitive.ErrRuleExists)
	_, err = svc.CreateRule(ctx, nil, customSpec("global-token-2", "Global Token", `GLOBALB-[0-9]{4}`))
	require.ErrorIs(t, err, sensitive.ErrRuleExists)
	_, err = svc.CreateRule(ctx, &p2, customSpec("p2-token", "Project Token", `P2-[0-9]{4}`))
	require.NoError(t, err, "same name is allowed in another project")

	// A project can read global + its own rules, never another project's.
	list1, err := svc.ListForProject(ctx, p1, sensitive.RuleQuery{Source: sensitive.SourceCustom})
	require.NoError(t, err)
	require.Len(t, list1, 2)
	_, err = svc.GetRule(ctx, p2, r1.ID)
	require.ErrorIs(t, err, sensitive.ErrRuleNotFound)

	// Project updates only its own local rule.
	updated, err := svc.UpdateRule(ctx, p1, r1.ID, customSpec(r1.ID, "Project Token v2", `P1V2-[0-9]{4}`))
	require.NoError(t, err)
	require.Equal(t, "Project Token v2", updated.Name)
	_, err = svc.UpdateRule(ctx, p2, r1.ID, customSpec(r1.ID, "nope", `NOPE`))
	require.ErrorIs(t, err, sensitive.ErrRuleNotFound)
	_, err = svc.UpdateRule(ctx, p1, global.ID, customSpec(global.ID, "nope", `NOPE`))
	require.ErrorIs(t, err, sensitive.ErrGlobalRuleReadOnly)
	require.ErrorIs(t, svc.DeleteRule(ctx, p1, global.ID), sensitive.ErrGlobalRuleReadOnly)

	// Builtin rules are visible read-only.
	builtin, err := svc.GetRule(ctx, p1, "builtin:aws-access-key-id")
	require.NoError(t, err)
	require.Equal(t, sensitive.SourceBuiltin, builtin.Source)

	count, err := svc.CountForProject(ctx, p1, sensitive.RuleQuery{Source: sensitive.SourceCustom})
	require.NoError(t, err)
	require.Equal(t, 2, count)

	require.NoError(t, svc.DeleteRule(ctx, p1, r1.ID))
	_, err = svc.GetRule(ctx, p1, r1.ID)
	require.ErrorIs(t, err, sensitive.ErrRuleNotFound)
}

func TestRuleValidation(t *testing.T) {
	svc, _, _, ctx := newRuleFixture(t)
	p1 := "p1"
	cases := []struct {
		name string
		spec sens.RuleSpec
	}{
		{"bad id", sens.RuleSpec{ID: "bad id", Name: "x", Pattern: `x`, Severity: "high"}},
		{"empty name", sens.RuleSpec{ID: "r1", Pattern: `x`, Severity: "high"}},
		{"empty pattern", sens.RuleSpec{ID: "r2", Name: "x", Severity: "high"}},
		{"bad regex", sens.RuleSpec{ID: "r3", Name: "x", Pattern: `(`, Severity: "high"}},
		{"empty match", sens.RuleSpec{ID: "r4", Name: "x", Pattern: `.*`, Severity: "high"}},
		{"bad severity", sens.RuleSpec{ID: "r5", Name: "x", Pattern: `x`, Severity: "bogus"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.CreateRule(ctx, &p1, tc.spec)
			require.ErrorIs(t, err, sensitive.ErrInvalidRule)
		})
	}

	generated, err := svc.CreateRule(ctx, &p1, sens.RuleSpec{
		Name: "Generated", Pattern: `GEN-[0-9]{4}`, Keywords: []string{" GEN ", ""}, Severity: "",
	})
	require.NoError(t, err)
	require.NotEmpty(t, generated.ID)
	require.Equal(t, "medium", generated.Severity)
	require.Equal(t, []string{"gen"}, generated.Keywords)
}

func TestEnableDisableOverridesAndEngineSnapshot(t *testing.T) {
	svc, _, _, ctx := newRuleFixture(t)
	p1, p2 := "p1", "p2"

	global, err := svc.CreateRule(ctx, nil, customSpec("global-token", "Global Token", `GLOBAL-[0-9]{4}`))
	require.NoError(t, err)
	project, err := svc.CreateRule(ctx, &p1, customSpec("project-token", "Project Token", `PROJ-[0-9]{4}`))
	require.NoError(t, err)

	engine1, err := svc.EngineForProject(ctx, p1)
	require.NoError(t, err)
	require.True(t, ids(engine1)[global.ID])
	require.True(t, ids(engine1)[project.ID])
	require.True(t, ids(engine1)["aws-access-key-id"])

	// The old snapshot is immutable.
	require.NoError(t, svc.SetEnabled(ctx, p1, "builtin:aws-access-key-id", false))
	require.True(t, ids(engine1)["aws-access-key-id"])
	require.NoError(t, svc.SetEnabled(ctx, p1, global.ID, false))
	require.True(t, ids(engine1)[global.ID])

	engine2, err := svc.EngineForProject(ctx, p1)
	require.NoError(t, err)
	require.False(t, ids(engine2)["aws-access-key-id"])
	require.False(t, ids(engine2)[global.ID])
	require.True(t, ids(engine2)[project.ID])

	// Another project is unaffected by p1 overrides.
	engineOther, err := svc.EngineForProject(ctx, p2)
	require.NoError(t, err)
	require.True(t, ids(engineOther)["aws-access-key-id"])
	require.True(t, ids(engineOther)[global.ID])
	require.False(t, ids(engineOther)[project.ID])

	// Project-local rule enable/disable updates the rule row itself.
	require.NoError(t, svc.SetEnabled(ctx, p1, project.ID, false))
	engine3, err := svc.EngineForProject(ctx, p1)
	require.NoError(t, err)
	require.False(t, ids(engine3)[project.ID])
	enabledFalse := false
	list, err := svc.ListForProject(ctx, p1, sensitive.RuleQuery{Enabled: &enabledFalse, Source: sensitive.SourceCustom})
	require.NoError(t, err)
	require.Len(t, list, 2) // disabled global + disabled project
	enabledTrue := true
	list, err = svc.ListForProject(ctx, p1, sensitive.RuleQuery{Enabled: &enabledTrue, Source: sensitive.SourceCustom})
	require.NoError(t, err)
	require.Empty(t, list)

	require.NoError(t, svc.SetEnabled(ctx, p1, project.ID, true))
	engine4, err := svc.EngineForProject(ctx, p1)
	require.NoError(t, err)
	require.True(t, ids(engine4)[project.ID])

	// A custom rule is actually compiled into the snapshot.
	findings := engine4.Scan(ctx, sens.Body{URL: "https://example.com/app.js", Data: []byte("value PROJ-1234 here")})
	require.Len(t, findings.Findings, 1)
	require.Equal(t, project.ID, findings.Findings[0].RuleID)

	overrides, err := svc.ListOverrides(ctx, p1)
	require.NoError(t, err)
	require.Len(t, overrides, 2) // builtin + global custom
	require.ErrorIs(t, svc.SetEnabled(ctx, p1, "builtin:does-not-exist", false), sensitive.ErrRuleNotFound)
	require.ErrorIs(t, svc.SetEnabled(ctx, p1, "missing-custom", false), sensitive.ErrRuleNotFound)
}

func TestAssetDeleteCascadesFindingTriage(t *testing.T) {
	svc, store, db, ctx := newRuleFixture(t)
	_ = svc
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, store.UpsertAsset(ctx, &asset.Asset{
		ID: "a1", ProjectID: "p1", Type: asset.TypeDomain, Value: "example.com",
		Attrs: map[string]any{}, Tags: []string{}, FirstSeen: now, LastSeen: now,
	}))
	pageRepo := storage.NewPageWatchRepo(db)
	require.NoError(t, pageRepo.SetFindingTriage(ctx, &storage.FindingTriage{
		ProjectID: "p1", AssetID: "a1", Status: "new", CreatedAt: now, UpdatedAt: now,
	}))
	_, err := pageRepo.GetFindingTriage(ctx, "p1", "a1")
	require.NoError(t, err)
	n, err := store.DeleteAssets(ctx, []string{"a1"})
	require.NoError(t, err)
	require.Equal(t, 1, n)
	_, err = pageRepo.GetFindingTriage(ctx, "p1", "a1")
	require.ErrorIs(t, err, storage.ErrFindingTriageNotFound)
}

func TestRuleListFiltersAndUnknown(t *testing.T) {
	svc, _, _, ctx := newRuleFixture(t)
	p1 := "p1"
	_, err := svc.CreateRule(ctx, &p1, customSpec("alpha-token", "Alpha", `ALPHA-[0-9]{4}`))
	require.NoError(t, err)
	list, err := svc.ListForProject(ctx, p1, sensitive.RuleQuery{Search: "alpha", Source: sensitive.SourceCustom})
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "alpha-token", list[0].ID)
	_, err = svc.GetRule(ctx, p1, "not-a-rule")
	require.ErrorIs(t, err, sensitive.ErrRuleNotFound)
	require.Error(t, svc.SetEnabled(ctx, "", "builtin:aws-access-key-id", false))
}
