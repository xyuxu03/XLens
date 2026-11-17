// Package einoadk contains the only Eino-specific adapter used by XLens AI.
package einoadk

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/schema"
	"github.com/xyuxu/xlens/internal/ai"
)

type openAIModel struct {
	config openai.ChatModelConfig
}

// NewOpenAI constructs an OpenAI-compatible completer without performing any
// network request. Network I/O happens only when Complete is called.
func NewOpenAI(cfg ai.Config) (ai.Completer, error) {
	config := openai.ChatModelConfig{
		APIKey: cfg.APIKey, BaseURL: cfg.BaseURL, Model: cfg.Model,
		HTTPClient: ai.NewModelHTTPClient(cfg.AllowPrivate, cfg.Timeout()),
	}
	if _, err := openai.NewChatModel(context.Background(), &config); err != nil {
		return nil, err
	}
	return &openAIModel{config: config}, nil
}

func (m *openAIModel) Complete(ctx context.Context, req ai.CompletionRequest) (ai.CompletionResult, error) {
	model, messages, err := m.build(ctx, req)
	if err != nil {
		return ai.CompletionResult{}, err
	}
	out, err := model.Generate(ctx, messages)
	if err != nil {
		return ai.CompletionResult{}, err
	}
	if out == nil {
		return ai.CompletionResult{}, fmt.Errorf("empty model response")
	}
	return toResult(out), nil
}

// Stream implements ai.Streamer: tokens are forwarded as they are generated,
// with usage attached to the final chunk.
func (m *openAIModel) Stream(ctx context.Context, req ai.CompletionRequest) (ai.CompletionStream, error) {
	model, messages, err := m.build(ctx, req)
	if err != nil {
		return nil, err
	}
	reader, err := model.Stream(ctx, messages)
	if err != nil {
		return nil, err
	}
	return &openAIStream{reader: reader}, nil
}

func (m *openAIModel) build(ctx context.Context, req ai.CompletionRequest) (*openai.ChatModel, []*schema.Message, error) {
	config := m.config
	config.MaxCompletionTokens = &req.MaxOutputTokens
	chatModel, err := openai.NewChatModel(ctx, &config)
	if err != nil {
		return nil, nil, err
	}
	messages := make([]*schema.Message, 0, 2)
	if strings.TrimSpace(req.System) != "" {
		messages = append(messages, schema.SystemMessage(req.System))
	}
	messages = append(messages, schema.UserMessage(req.Input))
	return chatModel, messages, nil
}

type openAIStream struct {
	reader *schema.StreamReader[*schema.Message]
}

func (s *openAIStream) Recv() (ai.CompletionResult, error) {
	chunk, err := s.reader.Recv()
	if err != nil {
		return ai.CompletionResult{}, err
	}
	if chunk == nil {
		return ai.CompletionResult{}, nil
	}
	return toResult(chunk), nil
}

func (s *openAIStream) Close() { s.reader.Close() }

func toResult(msg *schema.Message) ai.CompletionResult {
	result := ai.CompletionResult{Content: msg.Content}
	if msg.ResponseMeta != nil && msg.ResponseMeta.Usage != nil {
		result.InputTokens = msg.ResponseMeta.Usage.PromptTokens
		result.OutputTokens = msg.ResponseMeta.Usage.CompletionTokens
	}
	return result
}
