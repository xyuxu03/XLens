import { useCallback, useRef, useState } from 'react'
import { streamAIChat } from '@/api'

export type ChatItem = {
  role: 'user' | 'assistant'
  content: string
  toolCalls?: Api.AI.ChatToolCall[]
  error?: boolean
}

type SendHandlers = {
  onDelta: (text: string) => void
  onToolCall: (call: Api.AI.ChatToolCall) => void
  onDone: (response: Api.AI.ChatResponse) => void
  onError: (message: string) => void
}

type SendPayload = {
  projectId?: string
  message: string
  history: Api.AI.ChatMessage[]
}

/**
 * SSE 流式对话。增量文本与工具调用通过回调上屏；abort 会取消
 * 运行时对模型调用的取消（后端 context 取消）。
 */
export function useChatStream() {
  const [streaming, setStreaming] = useState(false)
  const controllerRef = useRef<AbortController | null>(null)

  const send = useCallback(
    async (payload: SendPayload, handlers: SendHandlers) => {
      const controller = new AbortController()
      controllerRef.current = controller
      setStreaming(true)
      try {
        return await streamAIChat(
          {
            project_id: payload.projectId,
            message: payload.message,
            history: payload.history,
          },
          {
            signal: controller.signal,
            onEvent: (event) => {
              if (event.type === 'delta' && event.text) {
                handlers.onDelta(event.text)
              } else if (event.type === 'tool' && event.tool_call) {
                handlers.onToolCall(event.tool_call)
              } else if (event.type === 'done' && event.response) {
                handlers.onDone(event.response)
              } else if (event.type === 'error') {
                handlers.onError(event.error || '对话失败')
              }
            },
          }
        )
      } catch (error) {
        if (!controller.signal.aborted) {
          handlers.onError(error instanceof Error ? error.message : '对话失败')
        }
        return null
      } finally {
        if (controllerRef.current === controller) {
          controllerRef.current = null
          setStreaming(false)
        }
      }
    },
    []
  )

  const stop = useCallback(() => {
    controllerRef.current?.abort()
    controllerRef.current = null
    setStreaming(false)
  }, [])

  return { streaming, send, stop }
}
