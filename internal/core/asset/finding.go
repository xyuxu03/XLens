package asset

// FindingContent is the optional raw-evidence payload attached to a finding
// (currently the sensitive scan's page body). It is a write-only, in-memory
// field: the merger persists it into the shared content_blob store keyed by
// its hash and strips it from the persisted asset/observation JSON — assets
// carry the body_hash attr only.
type FindingContent struct {
	// Hash is the lowercase SHA-256 hex digest of Body (asset.ContentHash).
	Hash string
	// ContentType is the fetch-time content type of the body.
	ContentType string
	// Body is the raw evidence bytes.
	Body []byte
}

// ContentHash returns the content address for an evidence body: the same
// lowercase SHA-256 hex digest the page-watch body store uses.
func ContentHash(body []byte) string { return HashBody(body) }

type Finding struct {
	Type      Type
	Value     string
	Attrs     map[string]any
	Tags      []string
	Source    string
	Relations []FindingRelation
	// Content optionally carries the raw evidence body. Nil for findings
	// without a body payload.
	Content *FindingContent
}

type FindingRelation struct {
	Relation Relation
	Target   Ref
	Attrs    map[string]any
	Reversed bool
}
