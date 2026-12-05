package pagewatch

import (
	"context"
	"fmt"
)

// DefaultRetentionKeepPerWatch is how many newest observations per watch the
// scheduled retention always keeps regardless of age: a rarely-changing
// watch must not lose its baseline (and with it the ability to classify the
// next fetch as a change) just because time passed. The retention WINDOW
// itself is operator policy and rides the shared events.retention_days knob;
// this floor is a platform constant.
const DefaultRetentionKeepPerWatch = 10

// RetentionResult reports what one retention pass removed.
type RetentionResult struct {
	// ObservationsDeleted is the number of page_observation rows removed:
	// fetched before the cutoff, minus each watch's newest keepPerWatch rows
	// (always exempt from the time cap).
	ObservationsDeleted int64
	// BlobsDeleted is the number of content_blob rows removed: created
	// before the cutoff AND referenced by nothing — no watch last_hash, no
	// page-observation body_hash, no asset attrs body_hash, and no general
	// observation attrs body_hash (JS document history). Sensitive-scan
	// evidence referenced by a secret asset, and historical JS bodies
	// referenced by a persisted observation, are therefore never pruned.
	BlobsDeleted int64
}

// RunRetentionOnce runs one retention pass synchronously (the scheduled
// caller wraps it in the same once-at-boot + every-6h cadence as the event
// retention janitor; tests invoke it directly):
//
//  1. Observation history: delete rows fetched before the cutoff, except
//     each watch's newest keepPerWatch rows.
//  2. Content blobs: delete blobs created before the same cutoff that no
//     longer have any reference (watch last_hash, any page observation, any
//     asset attrs body_hash, or any general observation attrs body_hash) —
//     bodies are only ever removed unreferenced.
//
// retentionDays <= 0 disables retention entirely: a zero-result no-op that
// touches nothing (events.retention_days = 0 keeps everything).
func (s *Service) RunRetentionOnce(ctx context.Context, retentionDays, keepPerWatch int) (*RetentionResult, error) {
	if retentionDays <= 0 {
		return &RetentionResult{}, nil
	}
	if keepPerWatch < 0 {
		return nil, fmt.Errorf("keep per watch must be >= 0")
	}
	before := s.now().AddDate(0, 0, -retentionDays)
	obsDeleted, err := s.repo.PrunePageObservationsRetention(ctx, before, keepPerWatch)
	if err != nil {
		return nil, err
	}
	blobsDeleted, err := s.repo.PruneContentBlobsBefore(ctx, before)
	if err != nil {
		return nil, err
	}
	return &RetentionResult{ObservationsDeleted: obsDeleted, BlobsDeleted: blobsDeleted}, nil
}
