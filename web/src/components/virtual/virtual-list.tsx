import {
  useEffect,
  type CSSProperties,
  type MutableRefObject,
  type ReactNode,
  type RefObject,
  type UIEventHandler,
} from 'react'
import type { Virtualizer } from '@tanstack/react-virtual'
import { cn } from '@/lib/utils'
import {
  useVirtualList,
  VIRTUAL_LIST_OVERSCAN,
  VIRTUAL_LIST_THRESHOLD,
  VIRTUAL_ROW_ESTIMATE,
} from '@/hooks/use-virtual-list'

export type VirtualListProps<T> = {
  items: readonly T[]
  renderItem: (item: T, index: number) => ReactNode
  /** 稳定 key（业务唯一 id / seq），不要使用数组下标 */
  getItemKey: (item: T, index: number) => string | number
  estimateSize?: number
  overscan?: number
  threshold?: number
  /** 内容版本，变化时重新测量动态行高 */
  contentVersion?: unknown
  className?: string
  contentClassName?: string
  style?: CSSProperties
  itemClassName?: string
  /** 列表为空时渲染的内容 */
  empty?: ReactNode
  scrollRef?: RefObject<HTMLDivElement | null>
  virtualizerRef?: MutableRefObject<Virtualizer<HTMLDivElement, Element> | null>
  onScroll?: UIEventHandler<HTMLDivElement>
  label?: string
  role?: 'list' | 'log' | 'table'
}

/**
 * 通用纵向虚拟列表。
 *
 * 行数不超过阈值（默认 80）时直接渲染全部行，避免小列表被虚拟化拖慢；
 * 超过阈值后只挂载视口附近的行，并支持动态行高测量。
 */
export function VirtualList<T>({
  items,
  renderItem,
  getItemKey,
  estimateSize = VIRTUAL_ROW_ESTIMATE,
  overscan = VIRTUAL_LIST_OVERSCAN,
  threshold = VIRTUAL_LIST_THRESHOLD,
  contentVersion,
  className,
  contentClassName,
  style,
  itemClassName,
  empty,
  scrollRef: externalScrollRef,
  virtualizerRef,
  onScroll,
  label,
  role = 'list',
}: VirtualListProps<T>) {
  const { scrollRef, virtualizer, enabled, virtualItems, totalSize } =
    useVirtualList<HTMLDivElement>({
      count: items.length,
      estimateSize,
      overscan,
      threshold,
      contentVersion: contentVersion ?? items.length,
      getItemKey: (index) => getItemKey(items[index]!, index),
      scrollRef: externalScrollRef,
    })

  useEffect(() => {
    if (virtualizerRef) virtualizerRef.current = virtualizer
  }, [virtualizer, virtualizerRef])

  if (!enabled) {
    return (
      <div
        ref={scrollRef}
        role={role}
        aria-label={label}
        className={cn('overflow-y-auto', className)}
        style={style}
        onScroll={onScroll}
      >
        {items.length
          ? items.map((item, index) => (
              <div
                key={getItemKey(item, index)}
                role='listitem'
                data-index={index}
                className={itemClassName}
              >
                {renderItem(item, index)}
              </div>
            ))
          : empty}
      </div>
    )
  }

  return (
    <div
      ref={scrollRef}
      role={role}
      aria-label={label}
      className={cn('overflow-y-auto', className)}
      style={style}
      onScroll={onScroll}
    >
      {items.length ? (
        <div
          className={cn('relative w-full', contentClassName)}
          style={{ height: totalSize }}
        >
          {virtualItems.map((virtualItem) => (
            <div
              key={virtualItem.key}
              ref={virtualizer.measureElement}
              role='listitem'
              data-index={virtualItem.index}
              className={cn('absolute inset-x-0 top-0', itemClassName)}
              style={{ transform: `translateY(${virtualItem.start}px)` }}
            >
              {renderItem(items[virtualItem.index]!, virtualItem.index)}
            </div>
          ))}
        </div>
      ) : (
        empty
      )}
    </div>
  )
}
