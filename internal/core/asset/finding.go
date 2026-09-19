package asset

type Finding struct {
	Type      Type
	Value     string
	Attrs     map[string]any
	Tags      []string
	Source    string
	Relations []FindingRelation
}

type FindingRelation struct {
	Relation Relation
	Target   Ref
	Attrs    map[string]any
	Reversed bool
}
