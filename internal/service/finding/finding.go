// Package finding owns the shared finding-triage and evidence-content
// domain: the manual verdict layer for secret/vulnerability/takeover
// findings and the raw content-addressed evidence bodies addressed by
// asset attrs.body_hash. It is deliberately independent from the
// page-watch monitoring domain, which only keeps watch lifecycle and
// observation history.
package finding

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/storage"
)

// Triage statuses shared by secrets, vulnerabilities and takeover findings.
const (
	TriageNew           = "new"
	TriageConfirmed     = "confirmed"
	TriageIgnored       = "ignored"
	TriageFalsePositive = "false_positive"
	TriageResolved      = "resolved"
)

// Storage-level sentinel aliases. The REST layer maps these to
// transport errors (unobservable 404 for ownership mismatches).
var (
	ErrTriageNotFound      = storage.ErrFindingTriageNotFound
	ErrTriageAssetMismatch = storage.ErrFindingTriageAssetMismatch
	ErrTriageAssetMissing  = storage.ErrFindingTriageAssetMissing
	ErrInvalidTriageStatus = storage.ErrInvalidTriageStatus
	ErrContentNotFound     = storage.ErrContentNotFound
	// ErrContentNotText marks an evidence blob that is not valid UTF-8.
	// Byte evidence stays addressable; only text surfaces reject it.
	ErrContentNotText = storage.ErrContentNotText
)

// ValidTriageStatus mirrors the storage-level status whitelist for transport
// validation (new|confirmed|ignored|false_positive|resolved).
func ValidTriageStatus(status string) bool { return storage.ValidTriageStatus(status) }

// Triage is the manual verdict attached to one finding asset.
type Triage struct {
	ProjectID string    `json:"project_id"`
	AssetID   string    `json:"asset_id"`
	Status    string    `json:"status"`
	Note      string    `json:"note,omitempty"`
	UpdatedBy string    `json:"updated_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ContentBlob is the shared content-addressed evidence body (raw bytes).
// Consumers (asset evidence, secret bodies) validate their own UTF-8 text
// boundary; this service never coerces bytes lossily.
type ContentBlob struct {
	Hash        string    `json:"hash"`
	Body        []byte    `json:"-"`
	ContentType string    `json:"content_type"`
	Size        int64     `json:"size"`
	CreatedAt   time.Time `json:"created_at"`
}

// Repo is the storage seam the finding domain needs: finding-triage rows
// plus raw content-blob reads. *storage.PageWatchRepo (today) and the
// finding repo exposed by the storage layer satisfy it identically.
type Repo interface {
	SetFindingTriage(ctx context.Context, t *storage.FindingTriage) error
	GetFindingTriage(ctx context.Context, projectID, assetID string) (*storage.FindingTriage, error)
	ListFindingTriage(ctx context.Context, projectID, status string, limit, offset int) ([]*storage.FindingTriage, error)
	CountFindingTriage(ctx context.Context, projectID, status string) (int, error)
	GetContentBlob(ctx context.Context, hash string) (*storage.ContentBlob, error)
}

// Service implements the shared finding-triage and evidence-content domain
// over a PostgreSQL repository.
type Service struct {
	repo  Repo
	clock func() time.Time
}

// New builds a finding service over the triage/content repository seam.
func New(repo Repo) *Service {
	return &Service{repo: repo, clock: func() time.Time { return time.Now().UTC() }}
}

// WithClock overrides the clock (tests).
func WithClock(now func() time.Time) func(*Service) {
	return func(s *Service) {
		if now != nil {
			s.clock = now
		}
	}
}

func (s *Service) now() time.Time { return s.clock().UTC() }

// SetTriage upserts the manual verdict. Re-scans never reset it: only the
// fields explicitly written here change, so the verdict survives new runs.
func (s *Service) SetTriage(ctx context.Context, projectID, assetID, status, note, updatedBy string) (*Triage, error) {
	if strings.TrimSpace(projectID) == "" || strings.TrimSpace(assetID) == "" {
		return nil, fmt.Errorf("project_id and asset_id are required")
	}
	if !storage.ValidTriageStatus(status) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidTriageStatus, status)
	}
	now := s.now()
	existing, err := s.repo.GetFindingTriage(ctx, projectID, assetID)
	createdAt := now
	if err == nil {
		createdAt = existing.CreatedAt
	} else if !errors.Is(err, storage.ErrFindingTriageNotFound) {
		return nil, err
	}
	t := &storage.FindingTriage{
		ProjectID: projectID, AssetID: assetID, Status: status, Note: note,
		UpdatedBy: updatedBy, CreatedAt: createdAt, UpdatedAt: now,
	}
	if err := s.repo.SetFindingTriage(ctx, t); err != nil {
		return nil, err
	}
	return toTriage(t), nil
}

// GetTriage returns one finding's manual verdict (missing rows are
// ErrTriageNotFound — "no verdict recorded yet").
func (s *Service) GetTriage(ctx context.Context, projectID, assetID string) (*Triage, error) {
	t, err := s.repo.GetFindingTriage(ctx, projectID, assetID)
	if err != nil {
		if errors.Is(err, storage.ErrFindingTriageNotFound) {
			return nil, ErrTriageNotFound
		}
		return nil, err
	}
	return toTriage(t), nil
}

// ListTriage lists triaged findings for a project, optionally narrowed by
// one status.
func (s *Service) ListTriage(ctx context.Context, projectID, status string, limit, offset int) ([]*Triage, error) {
	rows, err := s.repo.ListFindingTriage(ctx, projectID, status, limit, offset)
	if err != nil {
		return nil, err
	}
	out := make([]*Triage, 0, len(rows))
	for _, t := range rows {
		out = append(out, toTriage(t))
	}
	return out, nil
}

// CountTriage counts triaged findings for a project, optionally narrowed by
// one status.
func (s *Service) CountTriage(ctx context.Context, projectID, status string) (int, error) {
	return s.repo.CountFindingTriage(ctx, projectID, status)
}

// GetContentBlob returns the shared content-addressed body for an exact
// hash (the minimal service seam for asset evidence reads). It performs no
// access control and no UTF-8 coercion: callers validate their transport
// semantics and text boundary. A missing or malformed hash is
// ErrContentNotFound.
func (s *Service) GetContentBlob(ctx context.Context, hash string) (*ContentBlob, error) {
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return nil, ErrContentNotFound
	}
	blob, err := s.repo.GetContentBlob(ctx, hash)
	if err != nil {
		if errors.Is(err, storage.ErrContentNotFound) {
			return nil, ErrContentNotFound
		}
		return nil, err
	}
	return &ContentBlob{
		Hash: blob.Hash, Body: blob.Content, ContentType: blob.ContentType,
		Size: blob.Size, CreatedAt: blob.CreatedAt,
	}, nil
}

func toTriage(t *storage.FindingTriage) *Triage {
	if t == nil {
		return nil
	}
	return &Triage{
		ProjectID: t.ProjectID, AssetID: t.AssetID, Status: t.Status, Note: t.Note,
		UpdatedBy: t.UpdatedBy, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}
