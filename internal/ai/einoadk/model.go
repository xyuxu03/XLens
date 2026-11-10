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
		APIKey: cfg.APIKey, BaseURL: cfg.BaseURL, Model: cfg.Model, Timeout: cfg.Timeout(),
	}
	if _, err := openai.NewChatModel(context.Background(), &config); err != nil {
		return nil, err
	}
	return &openAIModel{config: config}, nil
}

func (m *openAIModel) Complete(ctx context.Context, req ai.CompletionRequest) (ai.CompletionResult, error) {
	config := m.config
	config.MaxCompletionTokens = &req.MaxOutputTokens
	model, err := openai.NewChatModel(ctx, &config)
	if err != nil {
		return ai.CompletionResult{}, err
	}
	messages := make([]*schema.Message, 0, 2)
	if strings.TrimSpace(req.System) != "" {
		messages = append(messages, schema.SystemMessage(req.System))
	}
	messages = append(messages, schema.UserMessage(req.Input))
	out, err := model.Generate(ctx, messages)
	if err != nil {
		return ai.CompletionResult{}, err
	}
	if out == nil {
		return ai.CompletionResult{}, fmt.Errorf("empty model response")
	}
	result := ai.CompletionResult{Content: out.Content}
	if out.ResponseMeta != nil && out.ResponseMeta.Usage != nil {
		result.InputTokens = out.ResponseMeta.Usage.PromptTokens
		result.OutputTokens = out.ResponseMeta.Usage.CompletionTokens
	}
	return result, nil
}
