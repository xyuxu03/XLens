package alterx

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	alterxlib "github.com/projectdiscovery/alterx"
	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/levels"

	"github.com/xyuxu/xlens/internal/capability"
)

const defaultLimit = 500000

type Adapter struct {
	log *slog.Logger
}

var silenceOnce sync.Once

func New(log *slog.Logger) *Adapter {
	if log == nil {
		log = slog.Default()
	}
	silenceOnce.Do(func() {
		gologger.DefaultLogger.SetMaxLevel(levels.LevelError)
	})
	return &Adapter{log: log}
}

func (a *Adapter) Generate(ctx context.Context, q capability.GeneratorQuery, emit func(candidate string) error) error {
	if len(q.Samples) == 0 {
		return fmt.Errorf("alterx requires sample subdomains")
	}
	limit := q.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	opts := alterxlib.Options{
		Domains: q.Samples,
		Limit:   limit,
		Enrich:  true,
	}
	if len(q.Words) > 0 {
		opts.Payloads = map[string][]string{"word": q.Words}
	}
	mutator, err := alterxlib.New(&opts)
	if err != nil {
		return fmt.Errorf("create mutator: %w", err)
	}
	ch := mutator.Execute(ctx)
	n := 0
	for candidate := range ch {
		if n >= limit {
			break
		}
		if err := emit(candidate); err != nil {
			return err
		}
		n++
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}
