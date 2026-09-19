package capability

import "context"

type FakeSubdomainEnumerator struct {
	Results []Subdomain
	Err     error
}

func (f *FakeSubdomainEnumerator) Enumerate(ctx context.Context, q SubdomainQuery, emit func(Subdomain) error) error {
	if f.Err != nil {
		return f.Err
	}
	for _, r := range f.Results {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

type FakeResolver struct {
	Results  map[string]ResolveResult
	Err      error
	Wildcard bool
}

func (f *FakeResolver) Resolve(ctx context.Context, q ResolveQuery, emit func(ResolveResult) error) error {
	if f.Err != nil {
		return f.Err
	}
	for _, name := range q.Names {
		if err := ctx.Err(); err != nil {
			return err
		}
		r, ok := f.Results[name]
		if !ok {
			continue
		}
		r.Name = name
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

func (f *FakeResolver) IsWildcard(_ context.Context, _ string) (bool, error) {
	return f.Wildcard, nil
}

type FakeGenerator struct {
	Candidates []string
	Err        error
}

func (f *FakeGenerator) Generate(ctx context.Context, q GeneratorQuery, emit func(string) error) error {
	if f.Err != nil {
		return f.Err
	}
	n := 0
	for _, c := range f.Candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		if q.Limit > 0 && n >= q.Limit {
			return nil
		}
		if err := emit(c); err != nil {
			return err
		}
		n++
	}
	return nil
}
