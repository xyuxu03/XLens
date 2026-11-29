import { authFetch } from './auth-fetch'
import { apiUrl } from './base-url'
import { ApiError } from './errors'
import { request } from './http'

export function fetchAIConfig() {
  return request<Api.AI.PublicConfig>({ url: '/ai/config' })
}

export function updateAIConfig(data: Api.AI.Config) {
  return request<Api.AI.PublicConfig>({
    url: '/ai/config',
    method: 'put',
    data,
  })
}

export function testAIConfig() {
  return request<Api.AI.TestResult>({
    url: '/ai/config/test',
    method: 'post',
  })
}

/**
 * Discover models from the currently entered base_url/key (an unsaved draft
 * is allowed).
 */
export function fetchAIModels(draft?: {
  base_url?: string
  api_key?: string
  clear_api_key?: boolean
  allow_private?: boolean
}) {
  return request<Api.AI.ModelList>({
    url: '/ai/models',
    method: 'post',
    data: draft ?? {},
  })
}

export function createAIChat(data: Api.AI.ChatRequest) {
  return request<Api.AI.ChatResponse>({
    url: '/ai/chat',
    method: 'post',
    data,
  })
}

export function createAIAnalysis(assetId: string) {
  return request<Api.AI.AnalyzeResult>({
    url: '/ai/runs',
    method: 'post',
    data: { asset_id: assetId },
  })
}

export function createAIAssist(assetId: string) {
  return request<Api.AI.AssistRunResult>({
    url: '/ai/assist/runs',
    method: 'post',
    data: { asset_id: assetId },
  })
}

export function analyzeAIJS(data: Api.AI.JSAnalyzeRequest) {
  return request<Api.AI.JSAnalyzeResult>({
    url: '/ai/js/analyze',
    method: 'post',
    data,
  })
}

/** Single-target AI API discovery (server fetches same-origin JS itself). */
export function createAITargetJS(data: Api.AI.JSTargetRequest) {
  return request<Api.AI.JSAnalyzeResult>({
    url: '/ai/js/target',
    method: 'post',
    data,
  })
}

export function fetchAIRuns(params?: Api.AI.ListParams) {
  return request<Api.AI.Run[]>({ url: '/ai/runs', params })
}

export function fetchAIRun(id: string) {
  return request<Api.AI.Run>({
    url: `/ai/runs/${encodeURIComponent(id)}`,
  })
}

export function fetchAIInsights(params?: Api.AI.ListParams) {
  return request<Api.AI.Insight[]>({ url: '/ai/insights', params })
}

export function fetchAIInsight(id: string) {
  return request<Api.AI.Insight>({
    url: `/ai/insights/${encodeURIComponent(id)}`,
  })
}

export function fetchAIActions(params?: Api.AI.ListParams) {
  return request<Api.AI.Action[]>({ url: '/ai/actions', params })
}

export function fetchAIAction(id: string) {
  return request<Api.AI.Action>({
    url: `/ai/actions/${encodeURIComponent(id)}`,
  })
}

export function approveAIAction(id: string) {
  return request<Api.AI.AssistRunResult>({
    url: `/ai/actions/${encodeURIComponent(id)}/approve`,
    method: 'post',
  })
}

export function rejectAIAction(id: string) {
  return request<Api.AI.AssistRunResult>({
    url: `/ai/actions/${encodeURIComponent(id)}/reject`,
    method: 'post',
  })
}

export function stopAIAction(id: string) {
  return request<Api.AI.Action>({
    url: `/ai/actions/${encodeURIComponent(id)}/stop`,
    method: 'post',
  })
}

export function cancelAIRun(id: string) {
  return request<Api.AI.Run>({
    url: `/ai/runs/${encodeURIComponent(id)}/cancel`,
    method: 'post',
  })
}

export function fetchAIEndpointCandidates(
  params?: Api.AI.ListParams & { promoted?: boolean }
) {
  return request<Api.AI.Page<Api.AI.EndpointCandidate>>({
    url: '/ai/endpoint-candidates',
    params,
  })
}

export interface ChatStreamOptions {
  /** Called once per SSE event: delta / tool / done / error. */
  onEvent: (event: Api.AI.ChatEvent) => void
  /** Abort the round; the backend cancels the model call with its context. */
  signal?: AbortSignal
}

/**
 * Streaming chat over `Accept: text/event-stream`. Uses native fetch because
 * the caller needs the raw ReadableStream. Returns the response carried by
 * the final `done` event; an `error` event (or a stream without `done`)
 * rejects.
 */
export async function streamAIChat(
  data: Api.AI.ChatRequest,
  options: ChatStreamOptions
): Promise<Api.AI.ChatResponse> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    Accept: 'text/event-stream',
  }

  const response = await authFetch(apiUrl('/ai/chat'), {
    method: 'POST',
    headers,
    body: JSON.stringify(data),
    signal: options.signal,
  })

  if (!response.ok || !response.body) {
    const text = await response.text().catch(() => '')
    throw new ApiError(
      response.status,
      text || `对话请求失败（HTTP ${response.status}）`
    )
  }

  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  let result: Api.AI.ChatResponse | null = null
  let streamError = ''

  const dispatch = (block: string) => {
    let eventName = ''
    const dataLines: string[] = []

    for (const line of block.split('\n')) {
      if (line.startsWith('event:')) {
        eventName = line.slice('event:'.length).trim()
      } else if (line.startsWith('data:')) {
        dataLines.push(line.slice('data:'.length).trimStart())
      }
    }

    if (!dataLines.length) return

    let event: Api.AI.ChatEvent
    try {
      event = JSON.parse(dataLines.join('\n')) as Api.AI.ChatEvent
    } catch {
      // Partial frame / heartbeat: wait for the next network chunk.
      return
    }

    if (!event.type && eventName) {
      event.type = eventName as Api.AI.ChatEventType
    }

    options.onEvent(event)

    if (event.type === 'done' && event.response) result = event.response
    if (event.type === 'error') streamError = event.error || '对话失败'
  }

  for (;;) {
    // Streaming reads must stay serial to preserve event order.
    const { value, done } = await reader.read()
    if (done) break

    buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, '\n')

    let separator = buffer.indexOf('\n\n')
    while (separator >= 0) {
      const block = buffer.slice(0, separator)
      buffer = buffer.slice(separator + 2)
      dispatch(block)
      separator = buffer.indexOf('\n\n')
    }
  }

  if (buffer.trim()) dispatch(buffer)
  if (streamError) throw new Error(streamError)
  if (!result) throw new Error('对话流意外结束，请重试')

  return result
}

export function fetchAIChatMessages(
  conversationId = 'default',
  projectId?: string
) {
  return request<Api.AI.ChatMessageList>({
    url: '/ai/chat/messages',
    params: { conversation_id: conversationId, project_id: projectId },
  })
}

/** Clearing the conversation is the only way to delete persisted messages. */
export function clearAIChatMessages(
  conversationId = 'default',
  projectId?: string
) {
  return request<Api.AI.ClearChatResult>({
    url: '/ai/chat/messages',
    method: 'delete',
    params: { conversation_id: conversationId, project_id: projectId },
  })
}
