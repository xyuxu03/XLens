import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { clearAIChatMessages, queryKeys } from '@/api'
import {
  AlertCircleIcon,
  BrainIcon,
  SendIcon,
  SquareIcon,
  Trash2Icon,
  WrenchIcon,
} from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { useAIChatMessages } from '../query'
import { useChatStream, type ChatItem } from '../use-chat-stream'

const SUGGESTIONS = [
  '对 example.com 发起一次 full 侦察',
  '当前项目有哪些 Web 资产？',
  '项目里发现了哪些漏洞？',
  '给我一个资产数量概览',
]

type ChatPanelProps = {
  enabled: boolean
  projectId?: string
  onGoSettings: () => void
  onPendingAction: () => void
}

/** DeepSeek 风格流式对话：历史持久化、工具调用可展开、可停止 */
export function ChatPanel({
  enabled,
  projectId,
  onGoSettings,
  onPendingAction,
}: ChatPanelProps) {
  const queryClient = useQueryClient()
  const historyQuery = useAIChatMessages()
  const { streaming, send, stop } = useChatStream()

  const [items, setItems] = useState<ChatItem[]>([])
  const [hydrated, setHydrated] = useState(false)
  const [input, setInput] = useState('')
  const [clearOpen, setClearOpen] = useState(false)
  const [clearing, setClearing] = useState(false)
  const listRef = useRef<HTMLDivElement>(null)

  // 服务端历史只水合一次；之后的增量由流式回调维护
  if (!hydrated && historyQuery.data) {
    setHydrated(true)
    setItems(
      historyQuery.data.items.map((item) => ({
        role: item.role,
        content: item.content,
        toolCalls: item.tool_calls,
        error: item.error,
      }))
    )
  }

  useEffect(() => {
    const element = listRef.current
    if (element) element.scrollTop = element.scrollHeight
  }, [items])

  function appendDelta(text: string) {
    setItems((prev) => {
      if (!prev.length) return prev
      const next = [...prev]
      const last = next[next.length - 1]!
      if (last.role !== 'assistant') return prev
      next[next.length - 1] = { ...last, content: last.content + text }
      return next
    })
  }

  function appendToolCall(call: Api.AI.ChatToolCall) {
    setItems((prev) => {
      if (!prev.length) return prev
      const next = [...prev]
      const last = next[next.length - 1]!
      if (last.role !== 'assistant') return prev
      next[next.length - 1] = {
        ...last,
        toolCalls: [...(last.toolCalls ?? []), call],
      }
      return next
    })
  }

  function finishAssistant(content: string, response?: Api.AI.ChatResponse) {
    setItems((prev) => {
      if (!prev.length) return prev
      const next = [...prev]
      const last = next[next.length - 1]!
      if (last.role !== 'assistant') return prev
      next[next.length - 1] = {
        ...last,
        content: content || '没有返回内容',
        toolCalls: response?.tool_calls ?? last.toolCalls,
        error: false,
      }
      return next
    })
    void queryClient.invalidateQueries({ queryKey: queryKeys.ai.all })
  }

  async function submit(text = input) {
    const message = text.trim()
    if (!message || streaming) return
    if (!enabled) {
      toast.warning('请先在「设置」中启用并保存模型配置')
      return
    }

    const history: Api.AI.ChatMessage[] = items
      .filter((item) => item.content.trim() && !item.error)
      .slice(-20)
      .map((item) => ({ role: item.role, content: item.content }))

    setItems((prev) => [
      ...prev,
      { role: 'user', content: message },
      { role: 'assistant', content: '', toolCalls: [] },
    ])
    setInput('')

    await send(
      { projectId, message, history },
      {
        onDelta: appendDelta,
        onToolCall: appendToolCall,
        onDone: (response) => {
          const waiting = response.run.status === 'waiting_approval'
          finishAssistant(
            response.answer ||
              (waiting ? '写操作已生成，等待人工审批；审批前不会执行。' : ''),
            response
          )
          if (waiting) {
            toast.warning('写操作已暂停，请到「审批」中人工处理')
            onPendingAction()
          }
        },
        onError: (error) => {
          setItems((prev) => {
            if (!prev.length) return prev
            const next = [...prev]
            const last = next[next.length - 1]!
            if (last.role !== 'assistant') return prev
            next[next.length - 1] = {
              ...last,
              content: `本轮对话失败：${error}`,
              error: true,
            }
            return next
          })
        },
      }
    )
  }

  async function clearChat() {
    setClearing(true)
    try {
      await clearAIChatMessages()
      setItems([])
      toast.success('对话已清空')
      await queryClient.invalidateQueries({ queryKey: queryKeys.ai.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '清空失败，请稍后重试'))
    } finally {
      setClearing(false)
      setClearOpen(false)
    }
  }

  function onKeyDown(event: React.KeyboardEvent<HTMLTextAreaElement>) {
    if (
      event.key !== 'Enter' ||
      event.shiftKey ||
      event.nativeEvent.isComposing
    )
      return
    event.preventDefault()
    void submit()
  }

  return (
    <div className='flex min-h-[calc(100vh-16rem)] flex-col'>
      <div className='flex items-center justify-end'>
        <Button
          type='button'
          variant='ghost'
          size='sm'
          onClick={() => setClearOpen(true)}
          disabled={!items.length || clearing}
        >
          <Trash2Icon />
          清空对话
        </Button>
      </div>

      <div
        ref={listRef}
        className='min-h-0 flex-1 overflow-y-auto rounded-xl border bg-muted/20 p-4'
      >
        {items.length ? (
          <div className='mx-auto flex max-w-3xl flex-col gap-6'>
            {items.map((item, index) =>
              item.role === 'user' ? (
                <div key={index} className='flex justify-end'>
                  <div className='max-w-[80%] rounded-2xl rounded-br-sm bg-primary px-3.5 py-2.5 text-sm leading-6 break-words whitespace-pre-wrap text-primary-foreground'>
                    {item.content}
                  </div>
                </div>
              ) : (
                <div key={index} className='flex gap-3'>
                  <span className='flex size-8 shrink-0 items-center justify-center rounded-full bg-primary/10'>
                    <BrainIcon className='size-4 text-primary' />
                  </span>
                  <div className='min-w-0 flex-1 pt-0.5'>
                    {item.error ? (
                      <div className='flex items-start gap-2 rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 text-sm text-destructive'>
                        <AlertCircleIcon className='mt-0.5 size-4 shrink-0' />
                        <span className='break-words whitespace-pre-wrap'>
                          {item.content}
                        </span>
                      </div>
                    ) : item.content ? (
                      <p className='text-sm leading-6 break-words whitespace-pre-wrap'>
                        {item.content}
                      </p>
                    ) : (
                      <span className='inline-flex items-center gap-2 text-sm text-muted-foreground'>
                        <span className='size-2 animate-pulse rounded-full bg-primary' />
                        正在生成…
                      </span>
                    )}

                    {item.toolCalls?.length ? (
                      <Collapsible className='mt-2'>
                        <CollapsibleTrigger className='flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground'>
                          <WrenchIcon className='size-3' />
                          工具调用 · {item.toolCalls.length}
                        </CollapsibleTrigger>
                        <CollapsibleContent className='mt-1.5 flex flex-col gap-1.5'>
                          {item.toolCalls.map((call, callIndex) => (
                            <div
                              key={callIndex}
                              className='rounded-md border bg-muted/40 px-2 py-1.5 font-mono text-xs'
                            >
                              <div className='font-medium'>{call.name}</div>
                              <div className='mt-1 break-all text-muted-foreground'>
                                参数：{JSON.stringify(call.args)}
                              </div>
                              <div className='mt-1 break-all text-muted-foreground'>
                                结果：{String(call.result).slice(0, 500)}
                              </div>
                            </div>
                          ))}
                        </CollapsibleContent>
                      </Collapsible>
                    ) : null}
                  </div>
                </div>
              )
            )}
          </div>
        ) : (
          <div className='mx-auto flex h-full max-w-xl flex-col items-center justify-center gap-5 py-12'>
            <span className='flex size-14 items-center justify-center rounded-2xl bg-primary/10'>
              <BrainIcon className='size-7 text-primary' />
            </span>
            <div className='text-center'>
              <p className='text-lg font-semibold'>你好，我是 XLens 操作助手</p>
              <p className='mt-1 text-sm text-muted-foreground'>
                可以帮你发起侦察、查询资产与任务进度，对话覆盖全部项目。
              </p>
            </div>

            {!enabled ? (
              <Alert className='max-w-lg'>
                <AlertCircleIcon />
                <AlertTitle>尚未启用 AI</AlertTitle>
                <AlertDescription className='flex flex-col items-start gap-2'>
                  <span>请先在「设置」中配置模型端点并启用。</span>
                  <Button type='button' size='sm' onClick={onGoSettings}>
                    去配置
                  </Button>
                </AlertDescription>
              </Alert>
            ) : null}

            <div className='grid w-full gap-2 sm:grid-cols-2'>
              {SUGGESTIONS.map((suggestion) => (
                <button
                  key={suggestion}
                  type='button'
                  onClick={() => void submit(suggestion)}
                  className='rounded-xl border px-3 py-2.5 text-left text-sm transition-colors hover:border-primary hover:text-primary'
                >
                  {suggestion}
                </button>
              ))}
            </div>
          </div>
        )}
      </div>

      <div className='mt-3 flex items-end gap-2 rounded-2xl border bg-background p-2 shadow-sm focus-within:border-primary/50'>
        <Textarea
          value={input}
          onChange={(event) => setInput(event.target.value)}
          onKeyDown={onKeyDown}
          rows={1}
          placeholder='输入消息，Enter 发送，Shift+Enter 换行'
          aria-label='消息输入框'
          className='max-h-40 min-h-9 flex-1 resize-none border-0 shadow-none focus-visible:ring-0'
          disabled={streaming}
        />
        {streaming ? (
          <Button
            type='button'
            variant='destructive'
            size='icon'
            className='size-9 shrink-0'
            aria-label='停止生成'
            onClick={stop}
          >
            <SquareIcon />
          </Button>
        ) : (
          <Button
            type='button'
            size='icon'
            className='size-9 shrink-0'
            aria-label='发送'
            onClick={() => void submit()}
            disabled={!input.trim() || !enabled}
          >
            <SendIcon />
          </Button>
        )}
      </div>

      <ConfirmDialog
        open={clearOpen}
        onOpenChange={setClearOpen}
        title='清空对话'
        desc='清空全部对话记录？该操作不可恢复。'
        confirmText='清空'
        destructive
        isLoading={clearing}
        handleConfirm={() => void clearChat()}
      />
    </div>
  )
}
