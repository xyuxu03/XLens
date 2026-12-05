package exec

import (
	"context"
	"testing"

	"github.com/xyuxu/xlens/internal/capability"
)

type runtimeTestCrawler struct{}

func (runtimeTestCrawler) Crawl(context.Context, capability.CrawlQuery, func(capability.CrawlResult) error) error {
	return nil
}

func TestRuntimeCrawlHasDistinctCapabilityIdentity(t *testing.T) {
	standard := Crawl(runtimeTestCrawler{}, capability.CrawlQuery{})
	runtime := RuntimeCrawl(runtimeTestCrawler{}, capability.CrawlQuery{})
	if standard.capability != "crawl" {
		t.Fatalf("standard capability = %q, want crawl", standard.capability)
	}
	if runtime.capability != "runtime_crawl" {
		t.Fatalf("runtime capability = %q, want runtime_crawl", runtime.capability)
	}
}
