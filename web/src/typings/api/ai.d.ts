declare namespace Api {
  namespace AI {
    type RunStatus =
      | 'pending'
      | 'running'
      | 'waiting_approval'
      | 'waiting_action'
      | 'completed'
      | 'failed'
      | 'cancelled'
      | 'interrupted';

    interface Config {
      enabled: boolean;
      provider: 'openai';
      base_url: string;
      model: string;
      api_key?: string;
      clear_api_key?: boolean;
      timeout_seconds: number;
      max_output_tokens: number;
      /** 仅当明确使用受控本地模型时开启；默认阻断私网模型端点。 */
      allow_private?: boolean;
      /** 人物设定（角色卡），仅影响 AI 对话的语气与风格；留空使用默认助手 */
      persona?: string;
    }

    interface PublicConfig extends Omit<Config, 'api_key' | 'clear_api_key'> {
      api_key_set: boolean;
    }

    interface Run {
      id: string;
      project_id: string;
      scan_id?: string;
      asset_id?: string;
      kind: string;
      mode: 'analyze' | 'assist';
      status: RunStatus;
      action_round: number;
      summary?: string;
      provider: string;
      model: string;
      prompt_version: string;
      model_calls: number;
      input_tokens: number;
      output_tokens: number;
      cache_hit: boolean;
      token_usage_source?: 'provider' | 'estimated' | string;
      error?: string;
      created_at: string;
      started_at?: string;
      finished_at?: string;
    }

    interface TestResult {
      content: string;
      input_tokens: number;
      output_tokens: number;
    }

    interface Insight {
      id: string;
      run_id: string;
      project_id: string;
      asset_id?: string;
      kind: string;
      summary: string;
      labels?: string[];
      confidence: string;
      verification: string;
      evidence_refs?: string[];
      payload: Record<string, unknown>;
      provider: string;
      model: string;
      prompt_version: string;
      evidence_hash: string;
      created_at: string;
    }

    interface AnalyzeResult {
      run: Run;
      insight?: Insight;
    }

    type ActionStatus = 'proposed' | 'approved' | 'running' | 'done' | 'failed' | 'rejected' | 'cancelled';

    interface Action {
      id: string;
      run_id: string;
      project_id: string;
      round: number;
      capability: string;
      targets: string[];
      rate: string;
      reason: string;
      evidence_refs?: string[];
      status: ActionStatus;
      recon_run_id?: string;
      result_summary?: Record<string, unknown>;
      error?: string;
      dedupe_key: string;
      tool_name?: string;
      tool_args?: Record<string, unknown>;
      preview?: { project_id?: string; tool?: string; args?: Record<string, unknown> };
      user_id?: string;
      created_at: string;
      decided_at?: string;
      finished_at?: string;
    }

    interface AssistRunResult {
      run: Run;
      actions: Action[];
    }

    interface JSSource {
      url: string;
      content: string;
    }

    interface JSAnalyzeRequest {
      project_id: string;
      scan_id?: string;
      base_origin?: string;
      sources: JSSource[];
    }

    /** POST /ai/js/target：单目标 AI API 发现（服务端自动抓取同源 JS） */
    interface JSTargetRequest {
      project_id: string;
      url?: string;
      asset_id?: string;
    }

    interface JSEndpoint {
      method: string;
      url: string;
      params?: Array<{ name: string; in?: string; type?: string }>;
      auth_required?: boolean;
      confidence: string;
      evidence_refs?: string[];
      from?: string;
    }

    interface JSAnalyzeResult {
      run: Run;
      insight?: Insight;
      endpoints: JSEndpoint[];
      written: number;
    }

    interface EndpointCandidate {
      id: string;
      project_id: string;
      run_id?: string;
      scan_id?: string;
      method: string;
      url: string;
      params?: Array<{ name: string; in?: string; type?: string }>;
      auth_required: boolean;
      confidence: string;
      source: string;
      from_url?: string;
      evidence_refs?: string[];
      model?: string;
      prompt_version?: string;
      promoted_endpoint_id?: string;
      created_at: string;
      updated_at: string;
    }

    interface Page<T> {
      items: T[];
      total: number;
      offset: number;
      limit: number;
      has_more: boolean;
    }

    interface ListParams {
      project_id?: string;
      asset_id?: string;
      run_id?: string;
      status?: string;
      limit?: number;
      offset?: number;
    }

    interface ChatMessage {
      role: string;
      content: string;
    }

    interface ChatRequest {
      /** 省略即全局会话，工具可查看全部项目。 */
      project_id?: string;
      /** 省略即默认会话（当前只支持单一会话）。 */
      conversation_id?: string;
      message: string;
      history?: ChatMessage[];
    }

    interface ChatToolCall {
      name: string;
      args: Record<string, unknown>;
      result: string;
    }

    /** 已持久化的对话消息（刷新后可恢复）。 */
    interface StoredChatMessage {
      id: string;
      conversation_id: string;
      role: 'user' | 'assistant';
      content: string;
      tool_calls?: ChatToolCall[];
      error?: boolean;
      created_at: string;
    }

    interface ChatMessageList {
      items: StoredChatMessage[];
    }

    interface ClearChatResult {
      deleted: number;
    }

    interface ChatResponse {
      answer: string;
      tool_calls: ChatToolCall[];
      run: Run;
      pending_action?: Action;
    }

    /** 流式对话事件：delta 增量文本 / tool 工具调用完成 / done 结束 / error 失败。 */
    type ChatEventType = 'delta' | 'tool' | 'done' | 'error';

    interface ChatEvent {
      type: ChatEventType;
      /** delta：本次新增的答案文本 */
      text?: string;
      /** tool：刚执行完的工具调用 */
      tool_call?: ChatToolCall;
      /** done：完整响应 */
      response?: ChatResponse;
      /** error：失败原因 */
      error?: string;
    }

    /** 「一键获取模型」返回的端点模型条目；仅 id 必有，其余字段视端点披露情况。 */
    interface DiscoveredModel {
      id: string;
      name?: string;
      context_window?: number;
      max_tokens?: number;
    }

    interface ModelList {
      models: DiscoveredModel[];
    }
  }
}
