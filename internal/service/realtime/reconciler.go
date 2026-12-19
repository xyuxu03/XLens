package realtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

const scopeListLimit = 200

type scanObservation struct {
	scanID       string
	seqNum       int
	projectID    string
	status       model.ScanStatus
	progress     model.ScanProgress
	startedAt    *time.Time
	finishedAt   *time.Time
	stagesDigest string
	eventsSeq    int64
}

type scanWatch struct {
	id          string
	initialized bool
	last        scanObservation
	seqKnown    bool
	terminal    bool
	done        bool
	nextDue     time.Time
}

type scopeObservation struct {
	scope         Scope
	projectExists bool
	scans         map[string]model.ScanStatus
	total         int
	statusCounts  map[string]int
	projects      map[string]struct{}
}

type scopeWatch struct {
	scope       Scope
	initialized bool
	last        scopeObservation
	done        bool
	nextDue     time.Time
}

type statusCountStore interface {
	ScanStatusCounts(ctx context.Context, projectID string) (map[string]int, error)
}

func (h *Hub) scanIntervalFor(status model.ScanStatus) time.Duration {
	if status == model.ScanPaused {
		return h.cfg.PausedInterval
	}
	return h.cfg.ScanInterval
}

func observationFromBaseline(b *ScanBaseline) scanObservation {
	obs := scanObservation{
		stagesDigest: stagesDigest(b.Stages),
	}
	if b.Scan != nil {
		obs.scanID = b.Scan.ID
		obs.seqNum = b.Scan.Seq
		obs.projectID = b.Scan.ProjectID
		obs.status = b.Scan.Status
		obs.progress = b.Scan.Progress
		obs.startedAt = b.Scan.StartedAt
		obs.finishedAt = b.Scan.FinishedAt
	}
	if b.SeqKnown {
		obs.eventsSeq = b.LatestEventSeq
	}
	return obs
}

func stagesDigest(stages []*model.Stage) string {
	if len(stages) == 0 {
		sum := sha256.Sum256(nil)
		return hex.EncodeToString(sum[:])
	}
	items := make([]*model.Stage, 0, len(stages))
	for _, st := range stages {
		if st != nil {
			items = append(items, st)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Ordinal != items[j].Ordinal {
			return items[i].Ordinal < items[j].Ordinal
		}
		return items[i].ID < items[j].ID
	})
	var b strings.Builder
	for _, st := range items {
		fmt.Fprintf(&b, "%s|%s|%s|%d|%d|%d|%d|%s\n",
			st.ID, st.Name, st.Status, st.TotalJobs, st.DoneJobs, st.FailedJobs, st.Findings, st.Error)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func timePtrEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// readScanObservation reads the committed header, stage digest and latest
// event seq. notFound distinguishes a deleted scan from a transient error.
func (h *Hub) readScanObservation(ctx context.Context, scanID string) (scanObservation, bool, error) {
	sc, err := h.cfg.Store.GetScan(ctx, scanID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return scanObservation{}, true, nil
		}
		return scanObservation{}, false, err
	}
	stages, err := h.cfg.Store.ListStages(ctx, scanID)
	if err != nil {
		return scanObservation{}, false, err
	}
	seq, err := h.cfg.Store.LatestScanEventSeq(ctx, scanID)
	if err != nil {
		return scanObservation{}, false, err
	}
	obs := scanObservation{
		scanID:       sc.ID,
		seqNum:       sc.Seq,
		projectID:    sc.ProjectID,
		status:       sc.Status,
		progress:     sc.Progress,
		startedAt:    sc.StartedAt,
		finishedAt:   sc.FinishedAt,
		stagesDigest: stagesDigest(stages),
		eventsSeq:    seq,
	}
	return obs, false, nil
}

// run is the single shared reconciler goroutine. With no active watches it
// blocks on wake/ctx without a timer or database query.
func (h *Hub) run(ctx context.Context) {
	defer h.wg.Done()
	for {
		if ctx.Err() != nil {
			return
		}
		h.mu.Lock()
		if h.shutting {
			h.mu.Unlock()
			return
		}
		now := h.now()
		workKind := ""
		var scanID string
		var scope Scope
		var earliest time.Time
		haveEarliest := false

		for id, w := range h.scanWatch {
			if len(h.scanSubs[id]) == 0 || w.done || w.terminal {
				continue
			}
			if !w.nextDue.IsZero() && !w.nextDue.After(now) {
				workKind, scanID = "scan", id
				break
			}
			if !w.nextDue.IsZero() && (!haveEarliest || w.nextDue.Before(earliest)) {
				earliest, haveEarliest = w.nextDue, true
			}
		}
		if workKind == "" {
			for sc, w := range h.scopeWatch {
				if len(h.scopeSubs[sc]) == 0 || w.done {
					continue
				}
				if !w.nextDue.IsZero() && !w.nextDue.After(now) {
					workKind, scope = "scope", sc
					break
				}
				if !w.nextDue.IsZero() && (!haveEarliest || w.nextDue.Before(earliest)) {
					earliest, haveEarliest = w.nextDue, true
				}
			}
		}
		var wait time.Duration = -1
		if workKind == "" && haveEarliest {
			wait = earliest.Sub(now)
			if wait < 0 {
				wait = 0
			}
		}
		h.mu.Unlock()

		if workKind == "scan" {
			h.reconcileScan(ctx, scanID)
			continue
		}
		if workKind == "scope" {
			h.reconcileScope(ctx, scope)
			continue
		}

		var timer *time.Timer
		var timerC <-chan time.Time
		if wait >= 0 {
			timer = time.NewTimer(wait)
			timerC = timer.C
		}
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return
		case <-h.wake:
			if timer != nil {
				timer.Stop()
			}
		case <-timerC:
		}
	}
}

func (h *Hub) reconcileScan(ctx context.Context, scanID string) {
	h.mu.Lock()
	w := h.scanWatch[scanID]
	if h.shutting || w == nil || w.done || w.terminal || len(h.scanSubs[scanID]) == 0 {
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()

	obs, notFound, err := h.readScanObservation(ctx, scanID)

	h.mu.Lock()
	defer h.mu.Unlock()
	w = h.scanWatch[scanID]
	if h.shutting || w == nil || w.done || w.terminal || len(h.scanSubs[scanID]) == 0 {
		return
	}
	now := h.now()
	if err != nil {
		// A transient read failure must never poison the subscription; keep
		// the last known state and try again on the normal cadence.
		h.log.Debug("realtime scan reconcile read failed", "scan", scanID, "err", err)
		w.nextDue = now.Add(h.scanIntervalFor(w.last.status))
		return
	}
	if notFound {
		h.publishLocked(ScanScope(scanID), "removed", encodeRemoved(scanID))
		w.done = true
		w.terminal = true
		w.nextDue = time.Time{}
		h.markScopeWatchesDueLocked(w.last.projectID)
		return
	}
	if !w.initialized {
		w.last = obs
		w.seqKnown = true
		w.initialized = true
		w.terminal = obs.status.Terminal()
		if !w.terminal {
			w.nextDue = now.Add(h.scanIntervalFor(obs.status))
		}
		return
	}

	headerChanged := obs.status != w.last.status ||
		obs.progress != w.last.progress ||
		!timePtrEqual(obs.startedAt, w.last.startedAt) ||
		!timePtrEqual(obs.finishedAt, w.last.finishedAt)
	statusChanged := obs.status != w.last.status
	progressResultsChanged := obs.progress.Done != w.last.progress.Done ||
		obs.progress.Failed != w.last.progress.Failed ||
		obs.progress.Cancelled != w.last.progress.Cancelled ||
		obs.progress.Dead != w.last.progress.Dead ||
		obs.progress.Findings != w.last.progress.Findings
	stagesChanged := obs.stagesDigest != w.last.stagesDigest
	seqChanged := w.seqKnown && obs.eventsSeq != w.last.eventsSeq

	resources := make(map[string]struct{})
	if headerChanged {
		resources["summary"] = struct{}{}
	}
	if progressResultsChanged || (statusChanged && obs.status.Terminal()) {
		resources["results"] = struct{}{}
	}
	if stagesChanged {
		resources["stages"] = struct{}{}
	}
	if seqChanged {
		resources["events"] = struct{}{}
	}

	scopeKey := ScanScope(scanID)
	if headerChanged {
		data, _ := EncodeScanSnapshot(&model.Scan{
			ID: obs.scanID, Seq: obs.seqNum, ProjectID: obs.projectID,
			Status: obs.status, Progress: obs.progress,
		}, now)
		h.publishLocked(scopeKey, "snapshot", data)
	}
	if len(resources) > 0 {
		h.publishLocked(scopeKey, "changed", encodeChanged(scanID, sortedSet(resources), obs.eventsSeq))
	}
	if statusChanged && obs.status.Terminal() {
		h.publishLocked(scopeKey, "terminal", encodeTerminal(scanID, obs.status, obs.eventsSeq))
		w.terminal = true
		w.nextDue = time.Time{}
		h.markScopeWatchesDueLocked(obs.projectID)
	} else if !w.terminal {
		if statusChanged {
			h.markScopeWatchesDueLocked(obs.projectID)
		}
		w.nextDue = now.Add(h.scanIntervalFor(obs.status))
	}
	w.last = obs
	w.seqKnown = true
}

// markScopeWatchesDueLocked makes project/global scope checks run promptly
// after a scan state transition. Caller holds h.mu.
func (h *Hub) markScopeWatchesDueLocked(projectID string) {
	now := h.now()
	for scope, w := range h.scopeWatch {
		if w.done || len(h.scopeSubs[scope]) == 0 {
			continue
		}
		if scope.Kind == ScopeKindGlobal || (projectID != "" && scope.Kind == ScopeKindProject && scope.ID == projectID) {
			w.nextDue = now
		}
	}
}

func (h *Hub) readScopeObservation(ctx context.Context, scope Scope) (scopeObservation, error) {
	obs := scopeObservation{
		scope:        scope,
		scans:        make(map[string]model.ScanStatus),
		statusCounts: make(map[string]int),
		projects:     make(map[string]struct{}),
	}
	projectID := ""
	if scope.Kind == ScopeKindProject {
		projectID = scope.ID
		if _, err := h.cfg.Store.GetProject(ctx, scope.ID); err != nil {
			if errors.Is(err, model.ErrNotFound) {
				obs.projectExists = false
				return obs, nil
			}
			return obs, err
		}
		obs.projectExists = true
	} else {
		obs.projectExists = true
	}

	list, err := h.cfg.Store.ListScans(ctx, model.ScanQuery{ProjectID: projectID, Limit: scopeListLimit})
	if err != nil {
		return obs, err
	}
	for _, sc := range list {
		if sc != nil {
			obs.scans[sc.ID] = sc.Status
		}
	}
	if ss, ok := h.cfg.Store.(statusCountStore); ok {
		counts, err := ss.ScanStatusCounts(ctx, projectID)
		if err != nil {
			return obs, err
		}
		obs.statusCounts = counts
		total := 0
		for _, n := range counts {
			total += n
		}
		obs.total = total
	} else {
		total, err := h.cfg.Store.CountScans(ctx, model.ScanQuery{ProjectID: projectID})
		if err != nil {
			return obs, err
		}
		obs.total = total
		for _, st := range obs.scans {
			obs.statusCounts[string(st)]++
		}
	}
	if scope.Kind == ScopeKindGlobal {
		projects, err := h.cfg.Store.ListProjects(ctx)
		if err != nil {
			return obs, err
		}
		for _, p := range projects {
			if p != nil {
				obs.projects[p.ID] = struct{}{}
			}
		}
	}
	return obs, nil
}

func (h *Hub) reconcileScope(ctx context.Context, scope Scope) {
	h.mu.Lock()
	w := h.scopeWatch[scope]
	if h.shutting || w == nil || w.done || len(h.scopeSubs[scope]) == 0 {
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()

	obs, err := h.readScopeObservation(ctx, scope)

	h.mu.Lock()
	defer h.mu.Unlock()
	w = h.scopeWatch[scope]
	if h.shutting || w == nil || w.done || len(h.scopeSubs[scope]) == 0 {
		return
	}
	now := h.now()
	if err != nil {
		h.log.Debug("realtime scope reconcile read failed", "scope", string(scope.Kind), "id", scope.ID, "err", err)
		w.nextDue = now.Add(h.cfg.ScopeInterval)
		return
	}
	if scope.Kind == ScopeKindProject && !obs.projectExists {
		h.publishLocked(scope, "removed", encodeScopeRemoved(scope))
		w.done = true
		w.nextDue = time.Time{}
		return
	}
	if !w.initialized {
		w.last = obs
		w.initialized = true
		w.nextDue = now.Add(h.cfg.ScopeInterval)
		return
	}
	changes, scanIDs, projectIDs := diffScopeObservation(w.last, obs)
	if len(changes) > 0 {
		h.publishLocked(scope, "scope_changed", encodeScopeChanged(scope, changes, scanIDs, projectIDs))
	}
	w.last = obs
	w.nextDue = now.Add(h.cfg.ScopeInterval)
}

func intMapsEqual(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func diffScopeObservation(prev, cur scopeObservation) (changes, scanIDs, projectIDs []string) {
	changeSet := make(map[string]struct{})
	scanSet := make(map[string]struct{})
	for id, st := range cur.scans {
		old, ok := prev.scans[id]
		if !ok {
			changeSet["created"] = struct{}{}
			scanSet[id] = struct{}{}
		} else if old != st {
			changeSet["updated"] = struct{}{}
			scanSet[id] = struct{}{}
		}
	}
	for id := range prev.scans {
		if _, ok := cur.scans[id]; !ok {
			changeSet["deleted"] = struct{}{}
			scanSet[id] = struct{}{}
		}
	}
	if prev.total != cur.total || !intMapsEqual(prev.statusCounts, cur.statusCounts) {
		changeSet["counts"] = struct{}{}
	}
	if cur.scope.Kind == ScopeKindGlobal {
		projectSet := make(map[string]struct{})
		for id := range cur.projects {
			if _, ok := prev.projects[id]; !ok {
				changeSet["project_created"] = struct{}{}
				projectSet[id] = struct{}{}
			}
		}
		for id := range prev.projects {
			if _, ok := cur.projects[id]; !ok {
				changeSet["project_deleted"] = struct{}{}
				projectSet[id] = struct{}{}
			}
		}
		projectIDs = sortedSet(projectSet)
	}
	return sortedSet(changeSet), sortedSet(scanSet), projectIDs
}
