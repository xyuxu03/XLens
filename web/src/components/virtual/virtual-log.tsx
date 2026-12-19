import {
  type MutableRefObject,
  type ReactNode,
  type UIEventHandler,
  useCallback,
  useEffect,
  useState,
} from 'react'
import type { Virtualizer } from '@tanstack/react-virtual'
import { VirtualList } from './virtual-list'

export type VirtualLogEntry = {
  /** 稳定唯一 key（扫描事件 seq） */
  seq: number
  /** 已缓存的格式化时间 */
  timeText: string
  /** 事件类型 */
  type: string
  /** 已缓存的 payload 文本；无 payload 时为 null */
  payloadText?: string | null
}

export type VirtualLogProps = {
  entries: readonly VirtualLogEntry[]
  className?: string
  scrollRef?: MutableRefObject<HTMLDivElement | null>
  virtualizerRef?: MutableRefObject<Virtualizer<HTMLDivElement, Element> | null>
  contentVersion?: number
  onScroll?: UIEventHandler<HTMLDivElement>
  empty?: ReactNode
  estimateSize?: number
}

/** 单行 payload 折叠阈值：大 payload 默认截断，展开后显示完整内容 */
const PAYLOAD_PREVIEW_LIMIT = 360

type LogPayloadProps = {
  text: string
  expanded: boolean
  onToggle: () => void
}

function LogPayload({ text, expanded, onToggle }: LogPayloadProps) {
  const isLong = text.length > PAYLOAD_PREVIEW_LIMIT
  return (
    <span className='min-w-0 break-all text-muted-foreground'>
      {isLong && !expanded ? `${text.slice(0, PAYLOAD_PREVIEW_LIMIT)}…` : text}
      {isLong ? (
        <button
          type='button'
          onClick={onToggle}
          aria-expanded={expanded}
          className='ms-1 text-info hover:underline'
        >
          {expanded ? '收起' : '展开'}
        </button>
      ) : null}
    </span>
  )
}

/**
 * 执行日志虚拟列表：按 `seq` 稳定 key，动态行高，支持大 payload 展开。
 * 展开状态保存在列表级别，虚拟行滚出视口再回来仍保持展开。
 */
export function VirtualLog({
  entries,
  className,
  scrollRef,
  virtualizerRef,
  contentVersion,
  onScroll,
  empty,
  estimateSize = 28,
}: VirtualLogProps) {
  const [expandedSeqs, setExpandedSeqs] = useState<ReadonlySet<number>>(
    () => new Set()
  )

  const toggle = useCallback((seq: number) => {
    setExpandedSeqs((prev) => {
      const next = new Set(prev)
      if (next.has(seq)) next.delete(seq)
      else next.add(seq)
      return next
    })
  }, [])

  // 清理已滚出历史窗口的展开状态，避免 Set 无限增长
  useEffect(() => {
    queueMicrotask(() => {
      setExpandedSeqs((prev) => {
        if (!prev.size) return prev
        const valid = new Set(entries.map((entry) => entry.seq))
        let changed = false
        const next = new Set<number>()
        for (const seq of prev) {
          if (valid.has(seq)) next.add(seq)
          else changed = true
        }
        return changed ? next : prev
      })
    })
  }, [entries])

  return (
    <VirtualList
      items={entries}
      getItemKey={(entry) => entry.seq}
      estimateSize={estimateSize}
      contentVersion={contentVersion}
      className={className}
      scrollRef={scrollRef}
      virtualizerRef={virtualizerRef}
      onScroll={onScroll}
      empty={empty}
      itemClassName='py-0.5'
      role='log'
      label='执行日志'
      renderItem={(entry) => (
        <div className='flex gap-2'>
          <span className='shrink-0 text-muted-foreground/70'>
            {entry.timeText}
          </span>
          <span className='shrink-0 text-info'>{entry.type}</span>
          {entry.payloadText ? (
            <LogPayload
              text={entry.payloadText}
              expanded={expandedSeqs.has(entry.seq)}
              onToggle={() => toggle(entry.seq)}
            />
          ) : null}
        </div>
      )}
    />
  )
}
