// Batch ingestion: validate → consolidate → hand one write unit to the
// storage layer. The single-finding path (Process) stays the reference
// implementation; PrepareBatch must make the identical per-Finding decisions
// (normalize, scope, egress, relation filter, content evidence) and only
// additionally collapses duplicates inside the batch so one flush pays one
// PostgreSQL transaction instead of one transaction per finding.
package merger

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// PreparedBatch is a validated, consolidated write unit. Order inside every
// slice is the original emit order (events and observations stay stable);
// duplicates of the same subject inside the batch are merged with the exact
// semantics of the single-finding store upserts (attrs right-wins per key,
// tags union, non-empty source wins, first_seen kept / last_seen refreshed).
type PreparedBatch struct {
	// Ingested reports, per input finding (same index), whether it was
	// ingested. A false entry means dropped by egress/strict scope: no
	// event, no writes, same as the single-finding path.
	Ingested []bool

	// Blobs are the deduplicated content-evidence bodies of the batch,
	// keyed by hash. They must be persisted BEFORE the assets that
	// reference them (body_hash attr).
	Blobs []asset.FindingContent

	// Assets are the merged (project, type, value) subjects, including
	// relation targets.
	Assets []*asset.Asset

	// Edges are the merged relation rows, keyed by edge id.
	Edges []*asset.Edge

	// Endpoints are the endpoint findings mapped to canonical endpoint
	// rows. In-batch duplicates are NOT merged: they replay the store's
	// own ON CONFLICT merge, preserving its first/last-seen and
	// confidence semantics exactly.
	Endpoints []*model.Endpoint

	// Observations are merged by the store's idempotency key
	// (scan, stage, subject, state).
	Observations []*model.Observation
}

type batchBlobSet struct {
	blobs []asset.FindingContent
	idx   map[string]int
}

func (s *batchBlobSet) put(b asset.FindingContent) {
	if s.idx == nil {
		s.idx = map[string]int{}
	}
	if _, ok := s.idx[b.Hash]; ok {
		return // content-addressed: same hash, same body
	}
	s.idx[b.Hash] = len(s.blobs)
	s.blobs = append(s.blobs, b)
}

type observationKey struct {
	scanID, stageID     string
	subjectType         asset.Type
	subjectValue, state string
}

type batchObservationSet struct {
	list []*model.Observation
	idx  map[observationKey]int
}

func (s *batchObservationSet) put(o *model.Observation) {
	k := observationKey{o.ScanID, o.StageID, o.SubjectType, o.SubjectValue, o.State}
	if i, ok := s.idx[k]; ok {
		cur := s.list[i]
		cur.Attrs = mergeAttrsInOrder(cur.Attrs, o.Attrs)
		cur.Capability = o.Capability
		cur.ObservedAt = o.ObservedAt
		return
	}
	if s.idx == nil {
		s.idx = map[observationKey]int{}
	}
	o.Attrs = mergeAttrsInOrder(nil, o.Attrs) // own copy, never the caller's map
	s.idx[k] = len(s.list)
	s.list = append(s.list, o)
}

// batchCollector implements asset.Store over the in-batch maps so the
// existing asset.Graph ingestion logic (normalize + relation filter +
// relation-target expansion) is reused verbatim: the collector only replaces
// the persistent upserts with same-semantics in-memory merges.
type batchCollector struct {
	assets   []*asset.Asset
	assetIdx map[assetIdentity]int
	edges    []*asset.Edge
	edgeIdx  map[string]int
}

type assetIdentity struct {
	projectID string
	typ       asset.Type
	value     string
}

func newBatchCollector() *batchCollector {
	return &batchCollector{assetIdx: map[assetIdentity]int{}, edgeIdx: map[string]int{}}
}

// UpsertAsset mirrors storage.UpsertAsset's merge semantics: attrs merge
// right-wins-per-key (shallow), tags union, non-empty source fields win,
// first_seen kept, last_seen refreshed.
func (c *batchCollector) UpsertAsset(_ context.Context, a *asset.Asset) error {
	k := assetIdentity{a.ProjectID, a.Type, a.Value}
	if i, ok := c.assetIdx[k]; ok {
		cur := c.assets[i]
		cur.Attrs = mergeAttrsInOrder(cur.Attrs, a.Attrs)
		cur.Tags = mergeTagsInOrder(cur.Tags, a.Tags)
		if a.Source != "" {
			cur.Source = a.Source
		}
		if a.SourceScanID != "" {
			cur.SourceScanID = a.SourceScanID
		}
		cur.LastSeen = a.LastSeen
		return nil
	}
	cp := *a
	cp.Tags = mergeTagsInOrder(nil, a.Tags) // never share the caller's slice
	c.assetIdx[k] = len(c.assets)
	c.assets = append(c.assets, &cp)
	return nil
}

// UpsertEdge mirrors storage.UpsertEdge: attrs merge right-wins-per-key,
// last_seen refreshed.
func (c *batchCollector) UpsertEdge(_ context.Context, e *asset.Edge) error {
	if i, ok := c.edgeIdx[e.ID]; ok {
		cur := c.edges[i]
		cur.Attrs = mergeAttrsInOrder(cur.Attrs, e.Attrs)
		cur.LastSeen = e.LastSeen
		return nil
	}
	cp := *e
	c.edgeIdx[e.ID] = len(c.edges)
	c.edges = append(c.edges, &cp)
	return nil
}

// mergeAttrsInOrder merges src into dst (src wins per key) and always
// returns an owned map, mirroring the PG-era "attrs || excluded.attrs".
func mergeAttrsInOrder(dst, src map[string]any) map[string]any {
	out := make(map[string]any, len(dst)+len(src))
	for k, v := range dst {
		out[k] = v
	}
	for k, v := range src {
		out[k] = v
	}
	return out
}

// mergeTagsInOrder unions two tag lists preserving order (PG UNNEST DISTINCT),
// with the store's convention that a nil list is the empty list.
func mergeTagsInOrder(dst, src []string) []string {
	seen := make(map[string]struct{}, len(dst)+len(src))
	out := make([]string, 0, len(dst)+len(src))
	for _, t := range dst {
		if _, ok := seen[t]; !ok {
			seen[t] = struct{}{}
			out = append(out, t)
		}
	}
	for _, t := range src {
		if _, ok := seen[t]; !ok {
			seen[t] = struct{}{}
			out = append(out, t)
		}
	}
	return out
}

// PrepareBatch validates a flush window of findings and consolidates it into
// one write unit. It performs NO persistence: the caller (the emit flush
// path) applies the store's transactional batch writer, or replays the
// single-finding interfaces for stores without one.
//
// Any invalid finding fails the whole flush BEFORE anything is written — the
// single finding path persisted the findings preceding the bad one, but a
// flush is all-or-nothing by contract ("不产生半批状态"); the failed job is
// requeued and its findings re-emitted, converging to the same end state.
func (m *Merger) PrepareBatch(batch []asset.Finding) (*PreparedBatch, error) {
	p := &PreparedBatch{Ingested: make([]bool, len(batch))}
	var (
		blobs     batchBlobSet
		obs       batchObservationSet
		collector = newBatchCollector()
	)
	// The collector stands in for the store, so the graph runs its exact
	// production logic (normalize → relation filter → relation targets →
	// edges) against the in-batch state.
	graph := asset.NewGraph(collector, m.log).WithRelationFilter(m.relationAllowed)
	for i := range batch {
		f := batch[i]
		ok := m.accept(&f)
		if !ok {
			continue
		}
		// Content evidence FIRST: a finding that promises a body must never
		// be ingested without its blob (same contract as Process).
		if f.Content != nil {
			if len(f.Content.Body) == 0 {
				return nil, &EmptyContentError{FindingType: f.Type, Value: f.Value}
			}
			if f.Content.Hash == "" {
				f.Content.Hash = asset.ContentHash(f.Content.Body)
			}
			blobs.put(*f.Content)
			if f.Attrs == nil {
				f.Attrs = map[string]any{}
			}
			f.Attrs["body_hash"] = f.Content.Hash
			f.Content.Body = nil // keep the in-memory copy bounded after persist
		}
		a, err := graph.Ingest(context.Background(), m.cfg.ProjectID, m.cfg.ScanID, f)
		if err != nil {
			return nil, err
		}
		if f.Type == asset.TypeEndpoint {
			p.Endpoints = append(p.Endpoints, endpointFrom(m.cfg.ProjectID, f, m.now()))
		}
		obs.put(&model.Observation{
			ID:           uuid.NewString(),
			ScanID:       m.cfg.ScanID,
			StageID:      m.cfg.StageID,
			Capability:   m.cfg.Capability,
			SubjectType:  a.Type,
			SubjectValue: a.Value,
			State:        observationState(f, DefaultState(a.Type)),
			Attrs:        a.Attrs,
			ObservedAt:   m.now(),
		})
		p.Ingested[i] = true
	}
	p.Blobs = blobs.blobs
	p.Assets = collector.assets
	p.Edges = collector.edges
	p.Observations = obs.list
	return p, nil
}

// EmptyContentError marks a finding that promised content evidence but
// carried none. It fails the entire flush, never the asset alone.
type EmptyContentError struct {
	FindingType asset.Type
	Value       string
}

func (e *EmptyContentError) Error() string {
	return "finding " + string(e.FindingType) + "@" + e.Value + ": empty content evidence"
}

// endpointFrom maps an Endpoint finding ("METHOD URL" + attrs) onto the
// canonical endpoint row shape, keyed (project, method, url) with first/last
// seen. The storage layer normalizes the URL/method on write (single and
// batch path share the same normalization).
func endpointFrom(projectID string, f asset.Finding, now time.Time) *model.Endpoint {
	method, u, _ := strings.Cut(f.Value, " ")
	if u == "" {
		u = method
		method = "GET"
	}
	if u == "" {
		return nil
	}
	status := intAttr(f.Attrs, "status_code")
	e := &model.Endpoint{
		ID:          uuid.NewString(),
		ProjectID:   projectID,
		Method:      method,
		URL:         u,
		ContentType: strAttr(f.Attrs, "content_type"),
		StatusCode:  status,
		// AuthRequired is derived from the observed status: a 401/403 means
		// the endpoint demands credentials (same rule as Process).
		AuthRequired: status == 401 || status == 403,
		Source:       firstNonEmpty(strAttr(f.Attrs, "source"), f.Source, "manual"),
		Confidence:   firstNonEmpty(strAttr(f.Attrs, "confidence"), "candidate"),
		From:         strAttr(f.Attrs, "from"),
		FirstSeen:    now,
		LastSeen:     now,
	}
	if raw, ok := f.Attrs["params"]; ok {
		if b, err := json.Marshal(raw); err == nil {
			_ = json.Unmarshal(b, &e.Params)
		}
	}
	return e
}
