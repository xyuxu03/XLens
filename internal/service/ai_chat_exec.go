package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/core/asset"
)

// NewAIChatExecutor bridges the AI chat intent router to real platform tools.
// Only the small, explicit allowlist in chatPrompt is reachable; recon_start
// is the only mutating action and it stays inside the project's scope.
func NewAIChatExecutor(q *QueryService, sc *ScanService) ai.ChatExecutor {
	return &aiChatExecutor{queries: q, scans: sc}
}

type aiChatExecutor struct {
	queries *QueryService
	scans   *ScanService
}

func (e *aiChatExecutor) Execute(ctx context.Context, projectID, name string, args json.RawMessage) (string, error) {
	switch name {
	case "search_assets":
		return e.searchAssets(ctx, projectID, args)
	case "get_asset_overview":
		return e.assetOverview(ctx, projectID)
	case "recon_start":
		return e.reconStart(ctx, projectID, args)
	case "recon_status":
		return e.reconStatus(ctx, args)
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
}

func (e *aiChatExecutor) searchAssets(ctx context.Context, projectID string, raw json.RawMessage) (string, error) {
	var in struct {
		Type   string `json:"type"`
		Search string `json:"search"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", err
	}
	q := asset.AssetQuery{ProjectID: projectID, Search: strings.TrimSpace(in.Search)}
	if in.Type != "" {
		q.Types = []asset.Type{asset.Type(in.Type)}
	}
	items, err := e.queries.ListAssets(ctx, q)
	if err != nil {
		return "", err
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	type row struct {
		Type   string `json:"type"`
		Value  string `json:"value"`
		Source string `json:"source,omitempty"`
	}
	rows := make([]row, 0, limit)
	for i, a := range items {
		if i >= limit {
			break
		}
		rows = append(rows, row{Type: string(a.Type), Value: a.Value, Source: a.Source})
	}
	out, _ := json.Marshal(struct {
		Total int   `json:"total"`
		Items []row `json:"items"`
	}{Total: len(items), Items: rows})
	return string(out), nil
}

func (e *aiChatExecutor) assetOverview(ctx context.Context, projectID string) (string, error) {
	counts, err := e.queries.CountAssetsByType(ctx, projectID)
	if err != nil {
		return "", err
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	out, _ := json.Marshal(map[string]any{"project_id": projectID, "asset_counts": counts, "total": total})
	return string(out), nil
}

func (e *aiChatExecutor) reconStart(ctx context.Context, projectID string, raw json.RawMessage) (string, error) {
	var in struct {
		Targets  []string `json:"targets"`
		Strategy string   `json:"strategy"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", err
	}
	if len(in.Targets) == 0 {
		return "", fmt.Errorf("targets is required")
	}
	strategy := strings.ToLower(strings.TrimSpace(in.Strategy))
	if strategy == "" {
		strategy = "full"
	}
	res, err := e.scans.Create(ctx, CreateScanRequest{
		ProjectID: projectID, Name: "ai-chat", Targets: in.Targets, Strategy: strategy, Preset: "normal",
	})
	if err != nil {
		return "", err
	}
	if res == nil || res.Scan == nil {
		return "", fmt.Errorf("no scan created")
	}
	out, _ := json.Marshal(map[string]any{
		"run_id": res.Scan.ID, "strategy": strategy, "status": res.Scan.Status,
		"requires_confirmation": res.RequiresConfirmation,
	})
	return string(out), nil
}

func (e *aiChatExecutor) reconStatus(ctx context.Context, raw json.RawMessage) (string, error) {
	var in struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", err
	}
	detail, err := e.scans.Get(ctx, strings.TrimSpace(in.RunID))
	if err != nil {
		return "", err
	}
	if detail == nil || detail.Scan == nil {
		return "", fmt.Errorf("scan not found")
	}
	out, _ := json.Marshal(map[string]any{
		"run_id": detail.ID, "status": detail.Status, "progress": detail.ProgressMap(),
	})
	return string(out), nil
}
