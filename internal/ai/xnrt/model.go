// Package xnrt is the only XNormal-specific adapter used by XLens AI. It
// implements the ai.Completer/Streamer and ai.AssistAgentFactory contracts on
// top of github.com/xyuxu03/xnorma, replacing the previous Eino adapter.
// Nothing else in XLens knows XNormal exists.
package xnrt

import (
	"context"
	"fmt"
	"io"
	"iter"
	"strings"

	xnllm "github.com/xyuxu03/xnorma/llm"

	"github.com/xyuxu/xlens/internal/ai"
)

// newProvider builds the XNormal llm provider for one model config. Shared
// by NewOpenAI (Completer surface) and NewAssistAgent (harness surface).
func newProvider(cfg ai.Config) (xnllm.Provider, error) {
	return xnllm.NewProvider(xnllm.Config{
		Format:     xnllm.FormatOpenAI,
		BaseURL:    cfg.BaseURL,
		APIKey:     cfg.APIKey,
		Model:      cfg.Model,
		HTTPClient: ai.NewModelHTTPClient(cfg.AllowPrivate, cfg.Timeout()),
	})
}

// NewOpenAI constructs an OpenAI-compatible completer over the XNormal llm
// provider without performing any network request. Network I/O happens only
// when Complete/Stream is called.
func NewOpenAI(cfg ai.Config) (ai.Completer, error) {
	provider, err := newProvider(cfg)
	if err != nil {
		return nil, fmt.Errorf("xnorma provider: %w", err)
	}
	return &xnCompleter{provider: provider}, nil
}

type xnCompleter struct {
	provider xnllm.Provider
}

func (c *xnCompleter) build(req ai.CompletionRequest) xnllm.CompletionRequest {
	out := xnllm.CompletionRequest{
		Messages:  []xnllm.Message{xnllm.UserText(req.Input)},
		MaxTokens: req.MaxOutputTokens,
	}
	if system := strings.TrimSpace(req.System); system != "" {
		out.System = []string{system}
	}
	return out
}

// Complete performs a single non-streaming model call.
func (c *xnCompleter) Complete(ctx context.Context, req ai.CompletionRequest) (ai.CompletionResult, error) {
	msg, _, usage, err := c.provider.Complete(ctx, c.build(req))
	if err != nil {
		return ai.CompletionResult{}, err
	}
	return ai.CompletionResult{
		Content:      messageText(msg),
		InputTokens:  usage.InputTokens,
		OutputTokens: usage.OutputTokens,
	}, nil
}

// Stream implements ai.Streamer: text deltas are forwarded as they are
// generated, with usage attached to the final chunk. iter.Pull2 converts the
// push-style Seq2 into a pull-style next() so the Recv contract holds.
func (c *xnCompleter) Stream(ctx context.Context, req ai.CompletionRequest) (ai.CompletionStream, error) {
	next, stop := iter.Pull2(c.provider.Stream(ctx, c.build(req)))
	return &xnStream{next: next, stop: stop}, nil
}

type xnStream struct {
	next    func() (xnllm.StreamEvent, error, bool)
	stop    func()
	started bool
}

func (s *xnStream) Recv() (ai.CompletionResult, error) {
	for {
		ev, err, ok := s.next()
		if !ok {
			s.stop()
			if err == nil {
				err = io.EOF
			}
			return ai.CompletionResult{}, err
		}
		if err != nil {
			s.stop()
			return ai.CompletionResult{}, err
		}
		switch ev.Type {
		case xnllm.SETextDelta:
			s.started = true
			return ai.CompletionResult{Content: ev.Text}, nil
		case xnllm.SEMessageDelta, xnllm.SEMessageStop:
			// Usage-carrying tail events: surface them once the stream has
			// produced at least one text delta, otherwise keep draining.
			if s.started {
				s.stop()
				return ai.CompletionResult{
					InputTokens:  ev.Usage.InputTokens,
					OutputTokens: ev.Usage.OutputTokens,
				}, nil
			}
		}
	}
}

func (s *xnStream) Close() { s.stop() }

// messageText flattens a message's text content blocks into one string.
func messageText(msg xnllm.Message) string {
	var b strings.Builder
	for _, block := range msg.Content {
		if block.Type == xnllm.BlockText && block.Text != "" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(block.Text)
		}
	}
	return b.String()
}

var (
	_ ai.Completer = (*xnCompleter)(nil)
	_ ai.Streamer  = (*xnCompleter)(nil)
)
