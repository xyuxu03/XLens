// Package capabilitytest provides in-memory test doubles for the capability
// contracts. The doubles live in their own package so the production
// capability surface stays free of test scaffolding; non-test code must
// never import it. The contract types are re-aliased here so tests can use
// the doubles and the typed results from one import.
package capabilitytest

import (
	"context"

	"github.com/xyuxu/xlens/internal/capability"
)

// Contract type aliases (Subdomain/Resolve/Probe/… inputs and results).
type (
	Subdomain         = capability.Subdomain
	SubdomainQuery    = capability.SubdomainQuery
	ResolveResult     = capability.ResolveResult
	ResolveQuery      = capability.ResolveQuery
	GeneratorQuery    = capability.GeneratorQuery
	PortResult        = capability.PortResult
	PortScanQuery     = capability.PortScanQuery
	ProbeResult       = capability.ProbeResult
	ProbeQuery        = capability.ProbeQuery
	FingerprintResult = capability.FingerprintResult
	FingerprintQuery  = capability.FingerprintQuery
	TLSResult         = capability.TLSResult
	TLSQuery          = capability.TLSQuery
	FuzzResult        = capability.FuzzResult
	FuzzQuery         = capability.FuzzQuery
)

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

type FakePortScanner struct {
	Results []PortResult
	Err     error
}

func (f *FakePortScanner) Scan(ctx context.Context, q PortScanQuery, emit func(PortResult) error) error {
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

type FakeHTTPProber struct {
	Results []ProbeResult
	Err     error
}

func (f *FakeHTTPProber) Probe(ctx context.Context, q ProbeQuery, emit func(ProbeResult) error) error {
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

type FakeServiceFingerprinter struct {
	Results []FingerprintResult
	Err     error
}

func (f *FakeServiceFingerprinter) Fingerprint(ctx context.Context, q FingerprintQuery, emit func(FingerprintResult) error) error {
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

type FakeTLSInspector struct {
	Results []TLSResult
	Err     error
}

func (f *FakeTLSInspector) Inspect(ctx context.Context, q TLSQuery, emit func(TLSResult) error) error {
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

// FakeFuzzer is a test double for WebFuzzer.
type FakeFuzzer struct {
	Results []FuzzResult
	Err     error
}

func (f *FakeFuzzer) Fuzz(ctx context.Context, q FuzzQuery, emit func(FuzzResult) error) error {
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
