package asset

import "time"

type Asset struct {
	ID           string
	ProjectID    string
	Type         Type
	Value        string
	Attrs        map[string]any
	Tags         []string
	Source       string
	SourceTaskID string
	FirstSeen    time.Time
	LastSeen     time.Time
}

type Project struct {
	ID           string
	Name         string
	ScopeDomains []string
	ScopeCIDRs   []string
	Config       map[string]any
	CreatedAt    time.Time
}

type Ref struct {
	Type  Type
	Value string
}

type Edge struct {
	ID        string
	ProjectID string
	SrcID     string
	DstID     string
	Relation  Relation
	Attrs     map[string]any
	FirstSeen time.Time
	LastSeen  time.Time
}
