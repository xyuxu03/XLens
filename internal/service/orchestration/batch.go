package orchestration

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/scan"
)

// BatchService creates one independent Scan per primary target. The batch is
// a thin grouping: a noisy target's scan can fail, pause or cancel without
// touching its siblings (the ARL batch/task isolation model).
type BatchService struct {
	store model.BatchStore
	scans *scan.ScanService
	now   func() time.Time
}

func NewBatchService(store model.BatchStore, scans *scan.ScanService) *BatchService {
	return &BatchService{store: store, scans: scans, now: time.Now}
}

// CreateBatchRequest is the multi-target submission payload.
type CreateBatchRequest struct {
	ProjectID string          `json:"project_id"`
	Name      string          `json:"name"`
	Targets   []string        `json:"targets"`
	Strategy  string          `json:"strategy"`
	Preset    string          `json:"preset,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Override  json.RawMessage `json:"override,omitempty"`
	Confirm   bool            `json:"confirm"`
}

// BatchView is the read model: the batch header, its child scans, and any
// per-target creation errors (a partial create is still useful).
type BatchView struct {
	Batch                *model.Batch                      `json:"batch,omitempty"`
	Scans                []*model.Scan                     `json:"scans"`
	Errors               map[string]string                 `json:"errors,omitempty"`
	RequiresConfirmation bool                              `json:"requires_confirmation,omitempty"`
	Estimates            map[string]*scan.CreateScanResult `json:"estimates,omitempty"`
}

// BatchResults aggregates per-type counts across child scans.
type BatchResults struct {
	Batch       *model.Batch      `json:"batch"`
	Scans       []*model.Scan     `json:"scans"`
	AssetCounts map[string]int    `json:"asset_counts"`
	Total       int               `json:"total"`
	Errors      map[string]string `json:"errors,omitempty"`
}

func newBatchID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		return "batch_" + hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("batch_%d", time.Now().UnixNano())
}

// Create fans a multi-target submission out into independent scans.
func (s *BatchService) Create(ctx context.Context, req CreateBatchRequest) (*BatchView, error) {
	if len(req.Targets) == 0 {
		return nil, contract.Invalid("targets is required")
	}
	if s.store == nil || s.scans == nil {
		return nil, errors.New("batch support is not configured")
	}
	// Expansion confirmation is a safety boundary, not a UI preference. Plan
	// every target before creating the batch or any child scan so an unconfirmed
	// oversized CIDR cannot slip through the multi-target path.
	if !req.Confirm {
		preview := &BatchView{Scans: []*model.Scan{}, Estimates: map[string]*scan.CreateScanResult{}}
		for _, target := range req.Targets {
			estimate, err := s.scans.Estimate(ctx, scan.CreateScanRequest{
				ProjectID: req.ProjectID,
				Name:      req.Name,
				Targets:   []string{target},
				Strategy:  req.Strategy,
				Preset:    req.Preset,
				Params:    req.Params,
				Override:  req.Override,
			})
			if err != nil {
				return nil, err
			}
			preview.Estimates[target] = estimate
			preview.RequiresConfirmation = preview.RequiresConfirmation || estimate.RequiresConfirmation
		}
		if preview.RequiresConfirmation {
			return preview, scan.ErrConfirmationRequired
		}
	}
	b := &model.Batch{
		ID:          newBatchID(),
		ProjectID:   req.ProjectID,
		Name:        req.Name,
		Strategy:    req.Strategy,
		Preset:      req.Preset,
		Params:      req.Params,
		Override:    req.Override,
		Status:      model.BatchPending,
		TargetCount: len(req.Targets),
		CreatedAt:   s.now().UTC(),
	}
	if err := s.store.CreateBatch(ctx, b); err != nil {
		return nil, err
	}

	view := &BatchView{Batch: b, Errors: map[string]string{}}
	for _, target := range req.Targets {
		res, err := s.scans.Create(ctx, scan.CreateScanRequest{
			ProjectID: req.ProjectID,
			Name:      req.Name,
			Targets:   []string{target},
			Strategy:  req.Strategy,
			Preset:    req.Preset,
			Params:    req.Params,
			Override:  req.Override,
			Confirm:   req.Confirm,
			BatchID:   b.ID,
		})
		if err != nil {
			if errors.Is(err, scan.ErrConfirmationRequired) {
				view.Errors[target] = "confirmation required"
			} else {
				view.Errors[target] = err.Error()
			}
			continue
		}
		if res != nil && res.Scan != nil {
			view.Scans = append(view.Scans, res.Scan)
			b.ScanIDs = append(b.ScanIDs, res.Scan.ID)
		}
	}
	switch {
	case len(view.Scans) == 0:
		b.Status = model.BatchFailed
	case len(view.Errors) > 0:
		b.Status = model.BatchPartial
	default:
		b.Status = model.BatchRunning
	}
	if b.Status.Terminal() {
		now := s.now().UTC()
		b.FinishedAt = &now
	}
	_ = s.store.UpdateBatchStatus(ctx, b.ID, b.Status, b.FinishedAt)
	return view, nil
}

func (s *BatchService) resolve(ctx context.Context, ref string) (*model.Batch, error) {
	if n, err := strconv.Atoi(ref); err == nil {
		return s.store.GetBatchBySeq(ctx, n)
	}
	return s.store.GetBatch(ctx, ref)
}

// Get returns the batch with its child scans and a refreshed aggregate status.
func (s *BatchService) Get(ctx context.Context, ref string) (*BatchView, error) {
	if s.store == nil {
		return nil, errors.New("batch support is not configured")
	}
	b, err := s.resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	scans, err := s.scans.List(ctx, model.ScanQuery{BatchID: b.ID, Limit: 1000})
	if err != nil {
		return nil, err
	}
	b.ScanIDs = make([]string, 0, len(scans))
	for _, sc := range scans {
		b.ScanIDs = append(b.ScanIDs, sc.ID)
	}
	s.refreshStatus(ctx, b, scans)
	return &BatchView{Batch: b, Scans: scans}, nil
}

// List returns batches for a project.
func (s *BatchService) List(ctx context.Context, projectID string, limit, offset int) ([]*model.Batch, error) {
	if s.store == nil {
		return nil, errors.New("batch support is not configured")
	}
	batches, err := s.store.ListBatches(ctx, projectID, limit, offset)
	if err != nil {
		return nil, err
	}
	for _, b := range batches {
		scans, err := s.scans.List(ctx, model.ScanQuery{BatchID: b.ID, Limit: 1000})
		if err == nil {
			for _, sc := range scans {
				b.ScanIDs = append(b.ScanIDs, sc.ID)
			}
			s.refreshStatus(ctx, b, scans)
		}
	}
	return batches, nil
}

// Stop cancels every non-terminal child scan. Already-terminal children are
// left untouched.
func (s *BatchService) Stop(ctx context.Context, ref string) (*BatchView, error) {
	view, err := s.Get(ctx, ref)
	if err != nil {
		return nil, err
	}
	stopped := 0
	for _, sc := range view.Scans {
		if sc.Status.Terminal() {
			continue
		}
		if err := s.scans.Cancel(ctx, sc.ID); err != nil {
			continue
		}
		stopped++
	}
	if stopped > 0 {
		now := s.now().UTC()
		_ = s.store.UpdateBatchStatus(ctx, view.Batch.ID, model.BatchCancelled, &now)
		view.Batch.Status = model.BatchCancelled
		view.Batch.FinishedAt = &now
	}
	return view, nil
}

// Results aggregates per-type counts across the batch's child scans.
func (s *BatchService) Results(ctx context.Context, ref string) (*BatchResults, error) {
	view, err := s.Get(ctx, ref)
	if err != nil {
		return nil, err
	}
	out := &BatchResults{Batch: view.Batch, Scans: view.Scans, AssetCounts: map[string]int{}}
	for _, sc := range view.Scans {
		sum, err := s.scans.Summary(ctx, sc.ID)
		if err != nil {
			continue
		}
		for typ, n := range sum.AssetCounts {
			out.AssetCounts[typ] += n
			out.Total += n
		}
	}
	return out, nil
}

// refreshStatus derives the aggregate status from child scans. The batch is
// terminal only when every child is terminal.
func (s *BatchService) refreshStatus(ctx context.Context, b *model.Batch, scans []*model.Scan) {
	if len(scans) == 0 {
		return
	}
	active := 0
	completed, failed, cancelled := 0, 0, 0
	for _, sc := range scans {
		if !sc.Status.Terminal() {
			active++
			continue
		}
		switch sc.Status {
		case model.ScanCompleted:
			completed++
		case model.ScanFailed:
			failed++
		case model.ScanCancelled:
			cancelled++
		}
	}
	var next model.BatchStatus
	if active > 0 {
		next = model.BatchRunning
	} else {
		switch {
		case failed == len(scans):
			next = model.BatchFailed
		case cancelled == len(scans):
			next = model.BatchCancelled
		case completed == len(scans):
			next = model.BatchCompleted
		default:
			next = model.BatchPartial
		}
	}
	if next == b.Status {
		return
	}
	b.Status = next
	if next.Terminal() {
		now := s.now().UTC()
		b.FinishedAt = &now
	}
	_ = s.store.UpdateBatchStatus(ctx, b.ID, next, b.FinishedAt)
}
