package platform

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/xyuxu/xlens/internal/enrich/icp"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// ICPTaskService owns the asynchronous ICP lookup queue shown on the console
// "ICP 备案" page. One worker drains tasks sequentially: the underlying
// registry client is serialized anyway, and a queue makes stop/retry/state
// explicit instead of tying long lookups to HTTP requests.
type ICPTaskService struct {
	client *icp.Client
	store  icp.TaskStore
	log    *slog.Logger
	sem    chan struct{}

	mu        sync.Mutex
	cancels   map[string]context.CancelFunc
	root      context.Context
	accepting bool
	wg        sync.WaitGroup
}

func NewICPTaskService(client *icp.Client, store icp.TaskStore, log *slog.Logger) *ICPTaskService {
	if log == nil {
		log = slog.Default()
	}
	return &ICPTaskService{
		client:    client,
		store:     store,
		log:       log,
		sem:       make(chan struct{}, 1),
		cancels:   make(map[string]context.CancelFunc),
		root:      context.Background(),
		accepting: true,
	}
}

// CreateICPTaskRequest is the console/MCP payload for a new lookup.
type CreateICPTaskRequest struct {
	ProjectID string `json:"project_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Query     string `json:"query"`
	QueryType string `json:"query_type,omitempty"`
	MaxPages  int    `json:"max_pages,omitempty"`
}

type ICPTaskList struct {
	Items  []*icp.Task    `json:"items"`
	Total  int            `json:"total"`
	Offset int            `json:"offset"`
	Limit  int            `json:"limit"`
	Stats  map[string]int `json:"stats,omitempty"`
}

// ICPTaskBatchItem reports one row's result for a batch action.
type ICPTaskBatchItem struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type ICPTaskBatchResult struct {
	Succeeded int                `json:"succeeded"`
	Failed    int                `json:"failed"`
	Items     []ICPTaskBatchItem `json:"items"`
}

func newICPTaskID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		return "icp_" + hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("icp_%d", time.Now().UnixNano())
}

func (s *ICPTaskService) Create(ctx context.Context, req CreateICPTaskRequest) (*icp.Task, error) {
	st, err := icp.ParseServiceType(req.QueryType)
	if err != nil {
		return nil, contract.Invalid(err.Error())
	}
	query := strings.TrimSpace(req.Query)
	if st == icp.ServiceWeb {
		query = normalizeICPQuery(query)
	}
	if query == "" {
		return nil, contract.Invalid("query is required")
	}
	if req.MaxPages <= 0 {
		req.MaxPages = 10
	}
	if req.MaxPages > 30 {
		req.MaxPages = 30
	}
	t := &icp.Task{
		ID:        newICPTaskID(),
		ProjectID: req.ProjectID,
		Name:      strings.TrimSpace(req.Name),
		Query:     query,
		QueryType: st.String(),
		Status:    icp.TaskPending,
		MaxPages:  req.MaxPages,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.store.CreateICPTask(ctx, t); err != nil {
		return nil, err
	}
	if err := s.start(t.ID); err != nil {
		return t, err
	}
	return t, nil
}

func normalizeICPQuery(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	// Domain-shaped input is normalized (scheme/path/port stripped). Company
	// names and filing numbers are passed through verbatim.
	if !strings.ContainsAny(raw, " \t") && strings.Contains(raw, ".") {
		if n := icp.NormalizeKeyword(raw); n != "" {
			return n
		}
	}
	return raw
}

func (s *ICPTaskService) start(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.accepting {
		return contract.Conflict("icp task service is shutting down; task left pending for recovery")
	}
	if _, running := s.cancels[id]; running {
		return nil
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.run(id)
	}()
	return nil
}

func (s *ICPTaskService) run(id string) {
	s.mu.Lock()
	root := s.root
	s.mu.Unlock()
	ctx, cancel := context.WithCancel(root)
	s.mu.Lock()
	s.cancels[id] = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.cancels, id)
		s.mu.Unlock()
	}()

	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		s.finish(id, icp.TaskStopped, nil, ctx.Err())
		return
	}

	t, err := s.store.GetICPTask(ctx, id)
	if err != nil {
		s.log.Warn("icp task load failed", "task", id, "err", err)
		return
	}
	now := time.Now().UTC()
	t.Status = icp.TaskRunning
	t.StartedAt = &now
	t.Error = ""
	if err := s.store.UpdateICPTask(ctx, t); err != nil {
		s.log.Warn("icp task start failed", "task", id, "err", err)
		return
	}

	st, _ := icp.ParseServiceType(t.QueryType)
	res, err := s.client.QueryAllType(ctx, t.Query, st, t.MaxPages)
	s.finish(id, icp.TaskCompleted, res, err)
}

func (s *ICPTaskService) finish(id string, status icp.TaskStatus, res *icp.Result, runErr error) {
	ctx := context.Background()
	t, err := s.store.GetICPTask(ctx, id)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	t.Status = status
	t.FinishedAt = &now
	if res != nil {
		t.Records = res.Records
		t.RecordCount = len(res.Records)
		t.Total = res.Total
		t.Pages = res.Pages
	}
	switch {
	case runErr == nil:
	case errors.Is(runErr, context.Canceled):
		t.Status = icp.TaskStopped
		t.Error = "已停止"
	default:
		t.Status = icp.TaskFailed
		t.Error = runErr.Error()
	}
	if err := s.store.UpdateICPTask(ctx, t); err != nil {
		s.log.Warn("icp task finish failed", "task", id, "err", err)
	}
}

func (s *ICPTaskService) resolve(ctx context.Context, ref string) (*icp.Task, error) {
	if t, err := s.store.GetICPTask(ctx, ref); err == nil {
		return t, nil
	}
	var seq int
	if _, err := fmt.Sscanf(ref, "%d", &seq); err == nil && seq > 0 {
		return s.store.GetICPTaskBySeq(ctx, seq)
	}
	return nil, contract.NotFound("icp task not found")
}

func (s *ICPTaskService) Get(ctx context.Context, ref string) (*icp.Task, error) {
	return s.resolve(ctx, ref)
}

func (s *ICPTaskService) List(ctx context.Context, q icp.TaskQuery) (*ICPTaskList, error) {
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 50
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	items, err := s.store.ListICPTasks(ctx, q)
	if err != nil {
		return nil, err
	}
	total, err := s.store.CountICPTasks(ctx, q)
	if err != nil {
		return nil, err
	}
	stats := make(map[string]int, 5)
	for _, st := range []icp.TaskStatus{icp.TaskPending, icp.TaskRunning, icp.TaskCompleted, icp.TaskFailed, icp.TaskStopped} {
		n, cerr := s.store.CountICPTasks(ctx, icp.TaskQuery{ProjectID: q.ProjectID, Status: string(st)})
		if cerr != nil {
			return nil, cerr
		}
		stats[string(st)] = n
	}
	return &ICPTaskList{Items: items, Total: total, Offset: q.Offset, Limit: q.Limit, Stats: stats}, nil
}

// Batch applies stop|retry|delete to multiple task ids. Every row reports its
// own outcome so one bad id cannot hide the rest.
func (s *ICPTaskService) Batch(ctx context.Context, action string, ids []string) (*ICPTaskBatchResult, error) {
	if len(ids) == 0 {
		return nil, contract.Invalid("ids is required")
	}
	out := &ICPTaskBatchResult{Items: make([]ICPTaskBatchItem, 0, len(ids))}
	for _, id := range ids {
		var err error
		switch action {
		case "stop":
			_, err = s.Stop(ctx, id)
		case "retry":
			_, err = s.Retry(ctx, id)
		case "delete":
			err = s.Delete(ctx, id)
		default:
			return nil, contract.Invalid("action must be stop, retry or delete")
		}
		if err != nil {
			out.Failed++
			out.Items = append(out.Items, ICPTaskBatchItem{ID: id, Error: err.Error()})
		} else {
			out.Succeeded++
			out.Items = append(out.Items, ICPTaskBatchItem{ID: id, OK: true})
		}
	}
	return out, nil
}

// ExportTasks loads several tasks with their records for a combined export.
func (s *ICPTaskService) ExportTasks(ctx context.Context, ids []string) ([]*icp.Task, error) {
	out := make([]*icp.Task, 0, len(ids))
	for _, id := range ids {
		t, err := s.Get(ctx, id)
		if err != nil {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *ICPTaskService) Stop(ctx context.Context, ref string) (*icp.Task, error) {
	t, err := s.resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	if t.Status.Terminal() {
		return t, nil
	}
	s.mu.Lock()
	cancel := s.cancels[t.ID]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return t, nil
}

func (s *ICPTaskService) Retry(ctx context.Context, ref string) (*icp.Task, error) {
	t, err := s.resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	if !t.Status.Terminal() {
		return nil, contract.Conflict("task is still running")
	}
	s.mu.Lock()
	if cancel := s.cancels[t.ID]; cancel != nil {
		cancel()
		delete(s.cancels, t.ID)
	}
	s.mu.Unlock()
	t.Status = icp.TaskPending
	t.Error = ""
	t.Records = nil
	t.Total, t.RecordCount, t.Pages = 0, 0, 0
	t.StartedAt, t.FinishedAt = nil, nil
	if err := s.store.UpdateICPTask(ctx, t); err != nil {
		return nil, err
	}
	if err := s.start(t.ID); err != nil {
		return t, err
	}
	return t, nil
}

func (s *ICPTaskService) Delete(ctx context.Context, ref string) error {
	t, err := s.resolve(ctx, ref)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if cancel := s.cancels[t.ID]; cancel != nil {
		cancel()
		delete(s.cancels, t.ID)
	}
	s.mu.Unlock()
	return s.store.DeleteICPTask(ctx, t.ID)
}

// Recover requeues every persisted pending or interrupted task onto the
// runtime's root context. It is called once during startup, before the DB can
// be closed, so a process crash cannot leave work permanently running.
func (s *ICPTaskService) Recover(ctx context.Context) error {
	s.mu.Lock()
	s.root = ctx
	s.accepting = true
	s.mu.Unlock()
	for _, status := range []string{string(icp.TaskPending), string(icp.TaskRunning)} {
		for offset := 0; ; offset += 500 {
			tasks, err := s.store.ListICPTasks(ctx, icp.TaskQuery{Status: status, Limit: 500, Offset: offset})
			if err != nil {
				return err
			}
			for _, task := range tasks {
				if err := s.start(task.ID); err != nil {
					return err
				}
			}
			if len(tasks) < 500 {
				break
			}
		}
	}
	return nil
}

// Shutdown stops accepting work, cancels active requests, and waits for their
// final state to be persisted before the runtime closes the database.
func (s *ICPTaskService) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.accepting = false
	for _, cancel := range s.cancels {
		cancel()
	}
	s.mu.Unlock()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Cooldown exposes the registry client's WAF cooldown for the REST layer.
func (s *ICPTaskService) Cooldown() time.Duration {
	if s.client == nil {
		return 0
	}
	return s.client.Cooldown()
}

// Client returns the shared synchronous lookup client (used by the asset
// detail endpoint and MCP lookup_icp).
func (s *ICPTaskService) Client() *icp.Client { return s.client }
