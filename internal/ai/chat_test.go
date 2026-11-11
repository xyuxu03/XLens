package ai_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/ai"
)

type scriptedCompleter struct {
	results []ai.CompletionResult
	calls   int
}

func (s *scriptedCompleter) Complete(context.Context, ai.CompletionRequest) (ai.CompletionResult, error) {
	i := s.calls
	s.calls++
	if i >= len(s.results) {
		i = len(s.results) - 1
	}
	return s.results[i], nil
}

type fakeChatExec struct {
	calls  []string
	result string
}

func (f *fakeChatExec) Execute(_ context.Context, _, name string, _ json.RawMessage) (string, error) {
	f.calls = append(f.calls, name)
	return f.result, nil
}

func TestChatRunsToolThenAnswers(t *testing.T) {
	model := &scriptedCompleter{results: []ai.CompletionResult{
		{Content: `{"tool":"recon_start","args":{"targets":["xfyun.cn"],"strategy":"full"}}`},
		{Content: `{"answer":"已启动 xfyun.cn 的 full 侦察"}`},
	}}
	exec := &fakeChatExec{result: `{"run_id":"scan_1","status":"running"}`}
	svc, _ := newJSTestService(t, model)
	svc.WithChatExecutor(exec)

	res, err := svc.Chat(context.Background(), ai.ChatRequest{ProjectID: "p1", Message: "扫一下 xfyun.cn"})
	require.NoError(t, err)
	require.Equal(t, "已启动 xfyun.cn 的 full 侦察", res.Answer)
	require.Len(t, res.ToolCalls, 1)
	require.Equal(t, "recon_start", res.ToolCalls[0].Name)
	require.Equal(t, []string{"recon_start"}, exec.calls)
	require.Equal(t, 2, res.Run.ModelCalls)
	require.Equal(t, ai.RunCompleted, res.Run.Status)
}

func TestChatAnswersWithoutTool(t *testing.T) {
	model := &scriptedCompleter{results: []ai.CompletionResult{{Content: `{"answer":"hello"}`}}}
	exec := &fakeChatExec{}
	svc, _ := newJSTestService(t, model)
	svc.WithChatExecutor(exec)

	res, err := svc.Chat(context.Background(), ai.ChatRequest{ProjectID: "p1", Message: "hi"})
	require.NoError(t, err)
	require.Equal(t, "hello", res.Answer)
	require.Empty(t, res.ToolCalls)
	require.Equal(t, 1, res.Run.ModelCalls)
	require.Empty(t, exec.calls)
}

func TestChatRejectsMalformedModelOutput(t *testing.T) {
	model := &scriptedCompleter{results: []ai.CompletionResult{{Content: `not json`}}}
	exec := &fakeChatExec{}
	svc, _ := newJSTestService(t, model)
	svc.WithChatExecutor(exec)

	_, err := svc.Chat(context.Background(), ai.ChatRequest{ProjectID: "p1", Message: "hi"})
	require.Error(t, err)
	require.ErrorIs(t, err, ai.ErrInvalidModel)
}

func TestChatDisabled(t *testing.T) {
	model := &scriptedCompleter{}
	exec := &fakeChatExec{}
	svc, _ := newJSTestService(t, model)
	svc.WithChatExecutor(exec)
	// Disable the model again.
	_, err := svc.UpdateConfig(context.Background(), ai.Config{
		Enabled: false, Provider: "openai", BaseURL: "http://127.0.0.1:11434/v1",
		Model: "test-model", APIKey: "k", TimeoutSeconds: 30, MaxOutputTokens: 1024,
	})
	require.NoError(t, err)

	_, err = svc.Chat(context.Background(), ai.ChatRequest{ProjectID: "p1", Message: "hi"})
	require.ErrorIs(t, err, ai.ErrDisabled)
	require.Zero(t, model.calls)
}
