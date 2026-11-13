package rules

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// FalsePositiveService manages durable finding-suppression rules.
type FalsePositiveService struct {
	store    model.FalsePositiveStore
	projects asset.ProjectStore
}

func NewFalsePositiveService(store model.FalsePositiveStore, projects asset.ProjectStore) *FalsePositiveService {
	return &FalsePositiveService{store: store, projects: projects}
}

func (s *FalsePositiveService) Create(ctx context.Context, rule *model.FalsePositive) error {
	if err := s.normalize(ctx, rule); err != nil {
		return err
	}
	now := time.Now().UTC()
	rule.Enabled = true
	rule.ID = "fp_suppress_" + uuid.NewString()
	rule.CreatedAt, rule.UpdatedAt = now, now
	rule.CreatedBy, _ = audit.ActorFrom(ctx)
	if err := s.store.CreateFalsePositive(ctx, rule); err != nil {
		return err
	}
	return nil
}

func (s *FalsePositiveService) Update(ctx context.Context, id string, input *model.FalsePositive) error {
	rule, err := s.store.GetFalsePositive(ctx, id)
	if err != nil {
		return err
	}
	input.ID = rule.ID
	input.CreatedAt = rule.CreatedAt
	input.CreatedBy = rule.CreatedBy
	if err := s.normalize(ctx, input); err != nil {
		return err
	}
	input.UpdatedAt = time.Now().UTC()
	return s.store.UpdateFalsePositive(ctx, input)
}

func (s *FalsePositiveService) Delete(ctx context.Context, id string) error {
	return s.store.DeleteFalsePositive(ctx, id)
}

func (s *FalsePositiveService) List(ctx context.Context, search string, offset, limit int) (*contract.Page[*model.FalsePositive], error) {
	rules, err := s.store.ListFalsePositives(ctx)
	if err != nil {
		return nil, err
	}
	search = strings.ToLower(strings.TrimSpace(search))
	filtered := make([]*model.FalsePositive, 0, len(rules))
	for _, rule := range rules {
		if search != "" && !strings.Contains(strings.ToLower(rule.TemplateID+" "+rule.Target+" "+rule.Matcher+" "+rule.Reason), search) {
			continue
		}
		filtered = append(filtered, rule)
	}
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	total := len(filtered)
	if offset > total {
		offset = total
	}
	end := min(offset+limit, total)
	items := filtered[offset:end]
	if items == nil {
		items = []*model.FalsePositive{}
	}
	return &contract.Page[*model.FalsePositive]{Items: items, Total: total, Offset: offset, Limit: limit, HasMore: end < total}, nil
}

func (s *FalsePositiveService) normalize(ctx context.Context, rule *model.FalsePositive) error {
	rule.TemplateID = strings.TrimSpace(rule.TemplateID)
	rule.Target = strings.TrimSpace(rule.Target)
	rule.Matcher = strings.TrimSpace(rule.Matcher)
	rule.ProjectID = strings.TrimSpace(rule.ProjectID)
	if rule.TemplateID == "" {
		return contract.Invalid("template_id is required")
	}
	if len(rule.Target) > 2048 || len(rule.Matcher) > 512 || len(rule.Reason) > 2000 {
		return contract.Invalid("false-positive fields exceed their size limits")
	}
	if rule.ProjectID != "" {
		proj, err := contract.ResolveProjectRef(ctx, s.projects, rule.ProjectID)
		if err != nil {
			return err
		}
		rule.ProjectID = proj.ID
	}
	return nil
}
