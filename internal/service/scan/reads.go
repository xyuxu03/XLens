package scan

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// This file holds the phase-1 read-chain surfaces: the lightweight scan list,
// the detail summary view, the independent observation timeline and the bounded
// event history window. They share one property — every response is bounded and
// every total comes from an aggregate query, never from counting a truncated
// page.

// compactTargetPreview bounds the target preview carried by the lightweight
// scan list and the detail summary: enough to render a title/subtitle, never a
// full 1000-target page.
const compactTargetPreview = 3

// compactErrorSummary bounds the error excerpt in the compact list so a
// pathological error string cannot dominate the payload.
const compactErrorSummary = 240

// compactEventWindowLimit / max mirror the REST bounds for the event window.
const (
	defaultEventWindowLimit = 300
	maxEventWindowLimit     = 1000
)

// Optional storage surfaces. They are asserted at the call site (rather than
// added to model.Store) so minimal test stores keep satisfying the contract.
type stageSummaryLister interface {
	ListStageSummaries(ctx context.Context, scanID string) ([]*model.Stage, error)
}

type observationCounter interface {
	CountObservations(ctx context.Context, q model.ObservationQuery) (int, error)
}

type eventWindowStore interface {
	ListEventWindow(ctx context.Context, scanID string, beforeSeq, afterSeq int64, limit int) ([]*model.ScanEvent, error)
	HasEventBefore(ctx context.Context, scanID string, boundary int64) (bool, error)
	HasEventAfter(ctx context.Context, scanID string, boundary int64) (bool, error)
}

// ---------------------------------------------------------------------------
// Compact scan list (GET /scans?view=compact)
// ---------------------------------------------------------------------------

// ScanCompactItem is the lightweight list row: the identity, project, name,
// pipeline, status, progress, timestamps, a bounded error excerpt and a
// target_count + up to compactTargetPreview target values. The policy snapshot
// and the full target list are deliberately absent.
type ScanCompactItem struct {
	ID            string             `json:"id"`
	Seq           int                `json:"seq"`
	ProjectID     string             `json:"project_id"`
	TargetSetID   string             `json:"target_set_id"`
	BatchID       string             `json:"batch_id,omitempty"`
	ScheduleID    string             `json:"schedule_id,omitempty"`
	Name          string             `json:"name,omitempty"`
	Pipeline      string             `json:"pipeline"`
	Status        model.ScanStatus   `json:"status"`
	Progress      model.ScanProgress `json:"progress"`
	Error         string             `json:"error,omitempty"`
	CreatedAt     time.Time          `json:"created_at"`
	StartedAt     *time.Time         `json:"started_at,omitempty"`
	FinishedAt    *time.Time         `json:"finished_at,omitempty"`
	TargetCount   int                `json:"target_count"`
	TargetPreview []string           `json:"target_preview"`
	// AllowedActions is filled by the API layer from the caller's role and the
	// current status; the write path re-checks it.
	AllowedActions []string `json:"allowed_actions"`
}

// ListCompact returns the lightweight list projection. Target set metadata
// (name, count) and up to three preview values are read in TWO bounded
// queries for the whole page — never one per scan and never the full target
// list.
func (s *ScanService) ListCompact(ctx context.Context, q model.ScanQuery) ([]*ScanCompactItem, error) {
	items, err := s.store.ListScans(ctx, q)
	if err != nil {
		return nil, err
	}
	setIDs := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, sc := range items {
		if sc == nil || sc.TargetSetID == "" {
			continue
		}
		if _, dup := seen[sc.TargetSetID]; dup {
			continue
		}
		seen[sc.TargetSetID] = struct{}{}
		setIDs = append(setIDs, sc.TargetSetID)
	}
	sets := make(map[string]*model.TargetSet, len(setIDs))
	previews := map[string][]string{}
	if len(setIDs) > 0 {
		if list, err := s.store.GetTargetSetsByIDs(ctx, setIDs); err == nil {
			for _, set := range list {
				sets[set.ID] = set
			}
		} else {
			s.log.Warn("compact scan list: read target sets", "err", err)
		}
		if values, err := s.store.ListTargetValuesBySet(ctx, setIDs, compactTargetPreview); err == nil {
			previews = values
		} else {
			s.log.Warn("compact scan list: read target preview", "err", err)
		}
	}
	out := make([]*ScanCompactItem, 0, len(items))
	for _, sc := range items {
		if sc == nil {
			continue
		}
		item := &ScanCompactItem{
			ID:            sc.ID,
			Seq:           sc.Seq,
			ProjectID:     sc.ProjectID,
			TargetSetID:   sc.TargetSetID,
			BatchID:       sc.BatchID,
			ScheduleID:    sc.ScheduleID,
			Pipeline:      sc.Pipeline,
			Status:        sc.Status,
			Progress:      sc.Progress,
			Error:         summarizeError(sc.Error, compactErrorSummary),
			CreatedAt:     sc.CreatedAt,
			StartedAt:     sc.StartedAt,
			FinishedAt:    sc.FinishedAt,
			TargetPreview: []string{},
		}
		if set := sets[sc.TargetSetID]; set != nil {
			item.Name = set.Name
			item.TargetCount = set.Count
		}
		if preview := previews[sc.TargetSetID]; len(preview) > 0 {
			item.TargetPreview = append(item.TargetPreview, preview...)
		}
		out = append(out, item)
	}
	return out, nil
}

func summarizeError(s string, max int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

// ---------------------------------------------------------------------------
// Detail summary (GET /scans/:id?view=summary)
// ---------------------------------------------------------------------------

// ScanSummaryHeader is the task header returned by the summary view. It
// intentionally omits the policy snapshot (which can carry credentials): the
// summary is a read-only status/coverage view, not the execution record.
type ScanSummaryHeader struct {
	ID          string             `json:"id"`
	Seq         int                `json:"seq"`
	ProjectID   string             `json:"project_id"`
	TargetSetID string             `json:"target_set_id"`
	BatchID     string             `json:"batch_id,omitempty"`
	ScheduleID  string             `json:"schedule_id,omitempty"`
	Name        string             `json:"name,omitempty"`
	Pipeline    string             `json:"pipeline"`
	Status      model.ScanStatus   `json:"status"`
	Progress    model.ScanProgress `json:"progress"`
	Error       string             `json:"error,omitempty"`
	CreatedAt   time.Time          `json:"created_at"`
	StartedAt   *time.Time         `json:"started_at,omitempty"`
	FinishedAt  *time.Time         `json:"finished_at,omitempty"`
}

// ScanDetailSummary is the detail summary view: the task header, a stage
// summary (no policy snapshots), the authoritative target total and a bounded
// target preview. It never reads the full target set.
type ScanDetailSummary struct {
	Scan           *ScanSummaryHeader `json:"scan"`
	Stages         []*model.Stage     `json:"stages"`
	TargetCount    int                `json:"target_count"`
	TargetPreview  []string           `json:"target_preview"`
	AllowedActions []string           `json:"allowed_actions"`
}

// GetSummary returns the lightweight detail view. Stage rows are read through
// the summary projection (policy_snapshot is not selected); target metadata and
// a three-value preview are read from the target set in two bounded queries.
func (s *ScanService) GetSummary(ctx context.Context, ref string) (*ScanDetailSummary, error) {
	id, err := s.scanRef(ctx, ref)
	if err != nil {
		return nil, err
	}
	sc, err := s.store.GetScan(ctx, id)
	if err != nil {
		return nil, err
	}
	stages, err := s.stageSummaries(ctx, id)
	if err != nil {
		return nil, err
	}
	header := &ScanSummaryHeader{
		ID:          sc.ID,
		Seq:         sc.Seq,
		ProjectID:   sc.ProjectID,
		TargetSetID: sc.TargetSetID,
		BatchID:     sc.BatchID,
		ScheduleID:  sc.ScheduleID,
		Pipeline:    sc.Pipeline,
		Status:      sc.Status,
		Progress:    sc.Progress,
		Error:       sc.Error,
		CreatedAt:   sc.CreatedAt,
		StartedAt:   sc.StartedAt,
		FinishedAt:  sc.FinishedAt,
	}
	out := &ScanDetailSummary{Scan: header, Stages: stages, TargetPreview: []string{}}
	if sc.TargetSetID != "" {
		if set, err := s.store.GetTargetSet(ctx, sc.TargetSetID); err == nil && set != nil {
			header.Name = set.Name
			out.TargetCount = set.Count
		}
		if previews, err := s.store.ListTargetValuesBySet(ctx, []string{sc.TargetSetID}, compactTargetPreview); err == nil {
			if preview := previews[sc.TargetSetID]; len(preview) > 0 {
				out.TargetPreview = append(out.TargetPreview, preview...)
			}
		}
	}
	return out, nil
}

func (s *ScanService) stageSummaries(ctx context.Context, scanID string) ([]*model.Stage, error) {
	if summary, ok := s.store.(stageSummaryLister); ok {
		return summary.ListStageSummaries(ctx, scanID)
	}
	return s.store.ListStages(ctx, scanID)
}

// ---------------------------------------------------------------------------
// Observation timeline (GET /scans/:id/observations)
// ---------------------------------------------------------------------------

// ObservationList is the independent observation timeline page. It is ordered
// observed_at DESC, id DESC and is paginated separately from the asset results
// page (a scan can have many observations per asset and vice versa).
type ObservationList struct {
	ScanID      string               `json:"scan_id"`
	SubjectType string               `json:"subject_type,omitempty"`
	Items       []*model.Observation `json:"items"`
	Total       int                  `json:"total,omitempty"`
	Offset      int                  `json:"offset"`
	Limit       int                  `json:"limit"`
}

// Observations returns one page of the scan's observation timeline, optionally
// filtered by subject type. limit defaults to 200 and is capped at 1000.
func (s *ScanService) Observations(ctx context.Context, ref, subjectType string, limit, offset int, withTotal bool) (*ObservationList, error) {
	id, err := s.scanRef(ctx, ref)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.GetScan(ctx, id); err != nil {
		return nil, err
	}
	subjectType = strings.TrimSpace(subjectType)
	if subjectType != "" && !asset.Type(subjectType).Valid() {
		return nil, contract.Invalid("unknown observation subject type " + subjectType)
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	q := model.ObservationQuery{ScanID: id, SubjectType: subjectType, Limit: limit, Offset: offset}
	obs, err := s.store.ListObservations(ctx, q)
	if err != nil {
		return nil, err
	}
	if obs == nil {
		obs = []*model.Observation{}
	}
	out := &ObservationList{ScanID: id, SubjectType: subjectType, Items: obs, Offset: offset, Limit: limit}
	if withTotal {
		total, err := s.countObservations(ctx, q)
		if err != nil {
			return nil, err
		}
		out.Total = total
	}
	return out, nil
}

func (s *ScanService) countObservations(ctx context.Context, q model.ObservationQuery) (int, error) {
	counter, ok := s.store.(observationCounter)
	if !ok {
		return 0, fmt.Errorf("observation counts are not supported by this store")
	}
	return counter.CountObservations(ctx, q)
}

// ---------------------------------------------------------------------------
// Event history window (GET /scans/:id/events/window)
// ---------------------------------------------------------------------------

// EventWindowItem is one event in the window response. seq is the decimal
// string form of the database sequence so large ids survive JSON numbers on the
// client.
type EventWindowItem struct {
	Seq       string         `json:"seq"`
	ScanID    string         `json:"scan_id"`
	Type      string         `json:"type"`
	CreatedAt time.Time      `json:"created_at"`
	Payload   map[string]any `json:"payload"`
}

// EventWindow is the bounded event history page. The database is read
// newest-first (limit+1 rows) and reversed to oldest-first before returning.
// Empty is explicit: items is [] and oldest_seq/newest_seq are "".
type EventWindow struct {
	Items     []EventWindowItem `json:"items"`
	OldestSeq string            `json:"oldest_seq"`
	NewestSeq string            `json:"newest_seq"`
	HasOlder  bool              `json:"has_older"`
	HasNewer  bool              `json:"has_newer"`
}

// EventWindow returns one bounded page of a scan's event history. before and
// after are exclusive seq cursors and are mutually exclusive (the transport
// rejects passing both). With no cursor the newest page is returned; has_older
// and has_newer are checked within the same scan_id scope, never inferred from
// a global seq gap.
func (s *ScanService) EventWindow(ctx context.Context, ref string, before, after int64, limit int) (*EventWindow, error) {
	if before > 0 && after > 0 {
		return nil, contract.Invalid("before and after are mutually exclusive")
	}
	id, err := s.scanRef(ctx, ref)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.GetScan(ctx, id); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > maxEventWindowLimit {
		limit = defaultEventWindowLimit
	}
	store, ok := s.store.(eventWindowStore)
	if !ok {
		return nil, fmt.Errorf("event window is not supported by this store")
	}
	events, err := store.ListEventWindow(ctx, id, before, after, limit)
	if err != nil {
		return nil, err
	}
	// before/default pages are read newest-first; after pages are oldest-first.
	if after <= 0 {
		for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
			events[i], events[j] = events[j], events[i]
		}
	}
	out := &EventWindow{Items: make([]EventWindowItem, 0, len(events))}
	for _, ev := range events {
		out.Items = append(out.Items, EventWindowItem{
			Seq:       strconv.FormatInt(ev.Seq, 10),
			ScanID:    ev.ScanID,
			Type:      ev.Type,
			CreatedAt: ev.CreatedAt,
			Payload:   ev.Payload,
		})
	}
	if len(events) > 0 {
		oldest, newest := events[0].Seq, events[len(events)-1].Seq
		out.OldestSeq = strconv.FormatInt(oldest, 10)
		out.NewestSeq = strconv.FormatInt(newest, 10)
		if out.HasOlder, err = store.HasEventBefore(ctx, id, oldest); err != nil {
			return nil, err
		}
		if out.HasNewer, err = store.HasEventAfter(ctx, id, newest); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Action matrix (additive; the write path re-checks every action)
// ---------------------------------------------------------------------------

// AllowedScanActions returns the actions a caller may attempt for the current
// status. readOnly (viewer) callers get only the non-mutating actions. This is
// a UI hint only: every write endpoint re-validates the transition and role.
func AllowedScanActions(status model.ScanStatus, readOnly bool) []string {
	return model.AllowedScanActions(status, readOnly)
}
