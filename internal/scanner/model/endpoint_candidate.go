package model

import "time"

// EndpointCandidate is an AI-inferred API endpoint. It is deliberately
// separate from Endpoint: AI output never becomes asset fact on its own. A
// candidate is promoted (PromotedEndpointID set) only when a deterministic
// rule parser reproduces the same project+method+URL.
type EndpointCandidate struct {
	ID                 string    `json:"id"`
	ProjectID          string    `json:"project_id"`
	RunID              string    `json:"run_id,omitempty"`
	ScanID             string    `json:"scan_id,omitempty"`
	Method             string    `json:"method"`
	URL                string    `json:"url"`
	Params             []Param   `json:"params,omitempty"`
	AuthRequired       bool      `json:"auth_required"`
	Confidence         string    `json:"confidence"`
	Source             string    `json:"source"`
	FromURL            string    `json:"from_url,omitempty"`
	EvidenceRefs       []string  `json:"evidence_refs,omitempty"`
	Model              string    `json:"model,omitempty"`
	PromptVersion      string    `json:"prompt_version,omitempty"`
	PromotedEndpointID string    `json:"promoted_endpoint_id,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// EndpointCandidateQuery filters the candidate list. Promoted is nil for
// "all"; true/false narrows to promoted/unpromoted rows.
type EndpointCandidateQuery struct {
	ProjectID string
	RunID     string
	Promoted  *bool
	Limit     int
	Offset    int
}
