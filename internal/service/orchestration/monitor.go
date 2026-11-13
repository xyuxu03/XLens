package orchestration

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/scan"
)

// MonitorService computes the change set between consecutive runs of a
// schedule. The baseline is the previous completed scan of the same schedule,
// so no duplicate asset snapshot table is needed; changes are persisted for
// history and notification.
type MonitorService struct {
	changes   model.ChangeStore
	obs       model.ObservationStore
	scans     *scan.ScanService
	schedules *ScheduleService
	now       func() time.Time
}

func NewMonitorService(changes model.ChangeStore, obs model.ObservationStore, scans *scan.ScanService, schedules *ScheduleService) *MonitorService {
	return &MonitorService{changes: changes, obs: obs, scans: scans, schedules: schedules, now: time.Now}
}

// Changes returns the latest run's diff for one schedule (computing and
// persisting it on first read).
func (s *MonitorService) Changes(ctx context.Context, scheduleRef string) ([]*model.AssetChange, error) {
	if s == nil || s.changes == nil || s.schedules == nil || s.scans == nil {
		return nil, fmt.Errorf("monitor support is not configured")
	}
	sched, err := s.schedules.Resolve(ctx, scheduleRef)
	if err != nil {
		return nil, err
	}
	scans, err := s.scans.List(ctx, model.ScanQuery{ScheduleID: sched.ID, Limit: 20})
	if err != nil {
		return nil, err
	}
	// Find the latest/previous completed scans and collect older runs so a
	// value that disappeared and came back is classified as reappeared.
	var completed []*model.Scan
	for _, sc := range scans {
		if sc.Status == model.ScanCompleted {
			completed = append(completed, sc)
		}
	}
	var latest, prev *model.Scan
	if len(completed) > 0 {
		latest = completed[0]
	}
	if len(completed) > 1 {
		prev = completed[1]
	}
	existing, err := s.changes.ListAssetChanges(ctx, sched.ID, 1000)
	if err != nil {
		return nil, err
	}
	if latest == nil || prev == nil {
		return filterByScan(existing, scanID(latest)), nil
	}
	latestAssets, err := s.assetsOf(ctx, latest.ID)
	if err != nil {
		return nil, err
	}
	prevAssets, err := s.assetsOf(ctx, prev.ID)
	if err != nil {
		return nil, err
	}
	seenBefore := map[string]bool{}
	for _, older := range completed[2:] {
		assets, aerr := s.assetsOf(ctx, older.ID)
		if aerr != nil {
			continue
		}
		for k := range assets {
			seenBefore[k] = true
		}
	}
	changes := diffAssets(sched.ProjectID, sched.ID, latest, prev, latestAssets, prevAssets, seenBefore, s.now())
	if len(changes) > 0 {
		if _, err := s.changes.UpsertAssetChanges(ctx, changes); err != nil {
			return nil, err
		}
	}
	all, err := s.changes.ListAssetChanges(ctx, sched.ID, 1000)
	if err != nil {
		return nil, err
	}
	return filterByScan(all, latest.ID), nil
}

func scanID(sc *model.Scan) string {
	if sc == nil {
		return ""
	}
	return sc.ID
}

func filterByScan(in []*model.AssetChange, scanID string) []*model.AssetChange {
	if scanID == "" {
		return nil
	}
	out := make([]*model.AssetChange, 0, len(in))
	for _, c := range in {
		if c.ScanID == scanID {
			out = append(out, c)
		}
	}
	return out
}

func (s *MonitorService) assetsOf(ctx context.Context, scanID string) (map[string]*asset.Asset, error) {
	obs, err := s.obs.ListObservations(ctx, model.ObservationQuery{ScanID: scanID, Limit: 10000})
	if err != nil {
		return nil, err
	}
	out := make(map[string]*asset.Asset, len(obs))
	for _, o := range obs {
		if o.SubjectValue == "" {
			continue
		}
		a := &asset.Asset{
			Type:     o.SubjectType,
			Value:    o.SubjectValue,
			Attrs:    o.Attrs,
			LastSeen: o.ObservedAt,
		}
		if src, ok := o.Attrs["source"].(string); ok {
			a.Source = src
		}
		out[assetChangeKey(a)] = a
	}
	return out, nil
}

func assetChangeKey(a *asset.Asset) string {
	return string(a.Type) + "\x00" + a.Value
}

func assetFingerprint(a *asset.Asset) string {
	if a == nil {
		return ""
	}
	raw, _ := json.Marshal(struct {
		Attrs  map[string]any `json:"attrs,omitempty"`
		Tags   []string       `json:"tags,omitempty"`
		Source string         `json:"source,omitempty"`
	}{Attrs: a.Attrs, Tags: a.Tags, Source: a.Source})
	return string(raw)
}

func diffAssets(projectID, scheduleID string, latest, prev *model.Scan, latestAssets, prevAssets map[string]*asset.Asset, seenBefore map[string]bool, now time.Time) []*model.AssetChange {
	var out []*model.AssetChange
	makeChange := func(a *asset.Asset, typ model.ChangeType, diff map[string]any) *model.AssetChange {
		return &model.AssetChange{
			ID:         "chg_" + uuid.NewString(),
			ProjectID:  projectID,
			ScheduleID: scheduleID,
			ScanID:     latest.ID,
			AssetType:  a.Type,
			AssetKey:   a.Value,
			ChangeType: typ,
			Diff:       diff,
			CreatedAt:  now.UTC(),
			Asset:      a,
		}
	}
	for key, a := range latestAssets {
		old, ok := prevAssets[key]
		if !ok {
			typ := model.ChangeNew
			if seenBefore[key] {
				typ = model.ChangeReappeared
			}
			out = append(out, makeChange(a, typ, nil))
			continue
		}
		if assetFingerprint(a) == assetFingerprint(old) {
			continue
		}
		out = append(out, makeChange(a, model.ChangeUpdate, map[string]any{
			"before": map[string]any{"attrs": old.Attrs, "tags": old.Tags, "source": old.Source},
			"after":  map[string]any{"attrs": a.Attrs, "tags": a.Tags, "source": a.Source},
		}))
	}
	for key, old := range prevAssets {
		if _, ok := latestAssets[key]; ok {
			continue
		}
		out = append(out, makeChange(old, model.ChangeRemoved, map[string]any{
			"last_seen": old.LastSeen,
			"attrs":     old.Attrs,
			"tags":      old.Tags,
			"source":    old.Source,
		}))
	}
	return out
}
