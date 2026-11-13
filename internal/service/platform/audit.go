package platform

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// AuditService records security-relevant operations (批次 5). The write path
// is fire-and-forget: a failing audit write is logged and the audited
// operation proceeds. The nil receiver is a no-op, so services can be wired
// unconditionally and tests without an audit store just skip records.
type AuditService struct {
	store audit.Store
	log   *slog.Logger
}

// NewAuditService builds the service; store may be nil (records become
// no-ops, e.g. minimal test stores).
func NewAuditService(store audit.Store, log *slog.Logger) *AuditService {
	if log == nil {
		log = slog.Default()
	}
	return &AuditService{store: store, log: log}
}

// Record derives the actor from the context (audit.WithActor set by the REST
// auth middleware / MCP gate; "system" for background and stdio paths) and
// writes one entry. Never fails.
func (s *AuditService) Record(ctx context.Context, action, objectType, objectID, detail string) {
	if s == nil || s.store == nil {
		return
	}
	actor, kind := audit.ActorFrom(ctx)
	s.write(&audit.Entry{ //nolint:contextcheck // write detaches on purpose (see write)
		Actor: actor, ActorKind: kind,
		Action: action, ObjectType: objectType, ObjectID: objectID, Detail: detail,
	})
}

// RecordEntry writes a fully-formed entry (used by the API layer where the
// request IP is known). Fills ID/timestamp defaults; never fails.
func (s *AuditService) RecordEntry(e *audit.Entry) {
	if s == nil || s.store == nil {
		return
	}
	if e.Actor == "" {
		e.Actor, e.ActorKind = "system", audit.KindSystem
	}
	s.write(e) //nolint:contextcheck // write detaches on purpose (see write)
}

func (s *AuditService) write(e *audit.Entry) {
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	// context.Background() is deliberate: a cancelled request (client hung up
	// right after the audited operation) must not drop the audit write. This is
	// the only request-path use — everything else threads the caller's ctx.
	if err := s.store.RecordAudit(context.Background(), e); err != nil { //nolint:contextcheck
		s.log.Warn("audit record failed", "action", e.Action, "err", err)
	}
}

// AuditQueryRequest is the parsed GET /audit-logs filter set.
type AuditQueryRequest struct {
	Action     string
	Actor      string
	ObjectType string
	ObjectID   string
	Since      *time.Time
	Until      *time.Time
	Limit      int
	Offset     int
}

// List returns audit entries newest-first.
func (s *AuditService) List(ctx context.Context, q AuditQueryRequest) ([]*audit.Entry, error) {
	if s == nil || s.store == nil {
		return nil, nil
	}
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 100
	}
	return s.store.ListAudit(ctx, audit.Query{
		Action: q.Action, Actor: q.Actor, ObjectType: q.ObjectType, ObjectID: q.ObjectID,
		Since: q.Since, Until: q.Until, Limit: q.Limit, Offset: q.Offset,
	})
}

// Count returns the number of entries matching the filter set.
func (s *AuditService) Count(ctx context.Context, q AuditQueryRequest) (int, error) {
	if s == nil || s.store == nil {
		return 0, nil
	}
	return s.store.CountAudit(ctx, audit.Query{
		Action: q.Action, Actor: q.Actor, ObjectType: q.ObjectType, ObjectID: q.ObjectID,
		Since: q.Since, Until: q.Until,
	})
}

// Delete removes explicitly selected audit entries. The API records a new
// audit event after deletion so the administrative action itself stays visible.
func (s *AuditService) Delete(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 || len(ids) > 500 {
		return 0, contract.Invalid("select between 1 and 500 audit entries")
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if _, err := uuid.Parse(id); err != nil {
			return 0, contract.Invalid("audit entry IDs must be valid UUIDs")
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if s == nil || s.store == nil {
		return 0, nil
	}
	return s.store.DeleteAudit(ctx, unique)
}

// ParseAuditQuery reads the shared filter syntax (also used by MCP). All
// parts optional: action, actor, object_type, object_id, since, until (RFC3339
// or YYYY-MM-DD), limit, offset.
func ParseAuditQuery(action, actor, objectType, objectID, since, until, limit, offset string) (AuditQueryRequest, error) {
	q := AuditQueryRequest{
		Action:     strings.TrimSpace(action),
		Actor:      strings.TrimSpace(actor),
		ObjectType: strings.TrimSpace(objectType),
		ObjectID:   strings.TrimSpace(objectID),
	}
	var err error
	if q.Since, err = parseAuditTime(since); err != nil {
		return q, err
	}
	if q.Until, err = parseAuditTime(until); err != nil {
		return q, err
	}
	if limit != "" {
		n, conv := strconv.Atoi(limit)
		if conv != nil || n < 1 {
			return q, contract.Invalid("limit must be a positive integer")
		}
		q.Limit = n
	}
	if offset != "" {
		n, conv := strconv.Atoi(offset)
		if conv != nil || n < 0 {
			return q, contract.Invalid("offset must be a non-negative integer")
		}
		q.Offset = n
	}
	return q, nil
}

func parseAuditTime(v string) (*time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, v); err == nil {
			return &t, nil
		}
	}
	return nil, contract.Invalid("since/until must be RFC3339 or YYYY-MM-DD")
}
