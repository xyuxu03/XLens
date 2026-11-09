package audit

import "encoding/json"

// MCP tool-call outcomes recorded in Entry.Detail. Error text and tool output
// are deliberately excluded: they can contain credentials or target data.
const (
	OutcomeSuccess = "success"
	OutcomeError   = "error"
	OutcomeDenied  = "denied"
)

// ToolCallDetail is the bounded, structured Detail payload for an
// ActionMCPToolCall entry. ParamsSHA256 is a fixed-size correlation hash, not
// the argument body. ProjectID is the only argument value copied into audit.
type ToolCallDetail struct {
	Outcome      string `json:"outcome"`
	DurationMS   int64  `json:"duration_ms"`
	Transport    string `json:"transport,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	Reason       string `json:"reason,omitempty"`
	ParamsSHA256 string `json:"params_sha256,omitempty"`
	ProjectID    string `json:"project_id,omitempty"`
}

// String serializes the detail without request parameters, credentials,
// response content or error text.
func (d ToolCallDetail) String() string {
	encoded, _ := json.Marshal(d) // all fields have infallible JSON types
	return string(encoded)
}
