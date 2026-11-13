package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/target"
	"github.com/xyuxu/xlens/internal/service/scan"
)

// AIReconRunner adapts approved AI actions to the existing single-capability
// scan.ScanService path. It has no asset-store or reducer handle: only the scanner
// can turn execution results into verified graph facts.
type AIReconRunner struct {
	scans *scan.ScanService
}

func NewAIReconRunner(scans *scan.ScanService) *AIReconRunner {
	return &AIReconRunner{scans: scans}
}

func (r *AIReconRunner) request(action *ai.Action) (scan.CreateScanRequest, error) {
	if r == nil || r.scans == nil || action == nil {
		return scan.CreateScanRequest{}, fmt.Errorf("scan service is not configured")
	}
	pipeline := ""
	switch action.Capability {
	case "subdomain":
		pipeline = "subdomain_enum"
	case "resolve":
		pipeline = "dns"
	case "port":
		pipeline = "port_scan"
	case "web":
		pipeline = "http_probe"
	case "tls":
		pipeline = "tls_inspect"
	case "crawl":
		pipeline = "crawl"
	default:
		return scan.CreateScanRequest{}, fmt.Errorf("capability %q is not allowed", action.Capability)
	}
	preset := ""
	switch action.Rate {
	case "", "normal":
		preset = "normal"
	case "slow":
		preset = "stealth"
	default:
		return scan.CreateScanRequest{}, fmt.Errorf("rate %q is not allowed", action.Rate)
	}
	parsed, skipped := target.Parse(action.Targets)
	if len(skipped) > 0 || len(parsed) == 0 || len(parsed) > ai.MaxAssistTargets {
		return scan.CreateScanRequest{}, fmt.Errorf("action contains invalid or too many targets")
	}
	for _, item := range parsed {
		if item.Type.Expansive() {
			return scan.CreateScanRequest{}, fmt.Errorf("expansive target %s is forbidden for AI assist", item.Value)
		}
		if !aiTargetAllowed(action.Capability, item.Type) {
			return scan.CreateScanRequest{}, fmt.Errorf("target type %s is not valid for %s", item.Type, action.Capability)
		}
	}
	return scan.CreateScanRequest{
		ProjectID: action.ProjectID, Name: "AI assist: " + action.Capability,
		Targets: action.Targets, Pipeline: pipeline, Preset: preset,
		// No model-controlled Override, Strategy, AppendStage or Confirm.
		Confirm: false,
	}, nil
}

func aiTargetAllowed(capability string, typ model.TargetType) bool {
	switch capability {
	case "subdomain":
		return typ == model.TargetDomain
	case "resolve":
		return typ == model.TargetDomain || typ == model.TargetSubdomain
	case "port":
		return typ == model.TargetIP || typ == model.TargetDomain || typ == model.TargetSubdomain
	case "web", "tls", "crawl":
		return typ == model.TargetIP || typ == model.TargetDomain || typ == model.TargetSubdomain || typ == model.TargetURL
	default:
		return false
	}
}

func (r *AIReconRunner) Validate(ctx context.Context, action *ai.Action) error {
	req, err := r.request(action)
	if err != nil {
		return err
	}
	result, err := r.scans.Estimate(ctx, req)
	if err != nil {
		return err
	}
	if result != nil && result.RequiresConfirmation {
		return fmt.Errorf("action exceeds the fixed AI expansion budget")
	}
	return nil
}

func (r *AIReconRunner) Start(ctx context.Context, action *ai.Action) (string, error) {
	req, err := r.request(action)
	if err != nil {
		return "", err
	}
	if err := r.Validate(ctx, action); err != nil {
		return "", err
	}
	result, err := r.scans.Create(ctx, req)
	if err != nil {
		return "", err
	}
	if result == nil || result.Scan == nil || strings.TrimSpace(result.Scan.ID) == "" {
		return "", fmt.Errorf("scan service returned no scan")
	}
	return result.Scan.ID, nil
}

func (r *AIReconRunner) Wait(ctx context.Context, action *ai.Action) (*ai.ActionResult, error) {
	if action == nil || action.ReconRunID == "" {
		return nil, fmt.Errorf("action has no scan ID")
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		detail, err := r.scans.Get(ctx, action.ReconRunID)
		if err != nil {
			return nil, err
		}
		if detail.Status.Terminal() {
			results, err := r.scans.Results(ctx, action.ReconRunID, "", 50, 0, true)
			if err != nil {
				return nil, err
			}
			summary, err := r.scans.Summary(ctx, action.ReconRunID)
			if err != nil {
				return nil, err
			}
			out := &ai.ActionResult{
				ScanID: action.ReconRunID, Status: string(detail.Status), AssetTotal: results.Total,
				AssetCounts: summary.AssetCounts, Assets: make([]ai.ActionAsset, 0, len(results.Assets)),
			}
			for _, item := range results.Assets {
				out.Assets = append(out.Assets, ai.ActionAsset{ID: item.ID, Type: string(item.Type), Value: item.Value})
			}
			return out, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func (r *AIReconRunner) Cancel(ctx context.Context, scanID string) error {
	if strings.TrimSpace(scanID) == "" {
		return fmt.Errorf("scan ID is required")
	}
	return r.scans.Cancel(ctx, scanID)
}

var _ ai.ReconRunner = (*AIReconRunner)(nil)
