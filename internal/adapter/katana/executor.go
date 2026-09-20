package katana

import (
	"context"
	"fmt"
	"strings"

	"github.com/xyuxu/xlens/internal/adapter/params"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/task"
)

const CapabilityName = "katana"

type Executor struct {
	crawler capability.WebCrawler
}

func NewExecutor(crawler capability.WebCrawler) *Executor {
	return &Executor{crawler: crawler}
}

func (e *Executor) Capability() string {
	return CapabilityName
}

type Params struct {
	URL   string `json:"url"`
	Depth int    `json:"depth,omitempty"`
}

func (e *Executor) Execute(ctx context.Context, job *task.Job, emit task.EmitFunc) error {
	p, err := params.Decode[Params](job.Params)
	if err != nil {
		return err
	}
	root := strings.TrimSpace(p.URL)
	if root == "" {
		return fmt.Errorf("%w: katana requires url", task.ErrBadRequest)
	}
	if _, err := asset.Normalize(asset.TypeURL, root); err != nil {
		return fmt.Errorf("%w: katana invalid url %q", task.ErrBadRequest, p.URL)
	}
	q := capability.CrawlQuery{
		Root:  root,
		Depth: p.Depth,
	}
	return e.crawler.Crawl(ctx, q, func(r capability.CrawlResult) error {
		return emitCrawlResult(ctx, emit, r)
	})
}

func emitCrawlResult(ctx context.Context, emit task.EmitFunc, r capability.CrawlResult) error {
	urlValue, err := asset.Normalize(asset.TypeURL, r.URL)
	if err != nil {
		return nil
	}
	method := strings.ToUpper(strings.TrimSpace(r.Method))
	if method == "" {
		method = "GET"
	}
	endpoint := asset.Finding{
		Type:   asset.TypeEndpoint,
		Value:  method + " " + urlValue,
		Source: CapabilityName,
		Attrs: map[string]any{
			"tag":         r.Tag,
			"crawl_src":   r.Source,
			"status_code": r.StatusCode,
		},
		Tags: []string{"crawl", "endpoint"},
		Relations: []asset.FindingRelation{
			{Relation: asset.RelBelongsTo, Target: asset.Ref{Type: asset.TypeURL, Value: urlValue}},
		},
	}
	if err := emit(ctx, endpoint); err != nil {
		return err
	}
	for _, tech := range r.Technologies {
		tv, err := asset.Normalize(asset.TypeTechnology, tech)
		if err != nil {
			continue
		}
		finding := asset.Finding{
			Type:   asset.TypeTechnology,
			Value:  tv,
			Source: CapabilityName,
			Attrs:  map[string]any{"detected_on": urlValue},
			Tags:   []string{"tech"},
			Relations: []asset.FindingRelation{
				{Relation: asset.RelUsesTech, Target: asset.Ref{Type: asset.TypeURL, Value: urlValue}, Reversed: true},
			},
		}
		if err := emit(ctx, finding); err != nil {
			return err
		}
	}
	return nil
}
