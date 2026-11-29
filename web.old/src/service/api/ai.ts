import { getAuthorization, request, xlensBaseURL, authFetch } from '../request';

export function fetchAIConfig() {
  return request<Api.AI.PublicConfig>({ url: '/ai/config' });
}

export function updateAIConfig(data: Api.AI.Config) {
  return request<Api.AI.PublicConfig>({ url: '/ai/config', method: 'put', data });
}

export function testAIConfig() {
  return request<Api.AI.TestResult>({ url: '/ai/config/test', method: 'post' });
}

/** 一键获取模型：用表单当前填写的 base_url/key（可为未保存的草稿）探测端点的模型目录。 */
export function fetchAIModels(draft?: { base_url?: string; api_key?: string; clear_api_key?: boolean; allow_private?: boolean }) {
  return request<Api.AI.ModelList>({ url: '/ai/models', method: 'post', data: draft ?? {} });
}

export function createAIChat(data: Api.AI.ChatRequest) {
  return request<Api.AI.ChatResponse>({ url: '/ai/chat', method: 'post', data });
}

export function createAIAnalysis(assetId: string) {
  return request<Api.AI.AnalyzeResult>({ url: '/ai/runs', method: 'post', data: { asset_id: assetId } });
}

export function createAIAssist(assetId: string) {
  return request<Api.AI.AssistRunResult>({ url: '/ai/assist/runs', method: 'post', data: { asset_id: assetId } });
}

export function analyzeAIJS(data: Api.AI.JSAnalyzeRequest) {
  return request<Api.AI.JSAnalyzeResult>({ url: '/ai/js/analyze', method: 'post', data });
}

/**
 * 单目标 AI API 发现：服务端自动抓取目标同源 JS 并交给模型提取接口候选。
 * 传 url（任意 http(s) 地址，缺 scheme 自动补 https）或 asset_id 二选一。
 * 同步返回 Run；同 JS 内容命中洞察缓存时秒回。
 */
export function createAITargetJS(data: Api.AI.JSTargetRequest) {
  return request<Api.AI.JSAnalyzeResult>({ url: '/ai/js/target', method: 'post', data });
}

export function fetchAIRuns(params?: Api.AI.ListParams) {
  return request<Api.AI.Run[]>({ url: '/ai/runs', params });
}

export function fetchAIInsights(params?: Api.AI.ListParams) {
  return request<Api.AI.Insight[]>({ url: '/ai/insights', params });
}

export function fetchAIActions(params?: Api.AI.ListParams) {
  return request<Api.AI.Action[]>({ url: '/ai/actions', params });
}

export function approveAIAction(id: string) {
  return request<Api.AI.AssistRunResult>({ url: `/ai/actions/${encodeURIComponent(id)}/approve`, method: 'post' });
}

export function rejectAIAction(id: string) {
  return request<Api.AI.AssistRunResult>({ url: `/ai/actions/${encodeURIComponent(id)}/reject`, method: 'post' });
}

export function stopAIAction(id: string) {
  return request<Api.AI.Action>({ url: `/ai/actions/${encodeURIComponent(id)}/stop`, method: 'post' });
}

export function cancelAIRun(id: string) {
  return request<Api.AI.Run>({ url: `/ai/runs/${encodeURIComponent(id)}/cancel`, method: 'post' });
}

export function fetchAIEndpointCandidates(params?: Api.AI.ListParams & { promoted?: boolean }) {
  return request<Api.AI.Page<Api.AI.EndpointCandidate>>({ url: '/ai/endpoint-candidates', params });
}

export interface ChatStreamOptions {
  /** 每个 SSE 事件回调一次：delta（增量文本）/ tool（工具调用完成）/ done / error。 */
  onEvent: (event: Api.AI.ChatEvent) => void;
  /** 取消本轮：浏览器中断开连接，后端会随请求上下文取消模型调用。 */
  signal?: AbortSignal;
}

/**
 * 流式对话：以 `Accept: text/event-stream` 请求，逐事件回调。
 * 返回 done 事件里的完整响应；流以 error 事件结束时抛错。
 *
 * 这里刻意不用 axios 实例：需要读取原始 ReadableStream，而不是等整个响应体。
 */
export async function streamAIChat(data: Api.AI.ChatRequest, options: ChatStreamOptions): Promise<Api.AI.ChatResponse> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    Accept: 'text/event-stream'
  };
  const authorization = getAuthorization();
  if (authorization) headers.Authorization = authorization;

  const resp = await authFetch(`${xlensBaseURL}/ai/chat`, {
    method: 'POST',
    headers,
    body: JSON.stringify(data),
    signal: options.signal
  });
  if (!resp.ok || !resp.body) {
    throw new Error((await resp.text().catch(() => '')) || `对话请求失败（HTTP ${resp.status}）`);
  }

  const reader = resp.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  let result: Api.AI.ChatResponse | null = null;
  let streamError = '';

  const dispatch = (block: string) => {
    let eventName = '';
    const dataLines: string[] = [];
    for (const line of block.split('\n')) {
      if (line.startsWith('event:')) eventName = line.slice('event:'.length).trim();
      else if (line.startsWith('data:')) dataLines.push(line.slice('data:'.length).trimStart());
    }
    if (!dataLines.length) return;

    let event: Api.AI.ChatEvent;
    try {
      event = JSON.parse(dataLines.join('\n')) as Api.AI.ChatEvent;
    } catch {
      return; // 半包/心跳行：忽略，等下一个事件
    }
    if (!event.type && eventName) event.type = eventName as Api.AI.ChatEventType;
    options.onEvent(event);
    if (event.type === 'done' && event.response) result = event.response;
    // error events are surfaced via onEvent (the caller's onError fires
    // there). Record streamError so the stream ends with a throw only when
    // no done event followed; the throw lets the outer catch distinguish
    // a failed stream from an aborted one. Do NOT double-report: the outer
    // catch suppresses AbortError and re-thrown streamError is the
    // non-abort signal for useChatStream's single onError call.
    if (event.type === 'error') streamError = event.error || '对话失败';
  };

  for (;;) {
    // eslint-disable-next-line no-await-in-loop -- 流式读取必须串行
    const { value, done } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, '\n');
    let sep = buffer.indexOf('\n\n');
    while (sep >= 0) {
      const block = buffer.slice(0, sep);
      buffer = buffer.slice(sep + 2);
      dispatch(block);
      sep = buffer.indexOf('\n\n');
    }
  }
  if (buffer.trim()) dispatch(buffer);

  if (streamError) throw new Error(streamError);
  if (!result) throw new Error('对话流意外结束，请重试');
  return result;
}
export function fetchAIChatMessages(conversationId = 'default', projectId?: string) {
  return request<Api.AI.ChatMessageList>({ url: '/ai/chat/messages', params: { conversation_id: conversationId, project_id: projectId } });
}

/** 清空对话：这是删除会话记录的唯一入口。 */
export function clearAIChatMessages(conversationId = 'default', projectId?: string) {
  return request<Api.AI.ClearChatResult>({ url: '/ai/chat/messages', method: 'delete', params: { conversation_id: conversationId, project_id: projectId } });
}
