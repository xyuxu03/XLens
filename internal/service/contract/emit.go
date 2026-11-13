package contract

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/merger"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/worker"
)

// EmitStore is the persistence surface the emit factory needs: the scanner
// store plus the asset upserts the merger performs. storage.Store (SQLite)
// satisfies it; tests use storage/storagetest.
type EmitStore interface {
	model.Store
	asset.Store
}

// NewEmitFactory builds the worker emit factory: per job it constructs a
// Finding Merger bound to the job's project/scan/stage, the project's scope
// and egress policy, the scan's scope enforcement mode, and bumps the shared
// stage findings counter on every ingested finding (the scheduler folds the
// counter into Stage.Findings).
func NewEmitFactory(store EmitStore, projects asset.ProjectStore, findings *count.StageFindings, log *slog.Logger) worker.EmitFactory {
	if findings == nil {
		findings = count.NewStageFindings()
	}
	if log == nil {
		log = slog.Default()
	}
	return func(ctx context.Context, job *model.Job) (model.EmitFunc, error) {
		scan, err := store.GetScan(ctx, job.ScanID)
		if err != nil {
			return nil, err
		}
		proj, err := projects.GetProject(ctx, scan.ProjectID)
		if err != nil {
			return nil, err
		}
		scope, err := merger.NewScope(proj.ScopeDomains, proj.ScopeCIDRs)
		if err != nil {
			return nil, err
		}
		enforcement := ""
		if len(scan.Policy) > 0 {
			var pol struct {
				Target struct {
					ScopeEnforcement string `json:"scope_enforcement"`
				} `json:"target"`
			}
			if json.Unmarshal(scan.Policy, &pol) == nil {
				enforcement = pol.Target.ScopeEnforcement
			}
		}
		m := merger.New(store, merger.Config{
			ProjectID:   scan.ProjectID,
			ScanID:      job.ScanID,
			StageID:     job.StageID,
			Capability:  job.Capability,
			Scope:       scope,
			Enforcement: enforcement,
			Egress:      EgressFromProject(proj.EgressPolicy),
		}, log)
		return func(ctx context.Context, f asset.Finding) error {
			ok, err := m.Process(ctx, f)
			if ok {
				findings.Inc(job.StageID)
				// Domain discovery event (ADR 0009): every ingested finding
				// is one row of the run's discovery timeline (SSE/event log).
				_, _ = store.AppendEvent(ctx, &model.ScanEvent{
					ScanID:    job.ScanID,
					Type:      scheduler.EvAssetDiscovered,
					Payload:   map[string]any{"asset_type": string(f.Type), "value": f.Value, "source": f.Source},
					CreatedAt: time.Now(),
				})
			}
			return err
		}, nil
	}
}
