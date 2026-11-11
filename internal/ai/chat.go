package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
)

// ChatKind marks a conversational AI run. The chat surface is an *intent
// router*: it turns a natural-language goal into a small number of correct
// platform tool calls, then summarizes. It is not a general-purpose chatbot.
const (
	ChatKind            = "chat"
	chatPromptVersion   = "chat-v1"
	maxChatTurns        = 6
	maxChatHistory      = 12
	maxChatResultLength = 8000
)

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	ProjectID string        `json:"project_id"`
	Message   string        `json:"message"`
	History   []ChatMessage `json:"history,omitempty"`
}

type ChatToolCall struct {
	Name   string          `json:"name"`
	Args   json.RawMessage `json:"args"`
	Result string          `json:"result"`
}

type ChatResponse struct {
	Answer    string         `json:"answer"`
	ToolCalls []ChatToolCall `json:"tool_calls"`
	Run       *Run           `json:"run"`
}

// ChatExecutor runs a named platform tool and returns a compact JSON result.
// It is implemented by the service layer so the ai package never imports the
// scanner or storage.
type ChatExecutor interface {
	Execute(ctx context.Context, projectID, name string, args json.RawMessage) (string, error)
}

const chatPrompt = `你是 XLens 公网暴露面平台的操作助手。你只通过调用平台工具来完成信息收集与资产查询，不做漏洞利用，不编造事实。
当前项目已由服务端绑定。用户给出目标（域名/IP/URL）时，用 recon_start 启动一次侦察；查询已有资产用 search_assets / get_asset_overview；查询任务状态用 recon_status。
不确定是否该启动扫描时先向用户确认，不要凭猜测操作。

每次只输出一个 JSON 对象，不要 Markdown，二选一：
1) 调用工具：
{"tool": "<工具名>", "args": { ... }}
2) 最终回复用户：
{"answer": "中文简洁回答"}

可用工具与参数：
- recon_start(targets: string[], strategy: "full"|"web"|"subdomain"|"network"|"tls"|"vuln")  启动侦察；full=信息收集+漏洞扫描，vuln=仅漏洞扫描。返回 run_id。
- recon_status(run_id: string)  查询侦察进度与状态。
- search_assets(type: string, search: string, limit: number)  在当前项目内检索资产，type 可为 subdomain|ip|webapp|url|endpoint|service|certificate|secret|vulnerability。
- get_asset_overview()  获取当前项目的资产概览。

规则：每轮最多调用一个工具；拿到足够信息后就用 {"answer": ...} 收尾；不要说已经做了实际没有做的事。`

// WithChatExecutor installs the tool bridge used by the chat surface.
func (s *Service) WithChatExecutor(exec ChatExecutor) *Service {
	s.chatExec = exec
	return s
}

// Chat runs one bounded intent-routing conversation.
func (s *Service) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	if s.store == nil || s.factory == nil {
		return nil, fmt.Errorf("%w: ai service is not fully configured", ErrDisabled)
	}
	if s.chatExec == nil {
		return nil, fmt.Errorf("%w: chat executor not configured", ErrDisabled)
	}
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, ErrDisabled
	}
	if strings.TrimSpace(req.Message) == "" {
		return nil, fmt.Errorf("%w: message is required", ErrInvalidInput)
	}

	now := s.now().UTC()
	run := &Run{
		ID: "air_" + uuid.NewString(), ProjectID: req.ProjectID, Kind: ChatKind, Mode: ModeAnalyze,
		Status: RunRunning, Provider: cfg.Provider, Model: cfg.Model, PromptVersion: chatPromptVersion,
		CreatedAt: now, StartedAt: &now,
	}
	if err := s.store.CreateRun(ctx, run); err != nil {
		return nil, err
	}
	model, err := s.factory(cfg)
	if err != nil {
		return nil, s.failRun(run, err)
	}

	history := req.History
	if len(history) > maxChatHistory {
		history = history[len(history)-maxChatHistory:]
	}
	transcript := append([]ChatMessage{}, history...)
	transcript = append(transcript, ChatMessage{Role: "user", Content: req.Message})

	var calls []ChatToolCall
	answer := ""
	for turn := 0; turn < maxChatTurns; turn++ {
		input, err := json.Marshal(struct {
			Messages []ChatMessage `json:"messages"`
		}{Messages: transcript})
		if err != nil {
			return nil, s.failRun(run, err)
		}
		callCtx, cancel := context.WithTimeout(ctx, cfg.Timeout())
		result, err := model.Complete(callCtx, CompletionRequest{
			System: chatPrompt, Input: string(input), MaxOutputTokens: cfg.MaxOutputTokens,
		})
		cancel()
		run.ModelCalls++
		run.InputTokens += result.InputTokens
		run.OutputTokens += result.OutputTokens
		if err != nil {
			return nil, s.failRun(run, err)
		}

		toolName, args, final, perr := parseChatResponse(result.Content)
		if perr != nil {
			return nil, s.failRun(run, perr)
		}
		if final != "" {
			answer = final
			break
		}
		out, execErr := s.chatExec.Execute(ctx, req.ProjectID, toolName, args)
		if execErr != nil {
			out = "error: " + execErr.Error()
		}
		if len(out) > maxChatResultLength {
			out = out[:maxChatResultLength] + "…[truncated]"
		}
		calls = append(calls, ChatToolCall{Name: toolName, Args: args, Result: out})
		transcript = append(transcript,
			ChatMessage{Role: "assistant", Content: result.Content},
			ChatMessage{Role: "tool", Content: out})
	}

	finished := s.now().UTC()
	run.Status, run.FinishedAt = RunCompleted, &finished
	run.Summary = boundedSummary(answer)
	if err := s.store.UpdateRun(ctx, run); err != nil {
		return nil, err
	}
	return &ChatResponse{Answer: answer, ToolCalls: calls, Run: run}, nil
}

// parseChatResponse accepts exactly one of {"answer":...} or {"tool":...,"args":{...}}.
func parseChatResponse(content string) (tool string, args json.RawMessage, answer string, err error) {
	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	var out struct {
		Tool   string          `json:"tool"`
		Args   json.RawMessage `json:"args"`
		Answer string          `json:"answer"`
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(strings.TrimSpace(content))))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return "", nil, "", fmt.Errorf("%w: %w", ErrInvalidModel, err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return "", nil, "", fmt.Errorf("%w: trailing content after JSON object", ErrInvalidModel)
	}
	if strings.TrimSpace(out.Answer) != "" {
		return "", nil, out.Answer, nil
	}
	if strings.TrimSpace(out.Tool) == "" {
		return "", nil, "", fmt.Errorf("%w: neither tool nor answer present", ErrInvalidModel)
	}
	return out.Tool, out.Args, "", nil
}
