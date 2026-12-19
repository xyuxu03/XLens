package storage

import (
	"context"
	"database/sql"
)

// LatestScanEventSeq returns the highest committed scan_event seq for one
// scan (0 when the scan has no events yet). It lives in its own file so the
// SSE reconciler can read a scan's latest event cursor without touching the
// event repository's existing methods.
func (s *Store) LatestScanEventSeq(ctx context.Context, scanID string) (int64, error) {
	var seq sql.NullInt64
	if err := s.db.QueryRowContext(ctx,
		`SELECT max(seq) FROM scan_event WHERE scan_id = $1`, scanID).Scan(&seq); err != nil {
		return 0, err
	}
	if !seq.Valid {
		return 0, nil
	}
	return seq.Int64, nil
}
