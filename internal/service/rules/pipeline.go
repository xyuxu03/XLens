package rules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/discovery"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// PipelineService manages user-defined pipeline specs (ADR 0010): the same
// document humans edit in the console and agents generate via MCP/REST.
type PipelineService struct {
	store    model.PipelineStore
	projects asset.ProjectStore
	log      *slog.Logger
}

// NewPipelineService builds the pipeline service.
func NewPipelineService(store model.PipelineStore, projects asset.ProjectStore, log *slog.Logger) *PipelineService {
	if log == nil {
		log = slog.Default()
	}
	return &PipelineService{store: store, projects: projects, log: log}
}

// PipelineRequest is the create/update payload. Spec carries the pipeline
// document (JSON object); name/title/description/scope may be lifted to the
// envelope, otherwise they are read from the spec.
type PipelineRequest struct {
	Name        string          `json:"name,omitempty"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description,omitempty"`
	Scope       string          `json:"scope,omitempty"` // global|project
	ProjectID   string          `json:"project_id,omitempty"`
	Spec        json.RawMessage `json:"spec"`
}

// PipelineDetail is a stored pipeline plus its compiled form (stage summary +
// diagnostics) for console/agent review.
type PipelineDetail struct {
	Pipeline *model.Pipeline        `json:"pipeline"`
	Compiled pipeline.CompileResult `json:"compiled"`
}

// Create validates and persists a pipeline.
func (s *PipelineService) Create(ctx context.Context, req PipelineRequest) (*PipelineDetail, error) {
	spec, raw, err := s.normalize(ctx, req)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	pid, err := s.resolveProjectID(ctx, req.ProjectID)
	if err != nil {
		return nil, err
	}
	p := &model.Pipeline{
		ID:            "pl_" + uuid.NewString(),
		Name:          spec.Name,
		Title:         spec.Title,
		Description:   spec.Description,
		Scope:         specScope(req),
		ProjectID:     pid,
		Spec:          raw,
		SchemaVersion: spec.SchemaVersion,
		Version:       1,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if p.SchemaVersion == 0 {
		p.SchemaVersion = pipeline.SpecVersion
	}
	if err := s.store.CreatePipeline(ctx, p); err != nil {
		if errors.Is(err, model.ErrConflict) {
			return nil, contract.Conflict(fmt.Sprintf("pipeline name %q already exists", p.Name))
		}
		return nil, err
	}
	return &PipelineDetail{Pipeline: p, Compiled: pipeline.Compile(spec)}, nil
}

// Update replaces a pipeline definition (name may change).
func (s *PipelineService) Update(ctx context.Context, ref string, req PipelineRequest) (*PipelineDetail, error) {
	p, err := s.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	spec, raw, err := s.normalize(ctx, req)
	if err != nil {
		return nil, err
	}
	pid, err := s.resolveProjectID(ctx, req.ProjectID)
	if err != nil {
		return nil, err
	}
	p.Name = spec.Name
	p.Title = spec.Title
	p.Description = spec.Description
	p.Scope = specScope(req)
	p.ProjectID = pid
	p.Spec = raw
	p.SchemaVersion = spec.SchemaVersion
	if p.SchemaVersion == 0 {
		p.SchemaVersion = pipeline.SpecVersion
	}
	p.Version++
	p.UpdatedAt = time.Now()
	if err := s.store.UpdatePipeline(ctx, p); err != nil {
		if errors.Is(err, model.ErrConflict) {
			return nil, contract.Conflict(fmt.Sprintf("pipeline name %q already exists", p.Name))
		}
		return nil, err
	}
	return &PipelineDetail{Pipeline: p, Compiled: pipeline.Compile(spec)}, nil
}

// Get returns a pipeline by id/seq/name with its compiled form.
func (s *PipelineService) Get(ctx context.Context, ref string) (*PipelineDetail, error) {
	p, err := s.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	return &PipelineDetail{Pipeline: p, Compiled: s.Compile(p)}, nil
}

// List returns global pipelines plus the project's own.
func (s *PipelineService) List(ctx context.Context, projectID string) ([]*PipelineDetail, error) {
	pid, err := s.resolveProjectID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	list, err := s.store.ListPipelines(ctx, pid)
	if err != nil {
		return nil, err
	}
	out := make([]*PipelineDetail, 0, len(list))
	for _, p := range list {
		out = append(out, &PipelineDetail{Pipeline: p, Compiled: s.Compile(p)})
	}
	return out, nil
}

// Delete removes a pipeline.
func (s *PipelineService) Delete(ctx context.Context, ref string) error {
	p, err := s.Resolve(ctx, ref)
	if err != nil {
		return err
	}
	return s.store.DeletePipeline(ctx, p.ID)
}

// ValidateSpec compiles a spec document without persisting it.
func (s *PipelineService) ValidateSpec(raw []byte) (pipeline.CompileResult, error) {
	spec, err := pipeline.DecodeSpecJSON(raw)
	if err != nil {
		return pipeline.CompileResult{}, contract.Invalid("spec: " + err.Error())
	}
	return pipeline.Compile(spec), nil
}

// ImportYAML decodes a YAML spec and persists it.
func (s *PipelineService) ImportYAML(ctx context.Context, yamlBytes []byte) (*PipelineDetail, error) {
	spec, err := pipeline.DecodeSpecYAML(yamlBytes)
	if err != nil {
		return nil, contract.Invalid("yaml: " + err.Error())
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return nil, err
	}
	return s.Create(ctx, PipelineRequest{Spec: raw})
}

// ExportYAML renders a stored pipeline as a portable YAML document.
func (s *PipelineService) ExportYAML(ctx context.Context, ref string) ([]byte, error) {
	p, err := s.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	spec, err := pipeline.DecodeSpecJSON(p.Spec)
	if err != nil {
		return nil, contract.Invalid("stored spec is not decodable: " + err.Error())
	}
	return pipeline.EncodeSpecYAML(spec)
}

// Resolve finds a pipeline by full id, public seq, or name.
func (s *PipelineService) Resolve(ctx context.Context, ref string) (*model.Pipeline, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, contract.Invalid("pipeline reference is empty")
	}
	if seq, err := strconv.Atoi(ref); err == nil {
		p, err := s.store.GetPipelineBySeq(ctx, seq)
		return p, contract.MapNotFound(err, "pipeline")
	}
	if strings.HasPrefix(ref, "pl_") {
		p, err := s.store.GetPipeline(ctx, ref)
		return p, contract.MapNotFound(err, "pipeline")
	}
	p, err := s.store.GetPipelineByName(ctx, ref)
	return p, contract.MapNotFound(err, "pipeline")
}

// Compile decodes and compiles a stored pipeline's spec.
func (s *PipelineService) Compile(p *model.Pipeline) pipeline.CompileResult {
	spec, err := pipeline.DecodeSpecJSON(p.Spec)
	if err != nil {
		return pipeline.CompileResult{Diagnostics: []pipeline.Diagnostic{{
			Severity: "error", Code: "spec", Message: "stored spec is not decodable: " + err.Error(),
		}}}
	}
	return pipeline.Compile(spec)
}

// normalize validates the request, fills envelope fields into the spec, and
// returns both the typed spec and its canonical JSON.
func (s *PipelineService) normalize(ctx context.Context, req PipelineRequest) (pipeline.Spec, json.RawMessage, error) {
	if len(req.Spec) == 0 || string(bytesTrimSpace(req.Spec)) == "null" {
		return pipeline.Spec{}, nil, contract.Invalid("spec is required")
	}
	spec, err := pipeline.DecodeSpecJSON(req.Spec)
	if err != nil {
		return pipeline.Spec{}, nil, contract.Invalid("spec: " + err.Error())
	}
	if v := strings.TrimSpace(req.Name); v != "" {
		spec.Name = v
	}
	if v := strings.TrimSpace(req.Title); v != "" {
		spec.Title = v
	}
	if v := strings.TrimSpace(req.Description); v != "" {
		spec.Description = v
	}
	if spec.SchemaVersion == 0 {
		spec.SchemaVersion = pipeline.SpecVersion
	}
	if spec.Name == "" {
		return pipeline.Spec{}, nil, contract.Invalid("pipeline name is required (spec.name or name)")
	}
	// Reserved names: never shadow a built-in pipeline or a discovery strategy.
	if _, ok := pipeline.TemplateByName(spec.Name); ok {
		return pipeline.Spec{}, nil, contract.Conflict(fmt.Sprintf("pipeline name %q is reserved (built-in)", spec.Name))
	}
	if discovery.IsStrategy(spec.Name) {
		return pipeline.Spec{}, nil, contract.Conflict(fmt.Sprintf("pipeline name %q is reserved (discovery strategy)", spec.Name))
	}
	// Scope validation.
	scope := specScope(req)
	if scope == model.PipelineScopeProject {
		if strings.TrimSpace(req.ProjectID) == "" {
			return pipeline.Spec{}, nil, contract.Invalid("project_id is required for a project-scoped pipeline")
		}
		if _, err := contract.ResolveProjectRef(ctx, s.projects, req.ProjectID); err != nil {
			return pipeline.Spec{}, nil, err
		}
	}
	// Compile: only a valid pipeline may be persisted.
	res := pipeline.Compile(spec)
	if !res.OK() {
		return pipeline.Spec{}, nil, contract.Invalid("pipeline does not compile: " + FirstDiagnostic(res))
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return pipeline.Spec{}, nil, err
	}
	return spec, raw, nil
}

// resolveProjectID maps the public addressing form (plain seq "1" or the full
// proj_<uuid>) onto the internal project id. Empty stays empty (global scope).
// Unknown refs fail the request instead of storing a dangling FK.
func (s *PipelineService) resolveProjectID(ctx context.Context, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" || s.projects == nil {
		return ref, nil
	}
	p, err := contract.ResolveProjectRef(ctx, s.projects, ref)
	if err != nil {
		return "", err
	}
	return p.ID, nil
}

func specScope(req PipelineRequest) string {
	if strings.EqualFold(strings.TrimSpace(req.Scope), model.PipelineScopeProject) || strings.TrimSpace(req.ProjectID) != "" {
		return model.PipelineScopeProject
	}
	return model.PipelineScopeGlobal
}

func FirstDiagnostic(res pipeline.CompileResult) string {
	for _, d := range res.Diagnostics {
		if d.Severity != "error" {
			continue
		}
		loc := d.Field
		if d.Stage != "" {
			loc = d.Stage + "." + d.Field
		}
		if loc != "" {
			return loc + ": " + d.Message
		}
		return d.Message
	}
	return "invalid pipeline"
}

func bytesTrimSpace(b []byte) []byte { return []byte(strings.TrimSpace(string(b))) }
