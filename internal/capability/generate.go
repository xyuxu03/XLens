package capability

import "context"

type GeneratorQuery struct {
	Samples []string
	Words   []string
	Limit   int
}

type SubdomainGenerator interface {
	Generate(ctx context.Context, q GeneratorQuery, emit func(candidate string) error) error
}
