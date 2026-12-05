package merger

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// benchFindings builds a realistic discovery mix: mostly-new subdomains with
// one relation each, plus a repeated hot subject that merges in-batch.
func benchFindings(n int) []asset.Finding {
	out := make([]asset.Finding, 0, n)
	for i := 0; i < n; i++ {
		value := fmt.Sprintf("host-%d.example.com", i)
		if i%32 == 0 {
			value = "hot.example.com" // in-batch duplicate subject
		}
		out = append(out, asset.Finding{
			Type:   asset.TypeSubdomain,
			Value:  value,
			Source: "subfinder",
			Attrs:  map[string]any{"title": fmt.Sprintf("t%d", i)},
			Relations: []asset.FindingRelation{
				{Relation: asset.RelResolvesTo, Target: asset.Ref{Type: asset.TypeIP, Value: "203.0.113." + fmt.Sprint(7+i%200)}},
			},
		})
	}
	return out
}

func benchStore(b *testing.B) (*Merger, *storage.Store) {
	b.Helper()
	store := storagetest.Open(b)
	storagetest.SeedProject(b, store, "p1")
	storagetest.SeedScanWithStage(b, store, "p1", "s1", "st-s1")
	return New(store, baseCfg(nil, Strict), nil), store
}

// BenchmarkMergerSinglePath is the historical reference: one Process call =
// multiple independent transactions per finding.
func BenchmarkMergerSinglePath(b *testing.B) {
	m, _ := benchStore(b)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fs := benchFindings(200)
		for _, f := range fs {
			if _, err := m.Process(ctx, f); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.StopTimer()
}

// BenchmarkMergerBatchedPath is the emit-flush path: PrepareBatch once, ONE
// WriteFindingBatch transaction for the whole window.
func BenchmarkMergerBatchedPath(b *testing.B) {
	m, store := benchStore(b)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		prepped, err := m.PrepareBatch(benchFindings(200))
		if err != nil {
			b.Fatal(err)
		}
		events := make([]*model.ScanEvent, 0, 200)
		for range prepped.Ingested {
			events = append(events, &model.ScanEvent{ScanID: "s1", Type: "asset_discovered", CreatedAt: time.Now()})
		}
		if err := store.WriteFindingBatch(ctx, prepped.Blobs, prepped.Assets, prepped.Edges,
			prepped.Endpoints, prepped.Observations, events); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
}

// TestBatchBenchmarkShape keeps the benchmark input honest: 64 findings
// with every 32nd being a hot duplicate (i=0,32) plus one unique IP relation
// each consolidate to exactly: 62 unique subdomains + 1 hot subject + 64
// relation-target IPs = 127 asset upserts, 64 edges, 63 observations.
func TestBatchBenchmarkShape(t *testing.T) {
	m, _ := newMergerAndStore(t, nil, Strict)
	p, err := m.PrepareBatch(benchFindings(64))
	require.NoError(t, err)
	require.Len(t, p.Assets, 62+1+64, "unique subdomains + hot subject + one IP per relation")
	require.Len(t, p.Edges, 64, "one edge per finding→IP pair")
	require.Len(t, p.Observations, 62+1, "observations follow primary subjects only")
	require.Len(t, p.Ingested, 64)
	require.Empty(t, p.Blobs, "the benchmark input carries no content evidence")
}
