package asset

import "time"

type Asset struct {
	ID           string         `json:"id"`
	ProjectID    string         `json:"project_id"`
	Type         Type           `json:"type"`
	Value        string         `json:"value"`
	Attrs        map[string]any `json:"attrs,omitempty"`
	Tags         []string       `json:"tags,omitempty"`
	Source       string         `json:"source,omitempty"`
	SourceScanID string         `json:"source_scan_id,omitempty"`
	FirstSeen    time.Time      `json:"first_seen"`
	LastSeen     time.Time      `json:"last_seen"`
}

type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Group is the optional ARL-style parent group stored in Config["group"].
	Group string `json:"group,omitempty"`
	// Seq is the human-friendly display/addressing sequence (1, 2, …): the
	// UI shows it as the ID and public APIs/MCP accept it wherever the full
	// id is accepted (dual addressing); the UUID id remains the stable key.
	Seq          int      `json:"seq"`
	ScopeDomains []string `json:"scope_domains"`
	ScopeCIDRs   []string `json:"scope_cidrs"`
	// EgressPolicy constrains outbound traffic of scans in this project
	// (e.g. deny RFC1918/loopback/cloud-metadata). Nil means default safe set.
	EgressPolicy map[string]any `json:"egress_policy,omitempty"`
	Config       map[string]any `json:"config,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
}

type Ref struct {
	Type  Type
	Value string
}

type Edge struct {
	ID        string         `json:"id"`
	ProjectID string         `json:"project_id"`
	SrcID     string         `json:"src_id"`
	DstID     string         `json:"dst_id"`
	Relation  Relation       `json:"relation"`
	Attrs     map[string]any `json:"attrs,omitempty"`
	FirstSeen time.Time      `json:"first_seen"`
	LastSeen  time.Time      `json:"last_seen"`
}
