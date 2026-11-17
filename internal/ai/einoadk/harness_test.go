package einoadk_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/filesystem"
	"github.com/cloudwego/eino/adk/middlewares/reduction"
	"github.com/cloudwego/eino/adk/middlewares/summarization"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/ai/einoadk"
)

type scriptedModel struct {
	mu        sync.Mutex
	responses []*schema.Message
	inputs    [][]*schema.Message
}

func (m *scriptedModel) Generate(_ context.Context, input []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	return m.next(input), nil
}

func (m *scriptedModel) Stream(_ context.Context, input []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return schema.StreamReaderFromArray([]*schema.Message{m.next(input)}), nil
}

func (m *scriptedModel) next(input []*schema.Message) *schema.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inputs = append(m.inputs, append([]*schema.Message(nil), input...))
	if len(m.responses) == 0 {
		return schema.AssistantMessage("unexpected model call", nil)
	}
	out := m.responses[0]
	m.responses = m.responses[1:]
	return out
}

type memoryCheckpointStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (s *memoryCheckpointStore) Get(_ context.Context, id string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.data[id]
	return append([]byte(nil), v...), ok, nil
}

func (s *memoryCheckpointStore) Set(_ context.Context, id string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data == nil {
		s.data = map[string][]byte{}
	}
	s.data[id] = append([]byte(nil), value...)
	return nil
}

type memoryBackend struct {
	mu      sync.Mutex
	content map[string]string
}

func (b *memoryBackend) Write(_ context.Context, req *filesystem.WriteRequest) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.content == nil {
		b.content = map[string]string{}
	}
	b.content[req.FilePath] = req.Content
	return nil
}

func TestAgentToolLoopReducesLargeEvidence(t *testing.T) {
	ctx := context.Background()
	largeEvidence := "HEADER: evidence\n" + strings.Repeat("A", 4096)
	model := &scriptedModel{responses: []*schema.Message{
		schema.AssistantMessage("", []schema.ToolCall{{
			ID: "call-evidence-1", Type: "function",
			Function: schema.FunctionCall{Name: "get_evidence", Arguments: `{"id":"ev-1"}`},
		}}),
		schema.AssistantMessage("evidence reviewed", nil),
	}}
	type evidenceInput struct {
		ID string `json:"id"`
	}
	reconTool, err := utils.InferTool("get_evidence", "Read one evidence item by ID", func(_ context.Context, in evidenceInput) (string, error) {
		require.Equal(t, "ev-1", in.ID)
		return largeEvidence, nil
	})
	require.NoError(t, err)
	backend := &memoryBackend{}
	reduce, err := reduction.New(ctx, &reduction.Config{
		Backend: backend, ReadFileToolName: "get_evidence_slice",
		MaxLengthForTrunc: 128, SkipClear: true,
	})
	require.NoError(t, err)
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name: "xlens-recon-test", Instruction: "Read evidence and report.", Model: model,
		ToolsConfig: adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{
			Tools: []tool.BaseTool{reconTool}, ExecuteSequentially: true,
		}},
		Handlers: []adk.ChatModelAgentMiddleware{reduce}, MaxIterations: 4,
	})
	require.NoError(t, err)
	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agent})
	iter := runner.Query(ctx, "Inspect ev-1")
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		require.NoError(t, event.Err)
	}
	require.Len(t, model.inputs, 2)
	require.NotEmpty(t, backend.content)
	secondCall, err := json.Marshal(model.inputs[1])
	require.NoError(t, err)
	require.NotContains(t, string(secondCall), largeEvidence)
	require.Contains(t, string(secondCall), "HEADER: evidence")
}

func TestSummarizationPreservesGoalAndEvidenceReference(t *testing.T) {
	ctx := context.Background()
	summaryModel := &scriptedModel{responses: []*schema.Message{
		schema.AssistantMessage("调查继续；关键证据 ev-1；下一步分析响应。", nil),
	}}
	mw, err := summarization.New(ctx, &summarization.Config{
		Model: summaryModel, TranscriptFilePath: t.TempDir() + "/transcript.jsonl",
		Finalize: func(ctx context.Context, originals []*schema.Message, summary *schema.Message) ([]*schema.Message, error) {
			out, err := summarization.DefaultFinalize(ctx, originals, summary)
			if err != nil {
				return nil, err
			}
			for _, msg := range originals {
				if msg.Role == schema.User && strings.Contains(msg.Content, "authorized.example") {
					out = append(out, msg)
				}
			}
			return out, nil
		},
	})
	require.NoError(t, err)
	state := &adk.ChatModelAgentState{Messages: []*schema.Message{
		schema.SystemMessage("你是 XLens 暴露面分析助手。"),
		schema.UserMessage("分析 authorized.example 的未知服务。"),
		schema.AssistantMessage(strings.Repeat("旧工具输出", 100), nil),
		schema.UserMessage("保留目标并继续。"),
	}}
	summarizer, ok := mw.(interface {
		Summarize(context.Context, *adk.ChatModelAgentState) ([]*schema.Message, error)
	})
	require.True(t, ok)
	out, err := summarizer.Summarize(ctx, state)
	require.NoError(t, err)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	require.Contains(t, string(raw), "ev-1")
	require.Contains(t, string(raw), "authorized.example")
}

func TestCheckpointResumeAcrossRunners(t *testing.T) {
	ctx := context.Background()
	model := &scriptedModel{responses: []*schema.Message{
		schema.AssistantMessage("", []schema.ToolCall{{
			ID: "call-action-1", Type: "function",
			Function: schema.FunctionCall{Name: "propose_capability", Arguments: `{"capability":"crawl"}`},
		}}),
		schema.AssistantMessage("action completed", nil),
	}}
	type actionInput struct {
		Capability string `json:"capability"`
	}
	actionTool, err := utils.InferTool("propose_capability", "Propose one bounded recon action", func(ctx context.Context, in actionInput) (string, error) {
		wasInterrupted, _, _ := tool.GetInterruptState[any](ctx)
		if !wasInterrupted {
			return "", tool.StatefulInterrupt(ctx, "approval required", in.Capability)
		}
		isTarget, _, decision := tool.GetResumeContext[string](ctx)
		if !isTarget {
			return "", tool.StatefulInterrupt(ctx, "approval required", in.Capability)
		}
		return in.Capability + ":" + decision, nil
	})
	require.NoError(t, err)
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name: "xlens-approval-test", Model: model,
		ToolsConfig:   adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{Tools: []tool.BaseTool{actionTool}}},
		MaxIterations: 4,
	})
	require.NoError(t, err)
	checkpoints := &memoryCheckpointStore{}
	firstRunner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agent, CheckPointStore: checkpoints})
	iter := firstRunner.Query(ctx, "Crawl the authorized site", adk.WithCheckPointID("run-1"))
	var interruptID string
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		require.NoError(t, event.Err)
		if event.Action != nil && event.Action.Interrupted != nil && len(event.Action.Interrupted.InterruptContexts) > 0 {
			interruptID = event.Action.Interrupted.InterruptContexts[0].ID
		}
	}
	require.NotEmpty(t, interruptID)
	require.NotEmpty(t, checkpoints.data["run-1"])

	secondRunner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agent, CheckPointStore: checkpoints})
	resumed, err := secondRunner.ResumeWithParams(ctx, "run-1", &adk.ResumeParams{Targets: map[string]any{interruptID: "approved"}})
	require.NoError(t, err)
	var completed bool
	for {
		event, ok := resumed.Next()
		if !ok {
			break
		}
		require.NoError(t, event.Err)
		if event.Output != nil && event.Output.MessageOutput != nil && event.Output.MessageOutput.Message != nil && event.Output.MessageOutput.Message.Content == "action completed" {
			completed = true
		}
	}
	require.True(t, completed)
}

func TestOpenAICompatibleEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/chat/completions", r.URL.Path)
		require.Equal(t, "Bearer test-key", r.Header.Get("Authorization"))
		var req map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Equal(t, "test-model", req["model"])
		require.EqualValues(t, 128, req["max_completion_tokens"])
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-test", "object": "chat.completion", "created": time.Now().Unix(), "model": "test-model",
			"choices": []map[string]any{{
				"index": 0, "finish_reason": "stop",
				"message": map[string]any{"role": "assistant", "content": `{"summary":"ok"}`},
			}},
			"usage": map[string]any{"prompt_tokens": 3, "completion_tokens": 2, "total_tokens": 5},
		})
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	model, err := einoadk.NewOpenAI(ai.Config{
		Provider: "openai", APIKey: "test-key", BaseURL: srv.URL, Model: "test-model", MaxOutputTokens: 128, AllowPrivate: true,
	})
	require.NoError(t, err)
	out, err := model.Complete(ctx, ai.CompletionRequest{Input: "return a small JSON object", MaxOutputTokens: 128})
	require.NoError(t, err)
	require.JSONEq(t, `{"summary":"ok"}`, out.Content)
	require.Equal(t, 3, out.InputTokens)
	require.Equal(t, 2, out.OutputTokens)
}
