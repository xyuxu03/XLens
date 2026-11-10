package mem

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/core/cdn"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// Store is an in-memory implementation of the full persistence surface used by
// unit tests. It mirrors the PostgreSQL semantics (dedup, leasing, reaper).
type Store struct {
	mu sync.RWMutex

	projects  map[string]*asset.Project
	assets    map[string]*asset.Asset
	assetKeys map[string]string
	edges     map[string]*asset.Edge

	scans      map[string]*model.Scan
	batches    map[string]*model.Batch
	changes    []*model.AssetChange
	stages     map[string]*model.Stage
	jobs       map[string]*model.Job
	jobOrder   []string
	targetSets map[string]*model.TargetSet
	targets    map[string][]*model.Target

	observations map[string]*model.Observation
	endpoints    map[string]*model.Endpoint

	users      map[string]*user.User
	userByName map[string]string

	mcpTokens map[string]*user.MCPToken // by id
	mcpByHash map[string]string         // token hash → id

	pipelines      map[string]*model.Pipeline
	pipelineByName map[string]string

	schedules map[string]*model.Schedule

	channels     map[string]*model.NotificationChannel
	notifyCursor int64

	outputs   map[string][]*model.StageOutput
	outputSeq int64
	cursors   map[string]int64

	events   map[string][]*model.ScanEvent
	eventSeq int64

	audit    []*audit.Entry
	proxies  map[string]*model.Proxy
	settings map[string]string
	cdnRules map[string]*cdn.Rule
}

func New() *Store {
	return &Store{
		projects:       map[string]*asset.Project{},
		assets:         map[string]*asset.Asset{},
		assetKeys:      map[string]string{},
		edges:          map[string]*asset.Edge{},
		scans:          map[string]*model.Scan{},
		batches:        map[string]*model.Batch{},
		stages:         map[string]*model.Stage{},
		jobs:           map[string]*model.Job{},
		targetSets:     map[string]*model.TargetSet{},
		targets:        map[string][]*model.Target{},
		observations:   map[string]*model.Observation{},
		endpoints:      map[string]*model.Endpoint{},
		users:          map[string]*user.User{},
		userByName:     map[string]string{},
		mcpTokens:      map[string]*user.MCPToken{},
		mcpByHash:      map[string]string{},
		pipelines:      map[string]*model.Pipeline{},
		pipelineByName: map[string]string{},
		schedules:      map[string]*model.Schedule{},
		channels:       map[string]*model.NotificationChannel{},
		outputs:        map[string][]*model.StageOutput{},
		cursors:        map[string]int64{},
		events:         map[string][]*model.ScanEvent{},
		proxies:        map[string]*model.Proxy{},
		settings:       map[string]string{},
		cdnRules:       map[string]*cdn.Rule{},
	}
}

// ---------------------------------------------------------------------------
// clone helpers
// ---------------------------------------------------------------------------

func cloneAttrs(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneAsset(a *asset.Asset) *asset.Asset {
	cp := *a
	cp.Attrs = cloneAttrs(a.Attrs)
	cp.Tags = cloneStrings(a.Tags)
	return &cp
}

func cloneProject(p *asset.Project) *asset.Project {
	cp := *p
	cp.ScopeDomains = cloneStrings(p.ScopeDomains)
	cp.ScopeCIDRs = cloneStrings(p.ScopeCIDRs)
	cp.EgressPolicy = cloneAttrs(p.EgressPolicy)
	cp.Config = cloneAttrs(p.Config)
	if cp.Group == "" {
		cp.Group, _ = cp.Config["group"].(string)
	}
	return &cp
}

func cloneScan(s *model.Scan) *model.Scan {
	cp := *s
	cp.Policy = append([]byte(nil), s.Policy...)
	return &cp
}

func cloneBatch(b *model.Batch) *model.Batch {
	cp := *b
	cp.Params = append([]byte(nil), b.Params...)
	cp.Override = append([]byte(nil), b.Override...)
	cp.ScanIDs = append([]string(nil), b.ScanIDs...)
	if b.FinishedAt != nil {
		t := *b.FinishedAt
		cp.FinishedAt = &t
	}
	return &cp
}

func (s *Store) CreateBatch(_ context.Context, b *model.Batch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.batches[b.ID]; ok {
		return model.ErrConflict
	}
	max := 0
	for _, other := range s.batches {
		if other.Seq > max {
			max = other.Seq
		}
	}
	b.Seq = max + 1
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now()
	}
	s.batches[b.ID] = cloneBatch(b)
	return nil
}

func (s *Store) GetBatch(_ context.Context, id string) (*model.Batch, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.batches[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneBatch(b), nil
}

func (s *Store) GetBatchBySeq(_ context.Context, seq int) (*model.Batch, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, b := range s.batches {
		if b.Seq == seq {
			return cloneBatch(b), nil
		}
	}
	return nil, model.ErrNotFound
}

func (s *Store) ListBatches(_ context.Context, projectID string, limit, offset int) ([]*model.Batch, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.Batch
	for _, b := range s.batches {
		if projectID != "" && b.ProjectID != projectID {
			continue
		}
		out = append(out, cloneBatch(b))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq > out[j].Seq })
	if offset < 0 {
		offset = 0
	}
	if offset > len(out) {
		return nil, nil
	}
	out = out[offset:]
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) UpdateBatchStatus(_ context.Context, id string, status model.BatchStatus, finishedAt *time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.batches[id]
	if !ok {
		return model.ErrNotFound
	}
	b.Status = status
	b.FinishedAt = finishedAt
	return nil
}

func cloneChange(c *model.AssetChange) *model.AssetChange {
	cp := *c
	if c.Diff != nil {
		cp.Diff = cloneAttrs(c.Diff)
	}
	if c.Asset != nil {
		cp.Asset = cloneAsset(c.Asset)
	}
	return &cp
}

func (s *Store) UpsertAssetChanges(_ context.Context, changes []*model.AssetChange) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	for _, c := range s.changes {
		seen[string(c.ScheduleID)+"\x00"+string(c.ScanID)+"\x00"+string(c.AssetType)+"\x00"+c.AssetKey+"\x00"+string(c.ChangeType)] = true
	}
	created := 0
	for _, c := range changes {
		k := string(c.ScheduleID) + "\x00" + string(c.ScanID) + "\x00" + string(c.AssetType) + "\x00" + c.AssetKey + "\x00" + string(c.ChangeType)
		if seen[k] {
			continue
		}
		seen[k] = true
		s.changes = append(s.changes, cloneChange(c))
		created++
	}
	return created, nil
}

func (s *Store) ListAssetChanges(_ context.Context, scheduleID string, limit int) ([]*model.AssetChange, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.AssetChange
	for _, c := range s.changes {
		if c.ScheduleID == scheduleID {
			out = append(out, cloneChange(c))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func cloneStage(st *model.Stage) *model.Stage {
	cp := *st
	cp.Deps = cloneStrings(st.Deps)
	cp.Inputs = append([]model.StageInput(nil), st.Inputs...)
	cp.Policy = append([]byte(nil), st.Policy...)
	return &cp
}

func cloneJob(j *model.Job) *model.Job {
	cp := *j
	cp.Inputs = append([]byte(nil), j.Inputs...)
	if len(j.Policy) > 0 {
		cp.Policy = append([]byte(nil), j.Policy...)
	}
	return &cp
}

func cloneTarget(t *model.Target) *model.Target { cp := *t; return &cp }

func cloneObservation(o *model.Observation) *model.Observation {
	cp := *o
	cp.Attrs = cloneAttrs(o.Attrs)
	return &cp
}

func cloneEndpoint(e *model.Endpoint) *model.Endpoint {
	cp := *e
	cp.Params = append([]model.Param(nil), e.Params...)
	return &cp
}

// ---------------------------------------------------------------------------
// Projects
// ---------------------------------------------------------------------------

func assetKey(projectID string, t asset.Type, value string) string {
	return projectID + "\x00" + string(t) + "\x00" + value
}

func (s *Store) CreateProject(_ context.Context, p *asset.Project) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[p.ID]; ok {
		return nil
	}
	// Assign the display sequence (max+1 under the store lock).
	max := 0
	for _, other := range s.projects {
		if other.Seq > max {
			max = other.Seq
		}
	}
	p.Seq = max + 1
	s.projects[p.ID] = cloneProject(p)
	return nil
}

func (s *Store) GetProject(_ context.Context, id string) (*asset.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.projects[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneProject(p), nil
}

func (s *Store) GetProjectBySeq(_ context.Context, seq int) (*asset.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.projects {
		if p.Seq == seq {
			return cloneProject(p), nil
		}
	}
	return nil, model.ErrNotFound
}

func (s *Store) UpdateProjectScope(_ context.Context, id string, domains, cidrs []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[id]
	if !ok {
		return model.ErrNotFound
	}
	p.ScopeDomains = cloneStrings(domains)
	p.ScopeCIDRs = cloneStrings(cidrs)
	return nil
}

func (s *Store) UpdateProjectEgress(_ context.Context, id string, egress map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[id]
	if !ok {
		return model.ErrNotFound
	}
	p.EgressPolicy = cloneAttrs(egress)
	return nil
}

func (s *Store) UpdateProjectConfig(_ context.Context, id string, config map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[id]
	if !ok {
		return model.ErrNotFound
	}
	p.Config = cloneAttrs(config)
	return nil
}

func (s *Store) ListProjects(_ context.Context) ([]*asset.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*asset.Project, 0, len(s.projects))
	for _, p := range s.projects {
		out = append(out, cloneProject(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s *Store) DeleteProject(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[id]; !ok {
		return model.ErrNotFound
	}
	delete(s.projects, id)
	// Owned by the project: assets, edges, scans (and their records),
	// targets, endpoints. Mirrors the SQL FK cascade.
	for k, a := range s.assets {
		if a.ProjectID == id {
			delete(s.assets, k)
			delete(s.assetKeys, a.ProjectID+"\x00"+string(a.Type)+"\x00"+a.Value)
		}
	}
	for k, e := range s.edges {
		if e.ProjectID == id {
			delete(s.edges, k)
		}
	}
	for k, ep := range s.endpoints {
		if ep.ProjectID == id {
			delete(s.endpoints, k)
		}
	}
	for k, ts := range s.targetSets {
		if ts.ProjectID == id {
			delete(s.targetSets, k)
			delete(s.targets, k)
		}
	}
	for _, sc := range s.scans {
		if sc.ProjectID == id {
			s.deleteScanLocked(sc.ID)
		}
	}
	for k, sch := range s.schedules {
		if sch.ProjectID == id {
			delete(s.schedules, k)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Assets / edges
// ---------------------------------------------------------------------------

func (s *Store) UpsertAsset(_ context.Context, a *asset.Asset) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.assets[a.ID]
	if !ok {
		existing, ok = s.lookupByKey(a.ProjectID, a.Type, a.Value)
	}
	if !ok {
		s.assets[a.ID] = cloneAsset(a)
		s.assetKeys[assetKey(a.ProjectID, a.Type, a.Value)] = a.ID
		return nil
	}
	if existing.Attrs == nil {
		existing.Attrs = map[string]any{}
	}
	for k, v := range a.Attrs {
		existing.Attrs[k] = v
	}
	existing.Tags = mergeStrings(existing.Tags, a.Tags)
	if a.Source != "" {
		existing.Source = a.Source
	}
	if a.SourceScanID != "" {
		existing.SourceScanID = a.SourceScanID
	}
	if !a.LastSeen.IsZero() {
		existing.LastSeen = a.LastSeen
	}
	if existing.FirstSeen.IsZero() && !a.FirstSeen.IsZero() {
		existing.FirstSeen = a.FirstSeen
	}
	return nil
}

func (s *Store) lookupByKey(projectID string, t asset.Type, value string) (*asset.Asset, bool) {
	id, ok := s.assetKeys[assetKey(projectID, t, value)]
	if !ok {
		return nil, false
	}
	a, ok := s.assets[id]
	return a, ok
}

func mergeStrings(dst, src []string) []string {
	seen := map[string]struct{}{}
	for _, v := range dst {
		seen[v] = struct{}{}
	}
	for _, v := range src {
		if _, ok := seen[v]; !ok {
			seen[v] = struct{}{}
			dst = append(dst, v)
		}
	}
	return dst
}

func (s *Store) UpsertEdge(_ context.Context, e *asset.Edge) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.edges[e.ID]
	if !ok {
		cp := *e
		cp.Attrs = cloneAttrs(e.Attrs)
		s.edges[e.ID] = &cp
		return nil
	}
	if existing.Attrs == nil {
		existing.Attrs = map[string]any{}
	}
	for k, v := range e.Attrs {
		existing.Attrs[k] = v
	}
	if !e.LastSeen.IsZero() {
		existing.LastSeen = e.LastSeen
	}
	return nil
}

func (s *Store) GetAsset(_ context.Context, id string) (*asset.Asset, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.assets[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneAsset(a), nil
}

func (s *Store) ListAssets(_ context.Context, q asset.AssetQuery) ([]*asset.Asset, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*asset.Asset
	for _, a := range s.assets {
		if !s.assetMatches(q, a) {
			continue
		}
		out = append(out, cloneAsset(a))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Value < out[j].Value })
	return paginate(out, q.Offset, q.Limit), nil
}

func (s *Store) CountAssets(_ context.Context, q asset.AssetQuery) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, a := range s.assets {
		if s.assetMatches(q, a) {
			n++
		}
	}
	return n, nil
}

func (s *Store) CountAssetsByType(_ context.Context, projectID string) (map[asset.Type]int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[asset.Type]int{}
	for _, a := range s.assets {
		if projectID != "" && a.ProjectID != projectID {
			continue
		}
		out[a.Type]++
	}
	return out, nil
}

func (s *Store) CountAssetsByTypeQuery(_ context.Context, q asset.AssetQuery) (map[asset.Type]int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[asset.Type]int{}
	for _, a := range s.assets {
		if s.assetMatches(q, a) {
			out[a.Type]++
		}
	}
	return out, nil
}

func (s *Store) assetMatches(q asset.AssetQuery, a *asset.Asset) bool {
	if !q.IncludeSuppressed && s.assetSuppressedLocked(a) {
		return false
	}
	if q.ProjectID != "" && a.ProjectID != q.ProjectID {
		return false
	}
	if len(q.IDs) > 0 {
		found := false
		for _, id := range q.IDs {
			if id == a.ID {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if len(q.Types) > 0 && !containsType(q.Types, a.Type) {
		return false
	}
	if q.Tag != "" && !hasTag(a.Tags, q.Tag) {
		return false
	}
	if q.ScanID != "" && !s.observedByScan(q.ScanID, a) {
		return false
	}
	if q.Search != "" && !strings.Contains(a.Value, q.Search) {
		return false
	}
	if q.Source != "" && a.Source != q.Source {
		return false
	}
	for key, want := range q.Attrs {
		if !asset.AttrFilterAllowed(key) || strings.TrimSpace(want) == "" {
			continue
		}
		if !strings.Contains(strings.ToLower(fmt.Sprint(a.Attrs[key])), strings.ToLower(strings.TrimSpace(want))) {
			return false
		}
	}
	if len(q.StatusCodes) > 0 {
		matched := false
		for _, field := range []string{"status_code", "status"} {
			for _, code := range q.StatusCodes {
				if fmt.Sprint(a.Attrs[field]) == fmt.Sprint(code) {
					matched = true
				}
			}
		}
		if !matched {
			return false
		}
	}
	if q.AuthRequired != nil {
		v, _ := a.Attrs["auth_required"].(bool)
		if v != *q.AuthRequired {
			return false
		}
	}
	if q.Severity != "" {
		sev, _ := a.Attrs["severity"].(string)
		sev = strings.ToLower(sev)
		matched := false
		for _, s := range strings.Split(q.Severity, ",") {
			if strings.TrimSpace(strings.ToLower(s)) == sev {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if q.Since != nil && a.FirstSeen.Before(*q.Since) {
		return false
	}
	if q.LastSeenSince != nil && a.LastSeen.Before(*q.LastSeenSince) {
		return false
	}
	return true
}

func (s *Store) observedByScan(scanID string, a *asset.Asset) bool {
	for _, o := range s.observations {
		if o.ScanID == scanID && o.SubjectValue == a.Value && asset.Type(o.SubjectType) == a.Type {
			return true
		}
	}
	return false
}

func paginate[T any](in []T, offset, limit int) []T {
	if offset > 0 {
		if offset >= len(in) {
			return nil
		}
		in = in[offset:]
	}
	if limit > 0 && limit < len(in) {
		in = in[:limit]
	}
	return in
}

func containsType(types []asset.Type, t asset.Type) bool {
	for _, x := range types {
		if x == t {
			return true
		}
	}
	return false
}

func hasTag(tags []string, tag string) bool {
	for _, t := range tags {
		if t == tag {
			return true
		}
	}
	return false
}

func (s *Store) ListAssetEdges(_ context.Context, assetID string) ([]*asset.Edge, []*asset.Asset, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var edges []*asset.Edge
	neighborIDs := map[string]struct{}{}
	for _, e := range s.edges {
		if e.SrcID == assetID || e.DstID == assetID {
			cp := *e
			cp.Attrs = cloneAttrs(e.Attrs)
			edges = append(edges, &cp)
			neighborIDs[e.SrcID] = struct{}{}
			neighborIDs[e.DstID] = struct{}{}
		}
	}
	var neighbors []*asset.Asset
	for id := range neighborIDs {
		if a, ok := s.assets[id]; ok {
			neighbors = append(neighbors, cloneAsset(a))
		}
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].Relation < edges[j].Relation })
	return edges, neighbors, nil
}

// ---------------------------------------------------------------------------
// Scans
// ---------------------------------------------------------------------------

func (s *Store) CreateScan(_ context.Context, sc *model.Scan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sc.ExecutionMode == "" {
		sc.ExecutionMode = model.ExecutionDAG
	}
	if _, ok := s.scans[sc.ID]; ok {
		return model.ErrConflict
	}
	// Assign the display sequence (max+1 under the store lock).
	max := 0
	for _, other := range s.scans {
		if other.Seq > max {
			max = other.Seq
		}
	}
	sc.Seq = max + 1
	s.scans[sc.ID] = cloneScan(sc)
	return nil
}

func (s *Store) GetScan(_ context.Context, id string) (*model.Scan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sc, ok := s.scans[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneScan(sc), nil
}

func (s *Store) GetScanBySeq(_ context.Context, seq int) (*model.Scan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, sc := range s.scans {
		if sc.Seq == seq {
			return cloneScan(sc), nil
		}
	}
	return nil, model.ErrNotFound
}

func (s *Store) CountScans(_ context.Context, q model.ScanQuery) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, sc := range s.scans {
		if q.ProjectID != "" && sc.ProjectID != q.ProjectID {
			continue
		}
		if q.BatchID != "" && sc.BatchID != q.BatchID {
			continue
		}
		if q.ScheduleID != "" && sc.ScheduleID != q.ScheduleID {
			continue
		}
		if len(q.Statuses) > 0 && !containsStatus(q.Statuses, sc.Status) {
			continue
		}
		if len(q.Pipelines) > 0 && !containsString(q.Pipelines, sc.Pipeline) {
			continue
		}
		n++
	}
	return n, nil
}

func (s *Store) ListScans(_ context.Context, q model.ScanQuery) ([]*model.Scan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.Scan
	for _, sc := range s.scans {
		if q.ProjectID != "" && sc.ProjectID != q.ProjectID {
			continue
		}
		if q.BatchID != "" && sc.BatchID != q.BatchID {
			continue
		}
		if q.ScheduleID != "" && sc.ScheduleID != q.ScheduleID {
			continue
		}
		if len(q.Statuses) > 0 && !containsStatus(q.Statuses, sc.Status) {
			continue
		}
		if len(q.Pipelines) > 0 && !containsString(q.Pipelines, sc.Pipeline) {
			continue
		}
		out = append(out, cloneScan(sc))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return paginate(out, q.Offset, q.Limit), nil
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func containsStatus(statuses []model.ScanStatus, st model.ScanStatus) bool {
	for _, x := range statuses {
		if x == st {
			return true
		}
	}
	return false
}

func (s *Store) ListActiveScans(_ context.Context) ([]*model.Scan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.Scan
	for _, sc := range s.scans {
		if sc.Status.Active() {
			out = append(out, cloneScan(sc))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

// DeleteScan removes a scan and its scan-attributed records; discovered
// assets are project-level and survive. Mirrors the SQL FK cascade.
func (s *Store) DeleteScan(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.scans[id]; !ok {
		return model.ErrNotFound
	}
	s.deleteScanLocked(id)
	return nil
}

// deleteScanLocked wipes one scan's records; caller holds the write lock.
func (s *Store) deleteScanLocked(id string) {
	delete(s.scans, id)
	stageIDs := map[string]bool{}
	for k, st := range s.stages {
		if st.ScanID == id {
			stageIDs[k] = true
			delete(s.stages, k)
		}
	}
	keptJobs := make([]string, 0, len(s.jobOrder))
	for _, jid := range s.jobOrder {
		if j, ok := s.jobs[jid]; ok && j.ScanID == id {
			delete(s.jobs, jid)
			continue
		}
		keptJobs = append(keptJobs, jid)
	}
	s.jobOrder = keptJobs
	for k, o := range s.observations {
		if o.ScanID == id {
			delete(s.observations, k)
		}
	}
	delete(s.events, id)
	for k := range s.outputs {
		if stageIDs[k] {
			delete(s.outputs, k)
		}
	}
	for k := range s.cursors {
		if stageIDs[strings.SplitN(k, "\x00", 2)[0]] {
			delete(s.cursors, k)
		}
	}
}

func (s *Store) UpdateScanStatus(_ context.Context, id string, status model.ScanStatus, errMsg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.scans[id]
	if !ok {
		return model.ErrNotFound
	}
	now := time.Now()
	sc.Status = status
	sc.Error = errMsg
	if status == model.ScanRunning && sc.StartedAt == nil {
		sc.StartedAt = &now
	}
	if status.Terminal() && sc.FinishedAt == nil {
		sc.FinishedAt = &now
	}
	return nil
}

func (s *Store) UpdateScanProgress(_ context.Context, id string, p model.ScanProgress) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.scans[id]
	if !ok {
		return model.ErrNotFound
	}
	sc.Progress = p
	return nil
}

// ---------------------------------------------------------------------------
// Stages
// ---------------------------------------------------------------------------

func (s *Store) CreateStage(_ context.Context, st *model.Stage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.stages[st.ID]; ok {
		return model.ErrConflict
	}
	s.stages[st.ID] = cloneStage(st)
	return nil
}

func (s *Store) GetStage(_ context.Context, id string) (*model.Stage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st, ok := s.stages[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneStage(st), nil
}

func (s *Store) ListStages(_ context.Context, scanID string) ([]*model.Stage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.Stage
	for _, st := range s.stages {
		if st.ScanID == scanID {
			out = append(out, cloneStage(st))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		if out[i].Ordinal != out[j].Ordinal {
			return out[i].Ordinal < out[j].Ordinal
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *Store) UpdateStageStatus(_ context.Context, id string, status model.StageStatus, errMsg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.stages[id]
	if !ok {
		return model.ErrNotFound
	}
	now := time.Now()
	st.Status = status
	st.Error = errMsg
	if status == model.StageRunning && st.StartedAt == nil {
		st.StartedAt = &now
	}
	if status.Terminal() && st.FinishedAt == nil {
		st.FinishedAt = &now
	}
	return nil
}

func (s *Store) UpdateStageProgress(_ context.Context, id string, total, done, failed, findings int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.stages[id]
	if !ok {
		return model.ErrNotFound
	}
	st.TotalJobs = total
	st.DoneJobs = done
	st.FailedJobs = failed
	st.Findings = findings
	return nil
}

func (s *Store) UpdateStageFeedback(_ context.Context, id string, round, budgetUsed int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.stages[id]
	if !ok {
		return model.ErrNotFound
	}
	st.Round = round
	st.BudgetUsed = budgetUsed
	return nil
}

// ---------------------------------------------------------------------------
// Jobs
// ---------------------------------------------------------------------------

func (s *Store) EnqueueJob(_ context.Context, j *model.Job) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hasDedupLocked(j) {
		return false, nil
	}
	cp := cloneJob(j)
	if cp.Status == "" {
		cp.Status = model.JobQueued
	}
	s.jobs[cp.ID] = cp
	s.jobOrder = append(s.jobOrder, cp.ID)
	return true, nil
}

func (s *Store) hasDedupLocked(j *model.Job) bool {
	if j.DedupKey == "" {
		return false
	}
	for _, existing := range s.jobs {
		if existing.StageID == j.StageID && existing.DedupKey == j.DedupKey {
			return true
		}
	}
	return false
}

func (s *Store) EnqueueJobs(ctx context.Context, jobs []*model.Job) (int, error) {
	created := 0
	for _, j := range jobs {
		ok, err := s.EnqueueJob(ctx, j)
		if err != nil {
			return created, err
		}
		if ok {
			created++
		}
	}
	return created, nil
}

func (s *Store) GetJob(_ context.Context, id string) (*model.Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	j, ok := s.jobs[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneJob(j), nil
}

func (s *Store) ListJobsByStage(_ context.Context, stageID string) ([]*model.Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.Job
	for _, id := range s.jobOrder {
		if j, ok := s.jobs[id]; ok && j.StageID == stageID {
			out = append(out, cloneJob(j))
		}
	}
	return out, nil
}

func (s *Store) CountJobsByStage(_ context.Context, stageID string) (*model.JobCounts, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := &model.JobCounts{}
	for _, j := range s.jobs {
		if j.StageID != stageID {
			continue
		}
		c.Total++
		switch j.Status {
		case model.JobQueued:
			c.Queued++
		case model.JobLeased:
			c.Leased++
		case model.JobRunning:
			c.Running++
		case model.JobDone:
			c.Done++
		case model.JobFailed:
			c.Failed++
		case model.JobCancelled:
			c.Cancelled++
		case model.JobDead:
			c.Dead++
		}
	}
	return c, nil
}

func (s *Store) LeaseJob(_ context.Context, capability, owner string, ttl time.Duration) (*model.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *model.Job
	for _, id := range s.jobOrder {
		j, ok := s.jobs[id]
		if !ok || j.Capability != capability || j.Status != model.JobQueued {
			continue
		}
		// Only jobs of scans that may make progress are leasable (pause drain).
		if sc, ok := s.scans[j.ScanID]; !ok || (sc.Status != model.ScanPending && sc.Status != model.ScanRunning) {
			continue
		}
		if best == nil || j.CreatedAt.Before(best.CreatedAt) {
			best = j
		}
	}
	if best == nil {
		return nil, model.ErrNotFound
	}
	now := time.Now()
	exp := now.Add(ttl)
	best.Status = model.JobLeased
	best.Attempt++
	best.LeaseOwner = owner
	best.LeaseExpiresAt = &exp
	best.HeartbeatAt = &now
	if best.StartedAt == nil {
		best.StartedAt = &now
	}
	return cloneJob(best), nil
}

func (s *Store) MarkJobRunning(_ context.Context, jobID, owner string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[jobID]
	if !ok || j.LeaseOwner != owner || j.Status != model.JobLeased {
		return model.ErrLeaseLost
	}
	j.Status = model.JobRunning
	return nil
}

func (s *Store) Heartbeat(_ context.Context, jobID, owner string, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[jobID]
	if !ok || j.LeaseOwner != owner || (j.Status != model.JobLeased && j.Status != model.JobRunning) {
		return model.ErrLeaseLost
	}
	now := time.Now()
	exp := now.Add(ttl)
	j.HeartbeatAt = &now
	j.LeaseExpiresAt = &exp
	return nil
}

func (s *Store) CompleteJob(_ context.Context, jobID, owner string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[jobID]
	if !ok || j.LeaseOwner != owner || (j.Status != model.JobLeased && j.Status != model.JobRunning) {
		return model.ErrLeaseLost
	}
	now := time.Now()
	j.Status = model.JobDone
	j.Error = ""
	j.LeaseOwner = ""
	j.LeaseExpiresAt = nil
	j.FinishedAt = &now
	return nil
}

func (s *Store) FailJob(_ context.Context, jobID, owner, errMsg string, retry bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[jobID]
	if !ok || j.LeaseOwner != owner || (j.Status != model.JobLeased && j.Status != model.JobRunning) {
		return model.ErrLeaseLost
	}
	now := time.Now()
	j.Error = errMsg
	if retry && j.Attempt < j.MaxAttempts {
		j.Status = model.JobQueued
		j.LeaseOwner = ""
		j.LeaseExpiresAt = nil
		j.HeartbeatAt = nil
		j.FinishedAt = nil
		return nil
	}
	j.Status = model.JobFailed
	j.LeaseOwner = ""
	j.LeaseExpiresAt = nil
	j.FinishedAt = &now
	return nil
}

func (s *Store) RequeueExpired(_ context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	n := 0
	for _, j := range s.jobs {
		if j.Status != model.JobLeased && j.Status != model.JobRunning {
			continue
		}
		if j.LeaseExpiresAt == nil || !j.LeaseExpiresAt.Before(now) {
			continue
		}
		n++
		if j.Attempt < j.MaxAttempts {
			j.Status = model.JobQueued
			j.LeaseOwner = ""
			j.LeaseExpiresAt = nil
			j.HeartbeatAt = nil
			j.FinishedAt = nil
			continue
		}
		j.Status = model.JobDead
		j.Error = "lease expired"
		j.LeaseOwner = ""
		j.LeaseExpiresAt = nil
		j.FinishedAt = &now
	}
	return n, nil
}

func (s *Store) CancelJobsByScan(_ context.Context, scanID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	n := 0
	for _, j := range s.jobs {
		if j.ScanID != scanID {
			continue
		}
		if j.Status != model.JobQueued && j.Status != model.JobLeased && j.Status != model.JobRunning {
			continue
		}
		n++
		j.Status = model.JobCancelled
		j.LeaseOwner = ""
		j.LeaseExpiresAt = nil
		j.FinishedAt = &now
	}
	return n, nil
}

// CountJobStatusByScan tallies jobs of a scan grouped by status.
func (s *Store) CountJobStatusByScan(_ context.Context, scanID string) (*model.JobCounts, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := &model.JobCounts{}
	for _, j := range s.jobs {
		if j.ScanID != scanID {
			continue
		}
		c.Total++
		switch j.Status {
		case model.JobQueued:
			c.Queued++
		case model.JobLeased:
			c.Leased++
		case model.JobRunning:
			c.Running++
		case model.JobDone:
			c.Done++
		case model.JobFailed:
			c.Failed++
		case model.JobCancelled:
			c.Cancelled++
		case model.JobDead:
			c.Dead++
		}
	}
	return c, nil
}

// RequeueFailedByScan requeues failed/dead jobs with attempt reset to 0.
func (s *Store) RequeueFailedByScan(_ context.Context, scanID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, j := range s.jobs {
		if j.ScanID != scanID || (j.Status != model.JobFailed && j.Status != model.JobDead) {
			continue
		}
		n++
		j.Status = model.JobQueued
		j.Attempt = 0
		j.Error = ""
		j.LeaseOwner = ""
		j.LeaseExpiresAt = nil
		j.HeartbeatAt = nil
		j.FinishedAt = nil
	}
	return n, nil
}

func (s *Store) ListQueuedCapabilities(_ context.Context) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]struct{}{}
	var out []string
	for _, j := range s.jobs {
		if j.Status == model.JobQueued {
			if _, ok := seen[j.Capability]; !ok {
				seen[j.Capability] = struct{}{}
				out = append(out, j.Capability)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// ---------------------------------------------------------------------------
// Targets
// ---------------------------------------------------------------------------

func (s *Store) CreateTargetSet(_ context.Context, ts *model.TargetSet, targets []*model.Target) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.targetSets[ts.ID]; ok {
		return model.ErrConflict
	}
	cp := *ts
	cp.ByType = map[string]int{}
	for k, v := range ts.ByType {
		cp.ByType[k] = v
	}
	s.targetSets[ts.ID] = &cp
	for _, t := range targets {
		s.targets[ts.ID] = append(s.targets[ts.ID], cloneTarget(t))
	}
	return nil
}

func (s *Store) AppendTargets(_ context.Context, targetSetID string, targets []*model.Target) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ts, ok := s.targetSets[targetSetID]
	if !ok {
		return model.ErrNotFound
	}
	for _, t := range targets {
		s.targets[targetSetID] = append(s.targets[targetSetID], cloneTarget(t))
	}
	ts.Count = len(s.targets[targetSetID])
	return nil
}

func (s *Store) GetTargetSet(_ context.Context, id string) (*model.TargetSet, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ts, ok := s.targetSets[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	cp := *ts
	cp.ByType = map[string]int{}
	for k, v := range ts.ByType {
		cp.ByType[k] = v
	}
	return &cp, nil
}

func (s *Store) ListTargetSets(_ context.Context, projectID string, limit int) ([]*model.TargetSet, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.TargetSet
	for _, ts := range s.targetSets {
		if projectID != "" && ts.ProjectID != projectID {
			continue
		}
		cp := *ts
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return paginate(out, 0, limit), nil
}

func (s *Store) ListTargets(_ context.Context, targetSetID string, fromSeq int64, limit int) ([]*model.Target, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.Target
	for _, t := range s.targets[targetSetID] {
		if int64(t.Seq) > fromSeq {
			out = append(out, cloneTarget(t))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return paginate(out, 0, limit), nil
}

func (s *Store) CountTargetsByType(_ context.Context, targetSetID string) (map[model.TargetType]int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[model.TargetType]int{}
	for _, t := range s.targets[targetSetID] {
		out[t.Type]++
	}
	return out, nil
}

func (s *Store) UpdateTargetState(_ context.Context, id, state string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, list := range s.targets {
		for _, t := range list {
			if t.ID == id {
				t.State = state
				return nil
			}
		}
	}
	return model.ErrNotFound
}

// ---------------------------------------------------------------------------
// Observations
// ---------------------------------------------------------------------------

func observationKey(o *model.Observation) string {
	return o.ScanID + "\x00" + o.StageID + "\x00" + string(o.SubjectType) + "\x00" + o.SubjectValue + "\x00" + o.State
}

func (s *Store) RecordObservation(_ context.Context, o *model.Observation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := observationKey(o)
	if existing, ok := s.observations[k]; ok {
		if existing.Attrs == nil {
			existing.Attrs = map[string]any{}
		}
		for kk, vv := range o.Attrs {
			existing.Attrs[kk] = vv
		}
		existing.ObservedAt = o.ObservedAt
		existing.Capability = o.Capability
		return nil
	}
	s.observations[k] = cloneObservation(o)
	return nil
}

func (s *Store) CountObservationsByType(_ context.Context, scanID string) (map[asset.Type]int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	// Distinct subject values per asset type observed by the scan.
	seen := map[asset.Type]map[string]bool{}
	for _, o := range s.observations {
		if o.ScanID != scanID {
			continue
		}
		if seen[o.SubjectType] == nil {
			seen[o.SubjectType] = map[string]bool{}
		}
		seen[o.SubjectType][o.SubjectValue] = true
	}
	out := make(map[asset.Type]int, len(seen))
	for t, subjects := range seen {
		out[t] = len(subjects)
	}
	return out, nil
}

func (s *Store) ListObservations(_ context.Context, q model.ObservationQuery) ([]*model.Observation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.Observation
	for _, o := range s.observations {
		if q.ScanID != "" && o.ScanID != q.ScanID {
			continue
		}
		if q.StageID != "" && o.StageID != q.StageID {
			continue
		}
		if q.Capability != "" && o.Capability != q.Capability {
			continue
		}
		if q.SubjectType != "" && string(o.SubjectType) != q.SubjectType {
			continue
		}
		if q.SubjectValue != "" && o.SubjectValue != q.SubjectValue {
			continue
		}
		if !q.Since.IsZero() && o.ObservedAt.Before(q.Since) {
			continue
		}
		out = append(out, cloneObservation(o))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ObservedAt.After(out[j].ObservedAt) })
	return paginate(out, q.Offset, q.Limit), nil
}

// ---------------------------------------------------------------------------
// Endpoints
// ---------------------------------------------------------------------------

func endpointKey(e *model.Endpoint) string {
	return e.ProjectID + "\x00" + strings.ToUpper(e.Method) + "\x00" + e.URL
}

func (s *Store) UpsertEndpoint(_ context.Context, e *model.Endpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := endpointKey(e)
	existing, ok := s.endpoints[k]
	if !ok {
		s.endpoints[k] = cloneEndpoint(e)
		return nil
	}
	existing.Params = append([]model.Param(nil), e.Params...)
	if e.ContentType != "" {
		existing.ContentType = e.ContentType
	}
	if e.StatusCode != 0 {
		existing.StatusCode = e.StatusCode
	}
	if e.Source != "" {
		existing.Source = e.Source
	}
	existing.Confidence = e.Confidence
	existing.LastSeen = e.LastSeen
	return nil
}

func (s *Store) GetEndpoint(_ context.Context, id string) (*model.Endpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, e := range s.endpoints {
		if e.ID == id {
			return cloneEndpoint(e), nil
		}
	}
	return nil, model.ErrNotFound
}

func (s *Store) ListEndpoints(_ context.Context, q model.EndpointQuery) ([]*model.Endpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.Endpoint
	for _, e := range s.endpoints {
		if !endpointMatches(q, e) {
			continue
		}
		out = append(out, cloneEndpoint(e))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].URL < out[j].URL })
	return paginate(out, q.Offset, q.Limit), nil
}

func (s *Store) CountEndpoints(_ context.Context, q model.EndpointQuery) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, e := range s.endpoints {
		if endpointMatches(q, e) {
			n++
		}
	}
	return n, nil
}

func endpointMatches(q model.EndpointQuery, e *model.Endpoint) bool {
	if q.ProjectID != "" && e.ProjectID != q.ProjectID {
		return false
	}
	if q.Method != "" && !strings.EqualFold(e.Method, q.Method) {
		return false
	}
	if q.Source != "" && e.Source != q.Source {
		return false
	}
	if q.Search != "" && !strings.Contains(e.URL, q.Search) {
		return false
	}
	if q.Host != "" {
		h := q.Host
		if !strings.HasPrefix(e.URL, "http://"+h+"/") && !strings.HasPrefix(e.URL, "https://"+h+"/") &&
			!strings.HasPrefix(e.URL, "http://"+h+":") && !strings.HasPrefix(e.URL, "https://"+h+":") {
			return false
		}
	}
	if q.Path != "" && !strings.Contains(e.URL, q.Path) {
		return false
	}
	if q.StatusCode != 0 && e.StatusCode != q.StatusCode {
		return false
	}
	if q.AuthRequired != nil && e.AuthRequired != *q.AuthRequired {
		return false
	}
	if q.Param != "" {
		found := false
		for _, p := range e.Params {
			if p.Name == q.Param {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Stage outputs / cursors
// ---------------------------------------------------------------------------

func cloneOutput(o *model.StageOutput) *model.StageOutput {
	cp := *o
	cp.Record = append([]byte(nil), o.Record...)
	return &cp
}

func (s *Store) AppendStageOutput(_ context.Context, o *model.StageOutput) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.outputSeq++
	cp := cloneOutput(o)
	cp.Seq = s.outputSeq
	s.outputs[o.StageID] = append(s.outputs[o.StageID], cp)
	return cp.Seq, nil
}

// AppendStageOutputs persists a batch preserving order (exec.OutputStore).
func (s *Store) AppendStageOutputs(_ context.Context, batch []*model.StageOutput) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var last int64
	for _, o := range batch {
		s.outputSeq++
		cp := cloneOutput(o)
		cp.Seq = s.outputSeq
		s.outputs[o.StageID] = append(s.outputs[o.StageID], cp)
		last = cp.Seq
	}
	return last, nil
}

func (s *Store) ListStageOutputs(_ context.Context, stageID string, sinceSeq int64, limit int) ([]*model.StageOutput, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.StageOutput
	for _, o := range s.outputs[stageID] {
		if o.Seq > sinceSeq {
			out = append(out, cloneOutput(o))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return paginate(out, 0, limit), nil
}

func cursorKey(stageID, source string) string { return stageID + "\x00" + source }

func (s *Store) GetStageCursor(_ context.Context, stageID, source string) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cursors[cursorKey(stageID, source)], nil
}

func (s *Store) SetStageCursor(_ context.Context, stageID, source string, seq int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cursors[cursorKey(stageID, source)] = seq
	return nil
}

// ---------------------------------------------------------------------------
// Events
// ---------------------------------------------------------------------------

func (s *Store) AppendEvent(_ context.Context, ev *model.ScanEvent) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.eventSeq++
	cp := *ev
	cp.Seq = s.eventSeq
	cp.Payload = cloneAttrs(ev.Payload)
	s.events[ev.ScanID] = append(s.events[ev.ScanID], &cp)
	return cp.Seq, nil
}

func (s *Store) ListEvents(_ context.Context, scanID string, sinceSeq int64, limit int) ([]*model.ScanEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.ScanEvent
	for _, ev := range s.events[scanID] {
		if ev.Seq > sinceSeq {
			cp := *ev
			cp.Payload = cloneAttrs(ev.Payload)
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return paginate(out, 0, limit), nil
}

func (s *Store) ListEventsByType(_ context.Context, scanID string, sinceSeq int64, evType string, limit int) ([]*model.ScanEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.ScanEvent
	for _, ev := range s.events[scanID] {
		if ev.Seq > sinceSeq && ev.Type == evType {
			cp := *ev
			cp.Payload = cloneAttrs(ev.Payload)
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return paginate(out, 0, limit), nil
}

// ListEventsSince returns events across all scans after the global seq cursor
// (notification feed, M11), ordered by seq.
func (s *Store) ListEventsSince(_ context.Context, seq int64, limit int) ([]*model.ScanEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*model.ScanEvent
	for _, evs := range s.events {
		for _, ev := range evs {
			if ev.Seq > seq {
				cp := *ev
				cp.Payload = cloneAttrs(ev.Payload)
				out = append(out, &cp)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return paginate(out, 0, limit), nil
}

// PruneEvents deletes events older than the cutoff, matching the SQLite
// implementation (scan_event retention, ADR 0007).
func (s *Store) PruneEvents(_ context.Context, before time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for scanID, evs := range s.events {
		kept := evs[:0]
		for _, ev := range evs {
			if ev.CreatedAt.Before(before) {
				n++
				continue
			}
			kept = append(kept, ev)
		}
		if len(kept) == 0 {
			delete(s.events, scanID)
			continue
		}
		s.events[scanID] = kept
	}
	return n, nil
}

// ---------------------------------------------------------------------------
// Users
// ---------------------------------------------------------------------------

func cloneUser(u *user.User) *user.User { cp := *u; return &cp }

func (s *Store) CreateUser(_ context.Context, u *user.User) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.userByName[u.Username]; ok {
		return user.ErrConflict
	}
	if _, ok := s.users[u.ID]; ok {
		return user.ErrConflict
	}
	s.users[u.ID] = cloneUser(u)
	s.userByName[u.Username] = u.ID
	return nil
}

// RegisterUser mirrors the SQLite semantics: the registration role is
// assigned atomically under the store lock — system_admin when none exists
// yet, viewer otherwise (ADR 0007 §6).
func (s *Store) RegisterUser(_ context.Context, u *user.User) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.userByName[u.Username]; ok {
		return user.ErrConflict
	}
	if _, ok := s.users[u.ID]; ok {
		return user.ErrConflict
	}
	hasSystemAdmin := false
	for _, existing := range s.users {
		if existing.Role == user.RoleSystemAdmin {
			hasSystemAdmin = true
			break
		}
	}
	u.Role = user.RoleViewer
	if !hasSystemAdmin {
		u.Role = user.RoleSystemAdmin
	}
	s.users[u.ID] = cloneUser(u)
	s.userByName[u.Username] = u.ID
	return nil
}

func (s *Store) HasSystemAdmin(_ context.Context) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, u := range s.users {
		if u.Role == user.RoleSystemAdmin {
			return true, nil
		}
	}
	return false, nil
}

func (s *Store) getUserLocked(idOrName string) (*user.User, bool) {
	if u, ok := s.users[idOrName]; ok {
		return u, true
	}
	if id, ok := s.userByName[idOrName]; ok {
		if u, ok := s.users[id]; ok {
			return u, true
		}
	}
	return nil, false
}

func (s *Store) GetUser(_ context.Context, id string) (*user.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.getUserLocked(id)
	if !ok {
		return nil, user.ErrNotFound
	}
	return cloneUser(u), nil
}

func (s *Store) GetUserByName(_ context.Context, username string) (*user.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.getUserLocked(username)
	if !ok {
		return nil, user.ErrNotFound
	}
	return cloneUser(u), nil
}

func (s *Store) ListUsers(_ context.Context) ([]*user.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*user.User, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, cloneUser(u))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (s *Store) UpdateUserPassword(_ context.Context, id, hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return user.ErrNotFound
	}
	u.PasswordHash = hash
	return nil
}

func (s *Store) UpdateUserRole(_ context.Context, id string, role user.Role) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return user.ErrNotFound
	}
	u.Role = role
	return nil
}

func (s *Store) SetUserDisabled(_ context.Context, id string, disabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return user.ErrNotFound
	}
	u.Disabled = disabled
	return nil
}

func (s *Store) TouchLogin(_ context.Context, id string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return user.ErrNotFound
	}
	cp := at
	u.LastLoginAt = &cp
	return nil
}

func (s *Store) CountUsers(_ context.Context) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.users), nil
}

// ---------------------------------------------------------------------------
// MCP agent tokens
// ---------------------------------------------------------------------------

func cloneMCPToken(t *user.MCPToken) *user.MCPToken {
	cp := *t
	if t.AllowedTools != nil {
		cp.AllowedTools = append([]string{}, t.AllowedTools...)
	}
	if t.ExpiresAt != nil {
		expires := *t.ExpiresAt
		cp.ExpiresAt = &expires
	}
	return &cp
}

func (s *Store) CreateMCPToken(_ context.Context, id, name, tokenHash string, createdAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.mcpTokens[id]; ok {
		return user.ErrConflict
	}
	if _, ok := s.mcpByHash[tokenHash]; ok {
		return user.ErrConflict
	}
	s.mcpTokens[id] = &user.MCPToken{ID: id, Name: name, CreatedAt: createdAt}
	s.mcpByHash[tokenHash] = id
	return nil
}

func (s *Store) ListMCPTokens(_ context.Context) ([]*user.MCPToken, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*user.MCPToken, 0, len(s.mcpTokens))
	for _, t := range s.mcpTokens {
		out = append(out, cloneMCPToken(t))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (s *Store) DeleteMCPToken(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.mcpTokens[id]; !ok {
		return user.ErrMCPTokenNotFound
	}
	delete(s.mcpTokens, id)
	for h, tid := range s.mcpByHash {
		if tid == id {
			delete(s.mcpByHash, h)
		}
	}
	return nil
}

func (s *Store) TouchMCPToken(_ context.Context, tokenHash string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.mcpByHash[tokenHash]
	if !ok {
		return nil
	}
	t := at
	s.mcpTokens[id].LastUsedAt = &t
	return nil
}

func (s *Store) CountMCPTokens(_ context.Context) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.mcpTokens), nil
}

// ValidateMCPToken resolves a plaintext token's hash to its row.
func (s *Store) ValidateMCPToken(_ context.Context, tokenHash string) (*user.MCPToken, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.mcpByHash[tokenHash]
	if !ok {
		return nil, user.ErrMCPTokenNotFound
	}
	return cloneMCPToken(s.mcpTokens[id]), nil
}

func (s *Store) UpdateMCPTokenPolicy(_ context.Context, id string, allowedTools []string, expiresAt *time.Time, disabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	token, ok := s.mcpTokens[id]
	if !ok {
		return user.ErrMCPTokenNotFound
	}
	if allowedTools != nil {
		token.AllowedTools = append([]string{}, allowedTools...)
	} else {
		token.AllowedTools = nil
	}
	token.ExpiresAt = expiresAt
	token.Disabled = disabled
	return nil
}

// ---------------------------------------------------------------------------
// Proxy pool + runtime settings KV
// ---------------------------------------------------------------------------

func cloneProxy(p *model.Proxy) *model.Proxy { cp := *p; return &cp }

func (s *Store) CreateProxy(_ context.Context, p *model.Proxy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.proxies[p.ID]; dup {
		return nil // idempotent create, mirrors project repo
	}
	for _, other := range s.proxies {
		if other.Name == p.Name {
			return errDupName(p.Name)
		}
	}
	s.proxies[p.ID] = cloneProxy(p)
	return nil
}

func (s *Store) GetProxy(_ context.Context, id string) (*model.Proxy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.proxies[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return cloneProxy(p), nil
}

func (s *Store) ListProxies(_ context.Context) ([]*model.Proxy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*model.Proxy, 0, len(s.proxies))
	for _, p := range s.proxies {
		out = append(out, cloneProxy(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s *Store) UpdateProxy(_ context.Context, p *model.Proxy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.proxies[p.ID]; !ok {
		return model.ErrNotFound
	}
	for id, other := range s.proxies {
		if id != p.ID && other.Name == p.Name {
			return errDupName(p.Name)
		}
	}
	s.proxies[p.ID] = cloneProxy(p)
	return nil
}

func (s *Store) DeleteProxy(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.proxies[id]; !ok {
		return model.ErrNotFound
	}
	delete(s.proxies, id)
	return nil
}

// errDupName mirrors the SQLite UNIQUE(name) constraint failure.
func errDupName(name string) error {
	return fmt.Errorf("UNIQUE constraint failed: proxy.name = %s", name)
}

func (s *Store) GetSetting(_ context.Context, key string) (value string, set bool, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.settings[key]
	return v, ok, nil
}

func (s *Store) SetSetting(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings[key] = value
	return nil
}

func (s *Store) DeleteSetting(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.settings, key)
	return nil
}

// Compile-time interface conformance checks.
var (
	_ asset.Store        = (*Store)(nil)
	_ asset.ProjectStore = (*Store)(nil)
	_ asset.QueryStore   = (*Store)(nil)
	_ model.Store        = (*Store)(nil)
	_ model.OutputStore  = (*Store)(nil)
	_ model.CursorStore  = (*Store)(nil)
	_ user.Store         = (*Store)(nil)
	_ user.MCPTokenStore = (*Store)(nil)
	_ model.ProxyStore   = (*Store)(nil)
)

func (s *Store) UpdateAssetTags(_ context.Context, id string, add, remove []string) (*asset.Asset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.assets[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	set := map[string]struct{}{}
	for _, t := range a.Tags {
		set[t] = struct{}{}
	}
	for _, t := range remove {
		delete(set, t)
	}
	for _, t := range add {
		if t != "" {
			set[t] = struct{}{}
		}
	}
	tags := make([]string, 0, len(set))
	for t := range set {
		tags = append(tags, t)
	}
	a.Tags = tags
	s.assets[id] = a
	return cloneAsset(a), nil
}

func (s *Store) DeleteAssets(_ context.Context, ids []string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, id := range ids {
		if _, ok := s.assets[id]; ok {
			delete(s.assets, id)
			n++
		}
		for eid, e := range s.edges {
			if e.SrcID == id || e.DstID == id {
				delete(s.edges, eid)
			}
		}
	}
	return n, nil
}
