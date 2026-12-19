package realtime

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// fakeStore is an in-memory Store used by the realtime unit tests; it avoids
// any PostgreSQL dependency.
type fakeStore struct {
	mu         sync.Mutex
	projects   map[string]*asset.Project
	scans      map[string]*model.Scan
	stages     map[string][]*model.Stage
	eventsSeq  map[string]int64
	getScanErr error
	listErr    error
	projectErr error
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		projects:  make(map[string]*asset.Project),
		scans:     make(map[string]*model.Scan),
		stages:    make(map[string][]*model.Stage),
		eventsSeq: make(map[string]int64),
	}
}

func (f *fakeStore) addProject(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.projects[id] = &asset.Project{ID: id, Name: id, CreatedAt: time.Now()}
}

func (f *fakeStore) removeProject(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.projects, id)
}

func (f *fakeStore) addScan(sc *model.Scan) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := *sc
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}
	f.scans[c.ID] = &c
}

func (f *fakeStore) updateScan(id string, fn func(*model.Scan)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if sc := f.scans[id]; sc != nil {
		fn(sc)
	}
}

func (f *fakeStore) removeScan(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.scans, id)
}

func (f *fakeStore) setStages(scanID string, stages ...*model.Stage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stages[scanID] = stages
}

func (f *fakeStore) setSeq(scanID string, seq int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.eventsSeq[scanID] = seq
}

func cloneScan(sc *model.Scan) *model.Scan {
	if sc == nil {
		return nil
	}
	c := *sc
	return &c
}

func (f *fakeStore) GetScan(_ context.Context, id string) (*model.Scan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getScanErr != nil {
		return nil, f.getScanErr
	}
	sc := f.scans[id]
	if sc == nil {
		return nil, model.ErrNotFound
	}
	return cloneScan(sc), nil
}

func (f *fakeStore) GetScanBySeq(_ context.Context, seq int) (*model.Scan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getScanErr != nil {
		return nil, f.getScanErr
	}
	for _, sc := range f.scans {
		if sc.Seq == seq {
			return cloneScan(sc), nil
		}
	}
	return nil, model.ErrNotFound
}

func (f *fakeStore) ListStages(_ context.Context, scanID string) ([]*model.Stage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	src := f.stages[scanID]
	out := make([]*model.Stage, len(src))
	for i, st := range src {
		if st != nil {
			c := *st
			out[i] = &c
		}
	}
	return out, nil
}

func (f *fakeStore) ListScans(_ context.Context, q model.ScanQuery) ([]*model.Scan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]*model.Scan, 0, len(f.scans))
	for _, sc := range f.scans {
		if q.ProjectID != "" && sc.ProjectID != q.ProjectID {
			continue
		}
		out = append(out, cloneScan(sc))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	if offset > len(out) {
		return []*model.Scan{}, nil
	}
	out = out[offset:]
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func (f *fakeStore) CountScans(ctx context.Context, q model.ScanQuery) (int, error) {
	q.Limit = 0
	items, err := f.ListScans(ctx, q)
	if err != nil {
		return 0, err
	}
	return len(items), nil
}

func (f *fakeStore) LatestScanEventSeq(_ context.Context, scanID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return 0, f.listErr
	}
	return f.eventsSeq[scanID], nil
}

func (f *fakeStore) GetProject(_ context.Context, id string) (*asset.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.projectErr != nil {
		return nil, f.projectErr
	}
	p := f.projects[id]
	if p == nil {
		return nil, model.ErrNotFound
	}
	c := *p
	return &c, nil
}

func (f *fakeStore) GetProjectBySeq(_ context.Context, seq int) (*asset.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.projectErr != nil {
		return nil, f.projectErr
	}
	for _, p := range f.projects {
		if p.Seq == seq {
			c := *p
			return &c, nil
		}
	}
	return nil, model.ErrNotFound
}

func (f *fakeStore) ListProjects(_ context.Context) ([]*asset.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.projectErr != nil {
		return nil, f.projectErr
	}
	out := make([]*asset.Project, 0, len(f.projects))
	for _, p := range f.projects {
		c := *p
		out = append(out, &c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (f *fakeStore) ScanStatusCounts(ctx context.Context, projectID string) (map[string]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := map[string]int{}
	for _, sc := range f.scans {
		if projectID != "" && sc.ProjectID != projectID {
			continue
		}
		out[string(sc.Status)]++
	}
	return out, nil
}

var errFakeBoom = errors.New("fake store boom")
