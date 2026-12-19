package api

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/realtime"
)

// projectScanSnapshot builds the SSE snapshot payload. The snapshot is
// deliberately a header/progress projection: policy snapshots, targets,
// credentials and raw error details are never serialized, for any role.
func projectScanSnapshot(sc *model.Scan, observedAt time.Time, viewer bool) ([]byte, error) {
	_ = viewer
	return realtime.EncodeScanSnapshot(sc, observedAt)
}

// projectScanEvent returns a deep-copied, role-projected event suitable for
// SSE/log output. Neither role ever receives raw policy snapshots, credential
// values, auth headers or internal stack fields; viewers additionally get
// secret asset values masked consistently with the REST/dashboard reads.
func projectScanEvent(ev *model.ScanEvent, viewer bool) *model.ScanEvent {
	if ev == nil {
		return nil
	}
	out := &model.ScanEvent{
		Seq: ev.Seq, ScanID: ev.ScanID, Type: ev.Type, CreatedAt: ev.CreatedAt,
	}
	if ev.Payload != nil {
		copied := deepCopyJSON(ev.Payload)
		cleaned := stripForbiddenPayloadKeys(copied)
		if m, ok := redactJSONValue(cleaned, "").(map[string]any); ok {
			if viewer && ev.Type == "asset_discovered" && m["asset_type"] == string(asset.TypeSecret) {
				if value, ok := m["value"].(string); ok {
					m["value"] = asset.MaskSecretValue(value)
				}
				// The raw match context embeds the secret itself.
				delete(m, "context")
			}
			out.Payload = m
		}
	}
	return out
}

func projectScanEvents(events []*model.ScanEvent, viewer bool) []*model.ScanEvent {
	out := make([]*model.ScanEvent, 0, len(events))
	for _, ev := range events {
		out = append(out, projectScanEvent(ev, viewer))
	}
	return out
}

func deepCopyJSON(v any) any {
	// JSON round-trip guarantees a full deep copy for every nested shape an
	// event payload can contain (maps, slices, typed sub-slices, numbers).
	if raw, err := json.Marshal(v); err == nil {
		var out any
		if json.Unmarshal(raw, &out) == nil {
			return out
		}
	}
	switch value := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for k, item := range value {
			out[k] = deepCopyJSON(item)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = deepCopyJSON(item)
		}
		return out
	case []string:
		return append([]string(nil), value...)
	default:
		return value
	}
}

func stripForbiddenPayloadKeys(v any) any {
	switch value := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for k, item := range value {
			switch normalizeSecretKey(k) {
			case "policy", "policysnapshot", "rawpolicy", "rawpolicyjson",
				"stack", "stacktrace", "traceback":
				continue
			}
			out[k] = stripForbiddenPayloadKeys(item)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = stripForbiddenPayloadKeys(item)
		}
		return out
	default:
		return value
	}
}

// projectScopeChangedData is a defensive constructor for scope stream
// payloads: only scope identifiers, change categories and affected IDs are
// allowed, never scan details, policies or credentials.
func projectScopeChangedData(scope realtime.Scope, changes, scanIDs, projectIDs []string) []byte {
	safeChanges := make([]string, 0, len(changes))
	for _, c := range changes {
		if allowedScopeChange(c) {
			safeChanges = append(safeChanges, c)
		}
	}
	// The realtime package owns the canonical encoder; marshal the filtered
	// shape locally so callers cannot smuggle extra fields.
	payload := map[string]any{
		"v":       realtime.StreamVersion,
		"scope":   string(scope.Kind),
		"changes": safeChanges,
	}
	if scope.Kind == realtime.ScopeKindProject {
		payload["project_id"] = scope.ID
	}
	if len(scanIDs) > 0 {
		payload["scan_ids"] = scanIDs
	}
	if len(projectIDs) > 0 {
		payload["project_ids"] = projectIDs
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return []byte(`{"v":1,"changes":[]}`)
	}
	return b
}

func allowedScopeChange(change string) bool {
	switch change {
	case "snapshot", "created", "updated", "deleted", "counts",
		"project_created", "project_deleted":
		return true
	}
	return false
}

// sanitizeStreamReason keeps reset/reason strings bounded and free of
// control characters before they are echoed in control frames.
func sanitizeStreamReason(reason string) string {
	reason = strings.TrimSpace(reason)
	if len(reason) > 64 {
		reason = reason[:64]
	}
	if reason == "" {
		return "reset"
	}
	for _, r := range reason {
		if r < 0x20 || r == 0x7f {
			return "reset"
		}
	}
	return reason
}
