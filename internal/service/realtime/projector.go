package realtime

import (
	"encoding/json"
	"time"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// StreamVersion is the SSE protocol version carried in every payload ("v").
const StreamVersion = 1

type scanSnapshotData struct {
	V              int                `json:"v"`
	ScanID         string             `json:"scan_id"`
	Seq            int                `json:"seq,omitempty"`
	ProjectID      string             `json:"project_id,omitempty"`
	Status         model.ScanStatus   `json:"status"`
	Progress       model.ScanProgress `json:"progress"`
	AllowedActions []string           `json:"allowed_actions"`
	ObservedAt     string             `json:"observed_at"`
}

type changedData struct {
	V              int      `json:"v"`
	ScanID         string   `json:"scan_id"`
	Resources      []string `json:"resources"`
	LatestEventSeq string   `json:"latest_event_seq,omitempty"`
}

type terminalData struct {
	V              int              `json:"v"`
	ScanID         string           `json:"scan_id"`
	Status         model.ScanStatus `json:"status"`
	LatestEventSeq string           `json:"latest_event_seq,omitempty"`
}

type removedData struct {
	V      int    `json:"v"`
	ScanID string `json:"scan_id"`
}

type scopeChangedData struct {
	V          int      `json:"v"`
	Scope      string   `json:"scope"`
	ProjectID  string   `json:"project_id,omitempty"`
	Changes    []string `json:"changes"`
	ScanIDs    []string `json:"scan_ids,omitempty"`
	ProjectIDs []string `json:"project_ids,omitempty"`
}

type controlData struct {
	V          int    `json:"v"`
	Reason     string `json:"reason,omitempty"`
	Scope      string `json:"scope,omitempty"`
	ScanID     string `json:"scan_id,omitempty"`
	ProjectID  string `json:"project_id,omitempty"`
	RetryAfter int    `json:"retry_after_ms,omitempty"`
}

func encodeJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte(`{"v":1}`)
	}
	return b
}

// EncodeScanSnapshot builds the public, policy-free task snapshot payload.
// Policy snapshots, target lists, credentials and raw event payloads are never
// included; only the header/progress fields needed by the console are sent.
func EncodeScanSnapshot(sc *model.Scan, observedAt time.Time) ([]byte, error) {
	if sc == nil {
		return encodeJSON(scanSnapshotData{V: StreamVersion}), nil
	}
	if observedAt.IsZero() {
		observedAt = time.Now()
	}
	out := scanSnapshotData{
		V:              StreamVersion,
		ScanID:         sc.ID,
		Seq:            sc.Seq,
		ProjectID:      sc.ProjectID,
		Status:         sc.Status,
		Progress:       sc.Progress, // value copy: never mutate the shared stored model
		AllowedActions: model.AllowedScanActions(sc.Status, false),
		ObservedAt:     observedAt.UTC().Format(time.RFC3339Nano),
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func encodeChanged(scanID string, resources []string, latestSeq int64) []byte {
	res := append([]string(nil), resources...)
	seq := ""
	if latestSeq > 0 {
		seq = itoa64(latestSeq)
	}
	return encodeJSON(changedData{V: StreamVersion, ScanID: scanID, Resources: res, LatestEventSeq: seq})
}

func encodeTerminal(scanID string, status model.ScanStatus, latestSeq int64) []byte {
	seq := ""
	if latestSeq > 0 {
		seq = itoa64(latestSeq)
	}
	return encodeJSON(terminalData{V: StreamVersion, ScanID: scanID, Status: status, LatestEventSeq: seq})
}

func encodeRemoved(scanID string) []byte {
	return encodeJSON(removedData{V: StreamVersion, ScanID: scanID})
}

type scopeRemovedData struct {
	V         int    `json:"v"`
	Scope     string `json:"scope"`
	ProjectID string `json:"project_id,omitempty"`
	Removed   bool   `json:"removed"`
}

func encodeScopeRemoved(scope Scope) []byte {
	out := scopeRemovedData{V: StreamVersion, Scope: string(scope.Kind), Removed: true}
	if scope.Kind == ScopeKindProject {
		out.ProjectID = scope.ID
	}
	return encodeJSON(out)
}

func encodeScopeChanged(scope Scope, changes, scanIDs, projectIDs []string) []byte {
	out := scopeChangedData{
		V:          StreamVersion,
		Scope:      string(scope.Kind),
		Changes:    append([]string(nil), changes...),
		ScanIDs:    capStrings(scanIDs, maxIDList),
		ProjectIDs: capStrings(projectIDs, maxIDList),
	}
	if scope.Kind == ScopeKindProject {
		out.ProjectID = scope.ID
	}
	return encodeJSON(out)
}

func encodeReset(reason string) []byte {
	return encodeJSON(controlData{V: StreamVersion, Reason: reason})
}

func encodeDraining(reason string) []byte {
	return encodeJSON(controlData{V: StreamVersion, Reason: reason, RetryAfter: 1000})
}

func encodeAccessRevoked(scope Scope) []byte {
	out := controlData{V: StreamVersion, Reason: "access_revoked", Scope: string(scope.Kind)}
	switch scope.Kind {
	case ScopeKindScan:
		out.ScanID = scope.ID
	case ScopeKindProject:
		out.ProjectID = scope.ID
	}
	return encodeJSON(out)
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

const maxIDList = 50

func capStrings(in []string, max int) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
		if max > 0 && len(out) >= max {
			break
		}
	}
	return out
}
