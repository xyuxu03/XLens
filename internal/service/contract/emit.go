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

// EmitStore is the persistence surface the service layer needs: the scanner
// store, the asset upserts the merger performs, and the batched target reads
// used to decorate scan pages. storage.Store (PostgreSQL) satisfies it; tests
// use storage/storagetest.
type EmitStore interface {
	model.Store
	asset.Store
	// GetTargetSetsByIDs loads several target sets by id in one query
	// (unknown ids are absent from the result). It is the page-shaped
	// counterpart of GetTargetSet for scan-list decoration.
	GetTargetSetsByIDs(ctx context.Context, ids []string) ([]*model.TargetSet, error)
	// ListTargetValuesBySet returns the first limit targets (by seq) of
	// every referenced set in one query — the batched equivalent of calling
	// ListTargets(setID, 0, limit) per scan.
	ListTargetValuesBySet(ctx context.Context, setIDs []string, limit int) (map[string][]string, error)
}

// FindingBatchWriter is the transactional batch-write surface of the emit
// path. storage.Store implements it: one flushed batch is persisted in ONE
// PostgreSQL transaction (content blobs first, then assets/edges, endpoints,
// observations and events), with the exact single-finding merge semantics.
type FindingBatchWriter interface {
	WriteFindingBatch(
		ctx context.Context,
		blobs []asset.FindingContent,
		assets []*asset.Asset,
		edges []*asset.Edge,
		endpoints []*model.Endpoint,
		observations []*model.Observation,
		events []*model.ScanEvent,
	) error
}

// BatchEmitStore is the persistence surface NewEmitFactory requires: the
// scanner/asset store plus the transactional finding-batch writer. Making the
// batch writer part of the boundary means atomic batches are enforced at
// compile time — there is no sequential fallback to write a flush row by row.
type BatchEmitStore interface {
	EmitStore
	FindingBatchWriter
}

// NewEmitFactory builds the worker emit factory: per job it constructs a
// Finding Merger bound to the job's project/scan/stage, the project's scope
// and egress policy, and the scan's scope enforcement mode — wrapped in a
// per-job buffering emitter (256 findings / 1s windows, forced flush at the
// job's terminal transition). It registers the emitter on the factory ctx so
// the worker's runJob can flush before Complete/Fail; factories invoked
// outside a worker pool (tools, tests) still work — the buffer just never
// sees a worker flush, so those callers must use small batches or pass a
// store writing synchronously themselves.
//
// On every ingested finding the emitter bumps the shared stage findings
// counter at flush time (the scheduler folds the counter into
// Stage.Findings) and appends one domain discovery event (ADR 0009): one
// asset_discovered row per ingested finding of the run's timeline
// (SSE/event log). Unlike the per-finding path, which ignored event write
// errors, a batch flush is all-or-nothing: an event write failure now also
// fails the flush (and therefore the job) — never a half-visible batch.
func NewEmitFactory(store BatchEmitStore, projects asset.ProjectStore, findings *count.StageFindings, log *slog.Logger) worker.EmitFactory {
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
		sink := &findingSink{
			store:    store,
			merger:   m,
			findings: findings,
			job:      job,
		}
		emitter := newBufferedEmitter(sink.flush, ctx, EmitBatchSize, EmitFlushInterval)
		// The worker flushes exactly this emitter before Complete/Fail.
		// Outside a pool the registration is absent and the callback-style
		// user must flush through the returned func's own lifecycle.
		if register, ok := worker.EmitFlushRegistration(ctx); ok {
			register(emitter)
		}
		return emitter.Emit, nil
	}
}

// findingSink is the durable write behind one buffer flush: validate the
// window through the merger, bump the stage counter, build the discovery
// events, then persist all of it atomically through the transactional batch
// writer (required at the NewEmitFactory boundary).
type findingSink struct {
	store    BatchEmitStore
	merger   *merger.Merger
	findings *count.StageFindings
	job      *model.Job
}

func (s *findingSink) flush(ctx context.Context, batch []asset.Finding) error {
	prepped, err := s.merger.PrepareBatch(batch)
	if err != nil {
		return err
	}
	// One domain event per ingested finding (ADR 0009), in emit order; the
	// payload mirrors the per-finding path (raw finding type/value/source).
	events := make([]*model.ScanEvent, 0, len(batch))
	for i, ingested := range prepped.Ingested {
		if !ingested {
			continue
		}
		f := batch[i]
		events = append(events, &model.ScanEvent{
			ScanID:    s.job.ScanID,
			Type:      scheduler.EvAssetDiscovered,
			Payload:   map[string]any{"asset_type": string(f.Type), "value": f.Value, "source": f.Source},
			CreatedAt: time.Now(),
		})
	}
	if err := s.store.WriteFindingBatch(ctx, prepped.Blobs, prepped.Assets, prepped.Edges,
		prepped.Endpoints, prepped.Observations, events); err != nil {
		return err
	}
	// The counter counts durably persisted findings: a rolled-back flush
	// must not inflate Stage.Findings. (The single-finding path bumped it
	// per finding as soon as its writes succeeded.)
	for _, ingested := range prepped.Ingested {
		if ingested {
			s.findings.Inc(s.job.StageID)
		}
	}
	return nil
}
