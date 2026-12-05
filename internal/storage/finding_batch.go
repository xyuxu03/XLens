// Transactional finding-batch writing: one flushed emit window (up to a few
// hundred findings) is persisted in ONE PostgreSQL transaction instead of
// one transaction per finding. The per-row upserts are exactly the
// single-finding statements (upsertAssetTx and friends) — the batch only
// changes the transaction boundary, never the merge semantics.
package storage

import (
	"context"
	"database/sql"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// WriteFindingBatch persists one consolidated finding batch in a single
// PostgreSQL transaction:
//
//  1. content blobs first — a finding that promises evidence must never be
//     visible as an asset while its body row is missing (assets reference
//     blobs by body_hash; both land atomically);
//  2. assets (including relation targets), then edges;
//  3. canonical endpoint upserts;
//  4. observation upserts (idempotency key scan/stage/subject/state);
//  5. scan events, appended in the given order — the BIGSERIAL seq keeps
//     them globally monotonic, and the notification cursor sees the whole
//     group atomically.
//
// Any error aborts and rolls back the ENTIRE batch: no half-flushed state
// exists, so a requeued attempt re-emits the same findings and converges to
// the same end state without duplicated side effects.
//
// The inputs are the merger's PreparedBatch components. In-batch duplicates
// of the same asset key are already merged by the merger; existing rows are
// merged with the same read-merge-write semantics as the single path.
func (s *Store) WriteFindingBatch(
	ctx context.Context,
	blobs []asset.FindingContent,
	assets []*asset.Asset,
	edges []*asset.Edge,
	endpoints []*model.Endpoint,
	observations []*model.Observation,
	events []*model.ScanEvent,
) error {
	if len(blobs) == 0 && len(assets) == 0 && len(edges) == 0 &&
		len(endpoints) == 0 && len(observations) == 0 && len(events) == 0 {
		return nil
	}
	if s == nil || s.db == nil {
		return sql.ErrConnDone
	}
	return withTx(ctx, s.db, func(tx *sql.Tx) error {
		// 1. Evidence before the assets that reference it. Idempotent by
		// content hash: an existing blob is kept untouched.
		for i := range blobs {
			b := blobs[i]
			if err := putContentBlob(ctx, tx, b.Hash, b.ContentType, b.Body); err != nil {
				return err
			}
		}
		// 2. Subjects (primary assets and relation targets) before the
		// edges that connect them.
		for _, a := range assets {
			if err := upsertAssetTx(ctx, tx, a); err != nil {
				return err
			}
		}
		for _, e := range edges {
			if err := upsertEdgeTx(ctx, tx, e); err != nil {
				return err
			}
		}
		// 3. Endpoint upserts keep the store-side ON CONFLICT merge
		// (first/last seen, confidence, auth_required promotion rules).
		for _, e := range endpoints {
			if err := upsertEndpointTx(ctx, tx, e); err != nil {
				return err
			}
		}
		// 4. Observations: same idempotency key, same attr merge.
		for _, o := range observations {
			if err := recordObservationTx(ctx, tx, o); err != nil {
				return err
			}
		}
		// 5. Events last, in the caller's order (asset_discovered timeline
		// and notification feed both read seq-ordered).
		for _, ev := range events {
			var seq int64
			if err := appendEventTx(ctx, tx, ev, &seq); err != nil {
				return err
			}
		}
		return nil
	})
}
