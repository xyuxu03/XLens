import { useCallback, useEffect, useRef, useState } from 'react'
import type { Virtualizer } from '@tanstack/react-virtual'
import { ArrowDownIcon, CheckIcon, CopyIcon, TerminalIcon } from 'lucide-react'
import { toast } from 'sonner'
import { useAutoScroll } from '@/hooks/use-auto-scroll'
import { VIRTUAL_LIST_THRESHOLD } from '@/hooks/use-virtual-list'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { VirtualLog } from '@/components/virtual'
import { useScanEventLog } from '../../use-scan-events'

type ScanLogTabProps = {
  scanId: string
  active: boolean
  live?: boolean
  pollEnabled?: boolean
  refreshKey?: number
  /** false on older servers without /events/window. */
  eventWindow?: boolean
  /** wait for capability detection before choosing the events endpoint. */
  capabilitiesReady?: boolean
}

/** 日志行高估算值（动态行高由虚拟列表测量后修正） */
const LOG_ROW_ESTIMATE = 28

/** 执行日志：增量事件流，动态高度虚拟列表 + 自动滚动状态机 */
export function ScanLogTab(props: ScanLogTabProps) {
  // 以 scanId 为 key 重挂载，确保切换任务时自动滚动/展开等本地状态彻底重置
  return <ScanLogTabContent key={props.scanId} {...props} />
}

function ScanLogTabContent({
  scanId,
  active,
  live = false,
  pollEnabled = true,
  refreshKey = 0,
  eventWindow = true,
  capabilitiesReady = true,
}: ScanLogTabProps) {
  const {
    entries,
    reload,
    refresh,
    loadOlder,
    goLatest,
    isFetching,
    isLoadingOlder,
    hasOlder,
    hasNewer,
    loadedCount,
    error,
    latestSeq,
  } = useScanEventLog(scanId, active, {
    live,
    pollEnabled,
    eventWindow,
    ready: capabilitiesReady,
  })

  useEffect(() => {
    if (refreshKey > 0) void refresh()
  }, [refreshKey, refresh])
  const [autoScroll, setAutoScroll] = useState(true)
  const [copied, setCopied] = useState(false)

  const scrollRef = useRef<HTMLDivElement>(null)
  const virtualizerRef = useRef<Virtualizer<HTMLDivElement, Element> | null>(
    null
  )
  const countRef = useRef(entries.length)
  const prevFirstSeqRef = useRef<number | null>(null)

  useEffect(() => {
    countRef.current = entries.length
  }, [entries.length])

  // 虚拟列表滚底用 scrollToIndex，普通分支直接滚到 scrollHeight
  const scrollToEnd = useCallback((behavior: ScrollBehavior = 'auto') => {
    const virtualizer = virtualizerRef.current
    if (virtualizer && countRef.current > VIRTUAL_LIST_THRESHOLD) {
      virtualizer.scrollToIndex(countRef.current - 1, {
        align: 'end',
        behavior,
      })
      return
    }
    const element = scrollRef.current
    element?.scrollTo({ top: element.scrollHeight, behavior })
  }, [])

  const {
    resume,
    handleScroll,
    handleMouseEnter,
    handleMouseLeave,
    following,
    pausedByScroll,
    unread,
  } = useAutoScroll<HTMLDivElement>({
    contentVersion: latestSeq,
    enabled: autoScroll,
    scrollToEnd,
    scrollRef,
  })

  // 删除最早历史时按估算行高补偿滚动位置，尽量保持阅读位置
  useEffect(() => {
    const first = entries[0]?.seq ?? null
    const previous = prevFirstSeqRef.current
    prevFirstSeqRef.current = first
    if (previous == null || first == null) return
    if (first <= previous || following) return
    const removed = first - previous
    if (removed <= 0) return
    const element = scrollRef.current
    if (element) {
      element.scrollTop = Math.max(
        0,
        element.scrollTop - removed * LOG_ROW_ESTIMATE
      )
    }
  }, [entries, following])

  async function copyLog() {
    // 使用已缓存的格式化结果，避免重新 stringify 全部历史
    const text = entries
      .map(
        (entry) =>
          `${entry.timeText} ${entry.type}${
            entry.payloadText ? ` ${entry.payloadText}` : ''
          }`
      )
      .join('\n')
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      toast.success('日志已复制')
      setTimeout(() => setCopied(false), 1500)
    } catch {
      toast.error('复制失败，请检查浏览器权限')
    }
  }

  return (
    <Card className='flex min-h-0 flex-1 flex-col'>
      <CardHeader>
        <div className='flex flex-wrap items-start justify-between gap-3'>
          <div>
            <CardTitle>执行日志</CardTitle>
            <CardDescription>
              按窗口分页读取 · 已加载 {loadedCount} 条
              {hasOlder
                ? ' · 还有更早记录'
                : entries.length
                  ? ' · 已到最早'
                  : ''}
              {error ? (
                <span
                  className='ms-2 text-destructive'
                  title={error}
                  role='status'
                >
                  刷新失败，稍后重试
                </span>
              ) : null}
            </CardDescription>
          </div>
          <div className='flex items-center gap-3'>
            <Label
              htmlFor='scan-log-auto-scroll'
              className='flex items-center gap-2 text-xs font-normal text-muted-foreground'
            >
              <Switch
                id='scan-log-auto-scroll'
                checked={autoScroll}
                onCheckedChange={(checked) => {
                  setAutoScroll(checked)
                  if (checked) resume()
                }}
                aria-label='自动滚动'
              />
              自动滚动
            </Label>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => void loadOlder()}
              disabled={!hasOlder || isLoadingOlder || isFetching}
            >
              {isLoadingOlder ? '加载中…' : '加载更早'}
            </Button>
            {hasNewer ? (
              <Button
                type='button'
                variant='outline'
                size='sm'
                onClick={() => void goLatest()}
              >
                <ArrowDownIcon aria-hidden='true' />
                回到最新
              </Button>
            ) : null}
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => void reload()}
              disabled={isFetching}
            >
              刷新
            </Button>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => void copyLog()}
              disabled={!entries.length}
              title='复制当前已加载的日志记录'
            >
              {copied ? <CheckIcon /> : <CopyIcon />}
              复制已加载
            </Button>
          </div>
        </div>
      </CardHeader>
      <CardContent
        className='relative min-h-0 flex-1'
        onMouseEnter={handleMouseEnter}
        onMouseLeave={handleMouseLeave}
      >
        <VirtualLog
          entries={entries}
          scrollRef={scrollRef}
          virtualizerRef={virtualizerRef}
          contentVersion={latestSeq}
          estimateSize={LOG_ROW_ESTIMATE}
          onScroll={handleScroll}
          className='h-[28rem] overflow-y-auto rounded-lg border bg-muted/30 p-3 font-mono text-xs leading-relaxed'
          empty={
            <div className='flex h-full flex-col items-center justify-center gap-2 text-muted-foreground'>
              <TerminalIcon className='size-7' />
              <span>任务开始执行后，事件会实时输出到这里</span>
            </div>
          }
        />

        {entries.length && (pausedByScroll || unread > 0) ? (
          <div className='pointer-events-none absolute inset-x-0 bottom-6 flex justify-center'>
            <Button
              type='button'
              size='sm'
              variant='secondary'
              className='pointer-events-auto shadow-md'
              onClick={() => {
                setAutoScroll(true)
                resume()
              }}
            >
              <ArrowDownIcon aria-hidden='true' />
              {unread > 0 ? `有 ${unread} 条新日志` : '回到底部'}
            </Button>
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}
