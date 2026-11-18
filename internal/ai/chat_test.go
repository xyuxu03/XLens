package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/ai"
)

type scriptedCompleter struct {
	results []ai.CompletionResult
	calls   int
	reqs    []ai.CompletionRequest
}

func (s *scriptedCompleter) Complete(_ context.Context, req ai.CompletionRequest) (ai.CompletionResult, error) {
	s.reqs = append(s.reqs, req)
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

	ctx := context.Background()
	res, err := svc.Chat(ctx, ai.ChatRequest{ProjectID: "p1", Message: "扫一下 xfyun.cn"})
	require.NoError(t, err)
	require.Contains(t, res.Answer, "等待人工审批")
	require.Len(t, res.ToolCalls, 1)
	require.Equal(t, "recon_start", res.ToolCalls[0].Name)
	require.Empty(t, exec.calls, "model output alone must not execute a write")
	require.Equal(t, 1, res.Run.ModelCalls)
	require.Equal(t, ai.RunWaitingApproval, res.Run.Status)
	require.NotNil(t, res.PendingAction)

	approved, err := svc.DecideAction(ctx, res.PendingAction.ID, true)
	require.NoError(t, err)
	require.Equal(t, []string{"recon_start"}, exec.calls)
	require.Equal(t, ai.RunCompleted, approved.Run.Status)
	require.Equal(t, ai.ActionDone, approved.Actions[0].Status)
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

// TestChatFallsBackToPlainTextAnswer pins the tolerance for models that ignore
// the JSON protocol: a natural-language reply is shown as the answer instead of
// failing the whole turn.
func TestChatFallsBackToPlainTextAnswer(t *testing.T) {
	model := &scriptedCompleter{results: []ai.CompletionResult{{Content: `  哼，自己去资产页看吧  `}}}
	exec := &fakeChatExec{}
	svc, _ := newJSTestService(t, model)
	svc.WithChatExecutor(exec)

	res, err := svc.Chat(context.Background(), ai.ChatRequest{ProjectID: "p1", Message: "hi"})
	require.NoError(t, err)
	require.Equal(t, "哼，自己去资产页看吧", res.Answer)
	require.Empty(t, res.ToolCalls)
	require.Empty(t, exec.calls)
	require.Equal(t, ai.RunCompleted, res.Run.Status)
}

func TestChatInjectsPersonaIntoSystemPrompt(t *testing.T) {
	model := &scriptedCompleter{results: []ai.CompletionResult{{Content: `{"answer":"浪里个浪～查好咯"}`}}}
	svc, _ := newJSTestService(t, model)
	svc.WithChatExecutor(&fakeChatExec{})
	_, err := svc.UpdateConfig(context.Background(), ai.Config{
		Enabled: true, Provider: "openai", BaseURL: "http://127.0.0.1:11434/v1",
		Model: "test-model", APIKey: "k", TimeoutSeconds: 30, MaxOutputTokens: 1024,
		Persona: "你叫鲸鱼娘，是一只生活在深海数据中心的鲸鱼娘，说话带波浪号～",
	})
	require.NoError(t, err)

	res, err := svc.Chat(context.Background(), ai.ChatRequest{ProjectID: "p1", Message: "你好"})
	require.NoError(t, err)
	require.Equal(t, "浪里个浪～查好咯", res.Answer)

	require.Len(t, model.reqs, 1)
	system := model.reqs[0].System
	require.Contains(t, system, "鲸鱼娘")
	require.Contains(t, system, "XLens 公网暴露面平台的操作助手")
	require.Contains(t, system, "recon_start")                                // 工具协议必须完整保留
	require.Contains(t, system, "纯粹的 {\"tool\":")                             // 角色边界约束必须存在
	require.NotContains(t, strings.Split(system, "【身份与职责】")[0], "{\"tool\":") // persona 段在协议之前

	require.Equal(t, "chat-v1+persona", res.Run.PromptVersion)
}

func TestChatWithoutPersonaKeepsDefaultPrompt(t *testing.T) {
	model := &scriptedCompleter{results: []ai.CompletionResult{{Content: `{"answer":"hello"}`}}}
	svc, _ := newJSTestService(t, model)
	svc.WithChatExecutor(&fakeChatExec{})

	res, err := svc.Chat(context.Background(), ai.ChatRequest{ProjectID: "p1", Message: "hi"})
	require.NoError(t, err)
	require.Len(t, model.reqs, 1)
	system := model.reqs[0].System
	require.Contains(t, system, "你是 XLens 公网暴露面平台的操作助手")
	require.NotContains(t, system, "【角色设定】")
	require.Equal(t, "chat-v1", res.Run.PromptVersion)
}

func TestUpdateConfigRejectsOversizedPersona(t *testing.T) {
	model := &scriptedCompleter{}
	svc, _ := newJSTestService(t, model)

	_, err := svc.UpdateConfig(context.Background(), ai.Config{
		Enabled: true, Provider: "openai", BaseURL: "http://127.0.0.1:11434/v1",
		Model: "test-model", APIKey: "k", TimeoutSeconds: 30, MaxOutputTokens: 1024,
		Persona: strings.Repeat("鲸", 5000),
	})
	require.ErrorIs(t, err, ai.ErrInvalidInput)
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

// TestChatPersistsTranscript covers the console contract: the transcript is
// stored server-side so a refresh restores it, and only an explicit clear
// removes it.
func TestChatPersistsTranscript(t *testing.T) {
	model := &scriptedCompleter{results: []ai.CompletionResult{
		{Content: `{"answer":"你好"}`},
	}}
	exec := &fakeChatExec{result: `{}`}
	svc, _, store, _ := newTestService(t, model)
	svc.WithChatExecutor(exec)
	ctx := context.Background()

	_, err := svc.Chat(ctx, ai.ChatRequest{ProjectID: "p1", Message: "你好"})
	require.NoError(t, err)

	msgs, err := svc.ChatHistoryForProject(ctx, "p1", "", 50)
	require.NoError(t, err)
	require.Len(t, msgs, 2)
	require.Equal(t, "user", msgs[0].Role)
	require.Equal(t, "你好", msgs[0].Content)
	require.Equal(t, "assistant", msgs[1].Role)
	require.Equal(t, "你好", msgs[1].Content)

	// The transcript survives a fresh service instance over the same store
	// (the console reloading the page).
	reloaded := ai.NewService(store, store, store, func(ai.Config) (ai.Completer, error) { return model, nil })
	again, err := reloaded.ChatHistoryForProject(ctx, "p1", ai.DefaultConversationID, 50)
	require.NoError(t, err)
	require.Len(t, again, 2)

	deleted, err := svc.ClearChatForProject(ctx, "p1", "")
	require.NoError(t, err)
	require.Equal(t, 2, deleted)

	empty, err := svc.ChatHistoryForProject(ctx, "p1", "", 50)
	require.NoError(t, err)
	require.Empty(t, empty)
}

// TestTestModelProbesWhenDisabled pins the console fix: a connectivity test must
// reach the endpoint even when the AI feature toggle is off, instead of
// returning 503 "ai is disabled".
func TestTestModelProbesWhenDisabled(t *testing.T) {
	model := &fakeCompleter{result: ai.CompletionResult{Content: `{"status":"ok"}`}}
	svc, _, _, _ := newTestService(t, model)
	ctx := context.Background()

	_, err := svc.UpdateConfig(ctx, ai.Config{
		Enabled: false, Provider: "openai", BaseURL: "http://127.0.0.1:11434/v1",
		Model: "test-model", APIKey: "secret", TimeoutSeconds: 5, MaxOutputTokens: 128,
	})
	require.NoError(t, err)

	result, err := svc.TestModel(ctx)
	require.NoError(t, err, "a disabled toggle must not fail the connectivity probe")
	require.Equal(t, 1, model.calls)
	require.Contains(t, result.Content, "ok")
}

// sliceStream is an ai.CompletionStream backed by a fixed chunk list.
type sliceStream struct {
	chunks []string
	pos    int
}

func (s *sliceStream) Recv() (ai.CompletionResult, error) {
	if s.pos >= len(s.chunks) {
		return ai.CompletionResult{}, io.EOF
	}
	chunk := ai.CompletionResult{Content: s.chunks[s.pos]}
	s.pos++
	return chunk, nil
}

func (s *sliceStream) Close() {}

// scriptedStreamer implements both Completer and Streamer so it can be used
// wherever the service takes a model.
type scriptedStreamer struct {
	calls  int
	chunks [][]string
}

func (s *scriptedStreamer) Complete(context.Context, ai.CompletionRequest) (ai.CompletionResult, error) {
	return ai.CompletionResult{}, errors.New("Complete must not be called when the completer can stream")
}

func (s *scriptedStreamer) Stream(context.Context, ai.CompletionRequest) (ai.CompletionStream, error) {
	i := min(s.calls, len(s.chunks)-1)
	s.calls++
	return &sliceStream{chunks: s.chunks[i]}, nil
}

func TestChatStreamEmitsDeltasAndToolCalls(t *testing.T) {
	model := &scriptedStreamer{chunks: [][]string{
		{`{"tool":`, `"search_assets","args":{"type":"subdomain"}}`},
		{`{"answer": "已`, `找到 xfyun.cn 的`, `资产"}`, "\n"},
	}}
	exec := &fakeChatExec{result: `{"total":1,"items":[]}`}
	svc, _ := newJSTestService(t, model)
	svc.WithChatExecutor(exec)

	var events []ai.ChatEvent
	res, err := svc.ChatStream(context.Background(), ai.ChatRequest{
		ProjectID: "p1", Message: "扫一下 xfyun.cn",
	}, func(evt ai.ChatEvent) { events = append(events, evt) })
	require.NoError(t, err)
	require.Equal(t, "已找到 xfyun.cn 的资产", res.Answer)
	require.Len(t, res.ToolCalls, 1)

	var (
		answer strings.Builder
		tools  []ai.ChatEvent
		deltas int
	)
	for _, evt := range events {
		switch evt.Type {
		case ai.ChatEventDelta:
			deltas++
			answer.WriteString(evt.Text)
		case ai.ChatEventTool:
			tools = append(tools, evt)
		}
	}
	require.Greater(t, deltas, 1, "answer must be streamed in more than one chunk")
	require.Equal(t, "已找到 xfyun.cn 的资产", answer.String())
	require.Len(t, tools, 1)
	require.Equal(t, "search_assets", tools[0].ToolCall.Name)
	require.JSONEq(t, `{"type":"subdomain"}`, string(tools[0].ToolCall.Args))
}
