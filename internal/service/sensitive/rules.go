package sensitive

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	sens "github.com/xyuxu/xlens/internal/capability/sensitive"
	"github.com/xyuxu/xlens/internal/extract"
	"github.com/xyuxu/xlens/internal/storage"
)

const (
	// BuiltinRulePrefix is the stable override namespace for catalog rules.
	BuiltinRulePrefix = "builtin:"
	// SourceBuiltin / SourceCustom are the two rule sources exposed to the
	// console.
	SourceBuiltin = "builtin"
	SourceCustom  = "custom"
)

var (
	ErrRuleNotFound       = storage.ErrSensitiveRuleNotFound
	ErrRuleExists         = storage.ErrSensitiveRuleExists
	ErrOverrideNotFound   = storage.ErrSensitiveRuleOverrideNotFound
	ErrGlobalRuleReadOnly = errors.New("global sensitive rule is read-only from project scope")
	ErrInvalidRule        = errors.New("invalid sensitive rule")
)

// Rule is the read view of one effective rule (builtin or custom). JSON tags
// make the REST contract explicit (snake_case, matching the API surface).
type Rule struct {
	ID          string    `json:"id"`
	ProjectID   *string   `json:"project_id,omitempty"`
	Name        string    `json:"name"`
	Pattern     string    `json:"pattern"`
	Keywords    []string  `json:"keywords"`
	Severity    string    `json:"severity"`
	ValueGroup  int       `json:"value_group"`
	Description string    `json:"description"`
	Enabled     bool      `json:"enabled"`
	Source      string    `json:"source"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// RuleQuery filters the effective rule list. ProjectID is supplied to the
// service method, not here.
type RuleQuery struct {
	Enabled *bool
	Source  string
	Search  string
	Limit   int
	Offset  int
}

type Option func(*RuleService)

func WithClock(now func() time.Time) Option {
	return func(s *RuleService) {
		if now != nil {
			s.clock = now
		}
	}
}

// RuleService owns custom-rule CRUD, project overrides and engine snapshots.
// It performs no scanning and no HTTP.
type RuleService struct {
	repo  *storage.SensitiveRuleRepo
	clock func() time.Time
}

func NewRuleService(repo *storage.SensitiveRuleRepo, opts ...Option) *RuleService {
	s := &RuleService{repo: repo, clock: func() time.Time { return time.Now().UTC() }}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *RuleService) now() time.Time { return s.clock().UTC() }

// CreateRule creates a custom rule. projectID nil means a global rule.
func (s *RuleService) CreateRule(ctx context.Context, projectID *string, spec sens.RuleSpec) (*Rule, error) {
	scope, err := normalizeProjectID(projectID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(spec.ID) == "" {
		spec.ID = "custom_" + uuid.NewString()
	}
	normalized, err := validateSpec(spec)
	if err != nil {
		return nil, err
	}
	enabled := true
	if normalized.Enabled != nil {
		enabled = *normalized.Enabled
	}
	now := s.now()
	rule := &storage.SensitiveRule{
		ID: normalized.ID, ProjectID: scope, Name: normalized.Name, Pattern: normalized.Pattern,
		Keywords: normalized.Keywords, Severity: normalized.Severity, ValueGroup: normalized.ValueGroup,
		Enabled: enabled, Description: normalized.Description, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repo.CreateSensitiveRule(ctx, rule); err != nil {
		return nil, mapRuleErr(err)
	}
	return toRule(rule, SourceCustom, enabled), nil
}

// GetRule returns a global or project-owned rule using effective overrides.
func (s *RuleService) GetRule(ctx context.Context, projectID, id string) (*Rule, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("project_id is required")
	}
	id = strings.TrimPrefix(strings.TrimSpace(id), BuiltinRulePrefix)
	if builtin, ok := builtinByID(id); ok {
		enabled, err := s.effectiveBuiltinEnabled(ctx, projectID, builtin.ID)
		if err != nil {
			return nil, err
		}
		return builtinRuleView(builtin, enabled), nil
	}
	rule, err := s.repo.GetSensitiveRuleForProject(ctx, projectID, id)
	if err != nil {
		return nil, mapRuleErr(err)
	}
	enabled, err := s.effectiveCustomEnabled(ctx, projectID, rule)
	if err != nil {
		return nil, err
	}
	return toRule(rule, SourceCustom, enabled), nil
}

// ListForProject returns builtins plus global/project custom rules, with
// project overrides applied, filtered and paginated in one snapshot.
func (s *RuleService) ListForProject(ctx context.Context, projectID string, q RuleQuery) ([]Rule, error) {
	rules, err := s.effectiveRules(ctx, projectID)
	if err != nil {
		return nil, err
	}
	rules = filterRules(rules, q)
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	if offset >= len(rules) {
		return []Rule{}, nil
	}
	rules = rules[offset:]
	if len(rules) > limit {
		rules = rules[:limit]
	}
	return rules, nil
}

func (s *RuleService) CountForProject(ctx context.Context, projectID string, q RuleQuery) (int, error) {
	rules, err := s.effectiveRules(ctx, projectID)
	if err != nil {
		return 0, err
	}
	return len(filterRules(rules, q)), nil
}

func (s *RuleService) effectiveRules(ctx context.Context, projectID string) ([]Rule, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("project_id is required")
	}
	overrides, err := s.overrideMap(ctx, projectID)
	if err != nil {
		return nil, err
	}
	rules := make([]Rule, 0, len(extract.BuiltInSecretRules())+8)
	for _, spec := range extract.BuiltInSecretRules() {
		enabled := true
		if o, ok := overrides[BuiltinRulePrefix+spec.ID]; ok {
			enabled = o.Enabled
		}
		rules = append(rules, *builtinRuleView(spec, enabled))
	}
	custom, err := s.repo.ListAllSensitiveRulesForProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	for _, rule := range custom {
		enabled := rule.Enabled
		if o, ok := overrides[rule.ID]; ok {
			enabled = o.Enabled
		}
		rules = append(rules, *toRule(rule, SourceCustom, enabled))
	}
	return rules, nil
}

// UpdateRule updates a project-local custom rule. Global rules are read-only
// from project scope; this is the service-level permission boundary.
func (s *RuleService) UpdateRule(ctx context.Context, projectID, id string, spec sens.RuleSpec) (*Rule, error) {
	projectID = strings.TrimSpace(projectID)
	rule, err := s.repo.GetSensitiveRule(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, mapRuleErr(err)
	}
	if rule.ProjectID == nil {
		return nil, ErrGlobalRuleReadOnly
	}
	if *rule.ProjectID != projectID {
		return nil, ErrRuleNotFound
	}
	if spec.ID == "" {
		spec.ID = rule.ID
	}
	if spec.Enabled == nil {
		enabled := rule.Enabled
		spec.Enabled = &enabled
	}
	normalized, err := validateSpec(spec)
	if err != nil {
		return nil, err
	}
	enabled := true
	if normalized.Enabled != nil {
		enabled = *normalized.Enabled
	}
	rule.Name = normalized.Name
	rule.Pattern = normalized.Pattern
	rule.Keywords = normalized.Keywords
	rule.Severity = normalized.Severity
	rule.ValueGroup = normalized.ValueGroup
	rule.Enabled = enabled
	rule.Description = normalized.Description
	rule.UpdatedAt = s.now()
	if err := s.repo.UpdateSensitiveRule(ctx, rule); err != nil {
		return nil, mapRuleErr(err)
	}
	return toRule(rule, SourceCustom, enabled), nil
}

func (s *RuleService) DeleteRule(ctx context.Context, projectID, id string) error {
	projectID = strings.TrimSpace(projectID)
	rule, err := s.repo.GetSensitiveRule(ctx, strings.TrimSpace(id))
	if err != nil {
		return mapRuleErr(err)
	}
	if rule.ProjectID == nil {
		return ErrGlobalRuleReadOnly
	}
	if *rule.ProjectID != projectID {
		return ErrRuleNotFound
	}
	return mapRuleErr(s.repo.DeleteSensitiveRule(ctx, rule.ID))
}

// --- Global-scope adapters (system_admin console surface) -----------------
//
// The console distinguishes "configure this project" from "curate the global
// catalog". The project-scope methods above intentionally refuse global rows
// (ErrGlobalRuleReadOnly) so a project-scoped caller can never mutate the
// shared catalog; the methods below are their global counterpart and refuse
// project-owned rows for the same reason. The HTTP layer gates them to
// system_admin; the service keeps the row-affinity invariants regardless.

// GetGlobalRule returns one global custom rule (no override context).
func (s *RuleService) GetGlobalRule(ctx context.Context, id string) (*Rule, error) {
	rule, err := s.repo.GetSensitiveRule(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, mapRuleErr(err)
	}
	if rule.ProjectID != nil {
		return nil, ErrRuleNotFound
	}
	return toRule(rule, SourceCustom, rule.Enabled), nil
}

// ListGlobalRules lists the global custom rules (limit/offset/search/source/
// enabled filters via RuleQuery). Builtins are not listed here: they are
// catalog constants shown per project.
func (s *RuleService) ListGlobalRules(ctx context.Context, q RuleQuery) ([]Rule, error) {
	rows, err := s.repo.ListSensitiveRules(ctx, storage.SensitiveRuleQuery{
		ProjectID: nil, Enabled: q.Enabled, Limit: 0, Offset: 0,
	})
	if err != nil {
		return nil, err
	}
	rules := make([]Rule, 0, len(rows))
	for _, rule := range rows {
		rules = append(rules, *toRule(rule, SourceCustom, rule.Enabled))
	}
	rules = filterRules(rules, q)
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	if offset >= len(rules) {
		return []Rule{}, nil
	}
	rules = rules[offset:]
	if len(rules) > limit {
		rules = rules[:limit]
	}
	return rules, nil
}

// CountGlobalRules returns the filtered global-rule total (paging envelope).
func (s *RuleService) CountGlobalRules(ctx context.Context, q RuleQuery) (int, error) {
	rows, err := s.repo.ListSensitiveRules(ctx, storage.SensitiveRuleQuery{ProjectID: nil, Enabled: q.Enabled})
	if err != nil {
		return 0, err
	}
	rules := make([]Rule, 0, len(rows))
	for _, rule := range rows {
		rules = append(rules, *toRule(rule, SourceCustom, rule.Enabled))
	}
	return len(filterRules(rules, q)), nil
}

// UpdateGlobalRule updates a global custom rule from the global scope.
func (s *RuleService) UpdateGlobalRule(ctx context.Context, id string, spec sens.RuleSpec) (*Rule, error) {
	rule, err := s.repo.GetSensitiveRule(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, mapRuleErr(err)
	}
	if rule.ProjectID != nil {
		return nil, ErrRuleNotFound
	}
	if strings.TrimSpace(spec.ID) == "" {
		spec.ID = rule.ID
	} else if strings.TrimSpace(spec.ID) != rule.ID {
		spec.ID = rule.ID // the id is addressable, not mutable
	}
	if spec.Enabled == nil {
		enabled := rule.Enabled
		spec.Enabled = &enabled
	}
	normalized, err := validateSpec(spec)
	if err != nil {
		return nil, err
	}
	enabled := true
	if normalized.Enabled != nil {
		enabled = *normalized.Enabled
	}
	rule.Name = normalized.Name
	rule.Pattern = normalized.Pattern
	rule.Keywords = normalized.Keywords
	rule.Severity = normalized.Severity
	rule.ValueGroup = normalized.ValueGroup
	rule.Enabled = enabled
	rule.Description = normalized.Description
	rule.UpdatedAt = s.now()
	if err := s.repo.UpdateSensitiveRule(ctx, rule); err != nil {
		return nil, mapRuleErr(err)
	}
	return toRule(rule, SourceCustom, enabled), nil
}

// DeleteGlobalRule removes a global custom rule from the global scope.
func (s *RuleService) DeleteGlobalRule(ctx context.Context, id string) error {
	rule, err := s.repo.GetSensitiveRule(ctx, strings.TrimSpace(id))
	if err != nil {
		return mapRuleErr(err)
	}
	if rule.ProjectID != nil {
		return ErrRuleNotFound
	}
	return mapRuleErr(s.repo.DeleteSensitiveRule(ctx, rule.ID))
}

// SetGlobalEnabled toggles a global custom rule's enabled flag — the
// catalog default for every project. Per-project overrides keep winning
// where they exist. Builtin rules have no global toggle (they are catalog
// constants; projects override them per-project), and project-owned rules
// are out of scope here.
func (s *RuleService) SetGlobalEnabled(ctx context.Context, id string, enabled bool) (*Rule, error) {
	rule, err := s.repo.GetSensitiveRule(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, mapRuleErr(err)
	}
	if rule.ProjectID != nil {
		return nil, ErrRuleNotFound
	}
	if err := s.repo.SetSensitiveRuleEnabled(ctx, rule.ID, enabled, s.now()); err != nil {
		return nil, err
	}
	rule.Enabled = enabled
	return toRule(rule, SourceCustom, enabled), nil
}

// SetEnabled enables/disables a builtin, global custom or project custom rule
// for one project. Builtin/global rules use the override table; project-local
// custom rules update their own enabled flag.
func (s *RuleService) SetEnabled(ctx context.Context, projectID, ruleID string, enabled bool) error {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return fmt.Errorf("project_id is required")
	}
	ruleID = strings.TrimSpace(ruleID)
	if _, ok := builtinByID(ruleID); ok {
		ruleID = BuiltinRulePrefix + ruleID
	}
	if strings.HasPrefix(ruleID, BuiltinRulePrefix) {
		id := strings.TrimPrefix(ruleID, BuiltinRulePrefix)
		if _, ok := builtinByID(id); !ok {
			return ErrRuleNotFound
		}
		return s.setOverride(ctx, projectID, ruleID, enabled)
	}
	rule, err := s.repo.GetSensitiveRule(ctx, ruleID)
	if err != nil {
		return mapRuleErr(err)
	}
	if rule.ProjectID != nil && *rule.ProjectID != projectID {
		return ErrRuleNotFound
	}
	if rule.ProjectID != nil {
		return mapRuleErr(s.repo.SetSensitiveRuleEnabled(ctx, rule.ID, enabled, s.now()))
	}
	return s.setOverride(ctx, projectID, ruleID, enabled)
}

func (s *RuleService) setOverride(ctx context.Context, projectID, ruleID string, enabled bool) error {
	now := s.now()
	return mapOverrideErr(s.repo.SetSensitiveRuleOverride(ctx, &storage.SensitiveRuleOverride{
		ProjectID: projectID, RuleID: ruleID, Enabled: enabled, CreatedAt: now, UpdatedAt: now,
	}))
}

// ListOverrides returns a project's raw enable/disable overrides.
func (s *RuleService) ListOverrides(ctx context.Context, projectID string) ([]*storage.SensitiveRuleOverride, error) {
	return s.repo.ListSensitiveRuleOverrides(ctx, strings.TrimSpace(projectID))
}

// ErrInvalidScope marks request-shape failures from the API boundary
// (empty project ids, unknown builtin refs) so transports map them to 4xx
// instead of the generic 500.
var ErrInvalidScope = errors.New("invalid sensitive rule scope")

// EngineForProject builds an immutable detection snapshot: builtin catalog +
// global custom + project custom, with project overrides applied. The service
// caches nothing; callers reload explicitly after rule changes.
func (s *RuleService) EngineForProject(ctx context.Context, projectID string) (*sens.Engine, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("project_id is required")
	}
	overrides, err := s.overrideMap(ctx, projectID)
	if err != nil {
		return nil, err
	}
	custom, err := s.repo.ListAllSensitiveRulesForProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	specs := make([]sens.RuleSpec, 0, len(custom))
	disabled := make([]string, 0)
	for _, rule := range custom {
		enabled := rule.Enabled
		if o, ok := overrides[rule.ID]; ok {
			enabled = o.Enabled
		}
		flag := enabled
		specs = append(specs, sens.RuleSpec{
			ID: rule.ID, Name: rule.Name, Pattern: rule.Pattern, Keywords: append([]string(nil), rule.Keywords...),
			Severity: rule.Severity, ValueGroup: rule.ValueGroup, Description: rule.Description, Enabled: &flag,
		})
	}
	for ruleID, o := range overrides {
		if !strings.HasPrefix(ruleID, BuiltinRulePrefix) || o.Enabled {
			continue
		}
		id := strings.TrimPrefix(ruleID, BuiltinRulePrefix)
		if _, ok := builtinByID(id); ok {
			disabled = append(disabled, id)
		}
	}
	engine, err := sens.NewEngine(sens.Config{CustomRules: specs, DisableRules: disabled})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRule, err)
	}
	return engine, nil
}

func (s *RuleService) effectiveBuiltinEnabled(ctx context.Context, projectID, id string) (bool, error) {
	o, err := s.repo.GetSensitiveRuleOverride(ctx, projectID, BuiltinRulePrefix+id)
	if errors.Is(err, storage.ErrSensitiveRuleOverrideNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return o.Enabled, nil
}

func (s *RuleService) effectiveCustomEnabled(ctx context.Context, projectID string, rule *storage.SensitiveRule) (bool, error) {
	o, err := s.repo.GetSensitiveRuleOverride(ctx, projectID, rule.ID)
	if errors.Is(err, storage.ErrSensitiveRuleOverrideNotFound) {
		return rule.Enabled, nil
	}
	if err != nil {
		return false, err
	}
	return o.Enabled, nil
}

func (s *RuleService) overrideMap(ctx context.Context, projectID string) (map[string]*storage.SensitiveRuleOverride, error) {
	overrides, err := s.repo.ListSensitiveRuleOverrides(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*storage.SensitiveRuleOverride, len(overrides))
	for _, o := range overrides {
		out[o.RuleID] = o
	}
	return out, nil
}

func normalizeProjectID(projectID *string) (*string, error) {
	if projectID == nil {
		return nil, nil
	}
	id := strings.TrimSpace(*projectID)
	if id == "" {
		return nil, fmt.Errorf("project_id must be empty for global or a non-empty project id")
	}
	return &id, nil
}

func validateSpec(spec sens.RuleSpec) (sens.RuleSpec, error) {
	spec.ID = strings.TrimSpace(spec.ID)
	spec.Name = strings.TrimSpace(spec.Name)
	spec.Severity = strings.TrimSpace(spec.Severity)
	if spec.Severity == "" {
		spec.Severity = string(sens.DefaultSeverity)
	}
	keywords := make([]string, 0, len(spec.Keywords))
	for _, kw := range spec.Keywords {
		kw = strings.ToLower(strings.TrimSpace(kw))
		if kw != "" {
			keywords = append(keywords, kw)
		}
	}
	spec.Keywords = keywords
	if _, err := sens.NewEngine(sens.Config{CustomRules: []sens.RuleSpec{spec}}); err != nil {
		return spec, fmt.Errorf("%w: %v", ErrInvalidRule, err)
	}
	return spec, nil
}

func builtinByID(id string) (extract.SecretRuleSpec, bool) {
	for _, spec := range extract.BuiltInSecretRules() {
		if spec.ID == id {
			return spec, true
		}
	}
	return extract.SecretRuleSpec{}, false
}

func builtinRuleView(spec extract.SecretRuleSpec, enabled bool) *Rule {
	return &Rule{
		ID: spec.ID, Name: spec.Name, Pattern: spec.Pattern, Keywords: append([]string(nil), spec.Keywords...),
		Severity: spec.Severity, Description: spec.Description, Enabled: enabled, Source: SourceBuiltin,
	}
}

func toRule(rule *storage.SensitiveRule, source string, enabled bool) *Rule {
	if rule == nil {
		return nil
	}
	return &Rule{
		ID: rule.ID, ProjectID: rule.ProjectID, Name: rule.Name, Pattern: rule.Pattern,
		Keywords: append([]string(nil), rule.Keywords...), Severity: rule.Severity, ValueGroup: rule.ValueGroup,
		Description: rule.Description, Enabled: enabled, Source: source,
		CreatedAt: rule.CreatedAt, UpdatedAt: rule.UpdatedAt,
	}
}

func filterRules(rules []Rule, q RuleQuery) []Rule {
	source := strings.TrimSpace(strings.ToLower(q.Source))
	search := strings.ToLower(strings.TrimSpace(q.Search))
	out := make([]Rule, 0, len(rules))
	for _, rule := range rules {
		if q.Enabled != nil && rule.Enabled != *q.Enabled {
			continue
		}
		if source != "" && rule.Source != source {
			continue
		}
		if search != "" {
			haystack := strings.ToLower(rule.ID + " " + rule.Name + " " + rule.Description + " " + rule.Pattern)
			if !strings.Contains(haystack, search) {
				continue
			}
		}
		out = append(out, rule)
	}
	return out
}

func mapRuleErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, storage.ErrSensitiveRuleNotFound):
		return ErrRuleNotFound
	case errors.Is(err, storage.ErrSensitiveRuleExists):
		return ErrRuleExists
	default:
		return err
	}
}

func mapOverrideErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, storage.ErrSensitiveRuleOverrideNotFound) {
		return ErrOverrideNotFound
	}
	return err
}
