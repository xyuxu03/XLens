package model

import (
	"context"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
)

// ChangeType is the monitor-diff classification for one asset.
type ChangeType string

const (
	ChangeNew        ChangeType = "new"
	ChangeUpdate     ChangeType = "update"
	ChangeRemoved    ChangeType = "removed"
	ChangeReappeared ChangeType = "reappeared"
)

// AssetChange is one monitor-diff row: what changed between two scans of the
// same schedule. Diff carries the field-level before/after for updates.
type AssetChange struct {
	ID         string         `json:"id"`
	ProjectID  string         `json:"project_id"`
	ScheduleID string         `json:"schedule_id"`
	ScanID     string         `json:"scan_id"`
	AssetType  asset.Type     `json:"asset_type"`
	AssetKey   string         `json:"asset_key"`
	ChangeType ChangeType     `json:"change_type"`
	Diff       map[string]any `json:"diff,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
	// Asset is the current snapshot (empty for removed changes, where the
	// caller gets the key and can look up history).
	Asset *asset.Asset `json:"asset,omitempty"`
}

// ChangeStore persists monitor diffs. Optional (like BatchStore).
type ChangeStore interface {
	// UpsertAssetChanges inserts changes idempotently (unique schedule/scan/
	// type/key/change) and returns the number of new rows.
	UpsertAssetChanges(ctx context.Context, changes []*AssetChange) (int, error)
	ListAssetChanges(ctx context.Context, scheduleID string, limit int) ([]*AssetChange, error)
}
