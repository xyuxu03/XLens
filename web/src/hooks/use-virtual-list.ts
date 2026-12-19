import { useCallback, useEffect, useRef, useState } from 'react'
import { useVirtualizer } from '@tanstack/react-virtual'

/** 小于该行数时直接渲染，避免虚拟化本身的固定开销 */
export const VIRTUAL_LIST_THRESHOLD = 80
/** 视口外预渲染行数 */
export const VIRTUAL_LIST_OVERSCAN = 6
/** 默认行高估算值（动态行高会通过 measureElement 修正） */
export const VIRTUAL_ROW_ESTIMATE = 32

export type UseVirtualListOptions<T extends HTMLElement = HTMLElement> = {
  /** 行数 */
  count: number
  /** 行高估算值；动态行高由 measureElement 测量后覆盖 */
  estimateSize?: number
  /** 视口外预渲染行数 */
  overscan?: number
  /** 低于该行数走普通渲染分支 */
  threshold?: number
  /**
   * 内容版本（例如最新 seq / 数据长度）。变化时重新测量，
   * 用于动态行高、删除最早历史等场景。
   */
  contentVersion?: unknown
  /** 稳定 key（建议使用业务唯一 id，而不是数组下标） */
  getItemKey?: (index: number) => string | number
  /** 可选的外部滚动容器；不传时使用内部 ref */
  scrollRef?: React.RefObject<T | null>
}

/**
 * 长列表虚拟化：阈值以下返回 `enabled=false`，由组件走普通渲染分支。
 *
 * - 使用 `measureElement` 支持动态行高；
 * - 监听容器宽度变化并重新测量，避免响应式换行后行高错位；
 * - key 由调用方提供，删除/追加时保持稳定。
 */
export function useVirtualList<T extends HTMLElement = HTMLDivElement>(
  options: UseVirtualListOptions<T>
) {
  const {
    count,
    estimateSize = VIRTUAL_ROW_ESTIMATE,
    overscan = VIRTUAL_LIST_OVERSCAN,
    threshold = VIRTUAL_LIST_THRESHOLD,
    contentVersion,
    getItemKey,
    scrollRef: externalScrollRef,
  } = options

  const internalScrollRef = useRef<T | null>(null)
  const scrollRef = externalScrollRef ?? internalScrollRef
  const [viewportWidth, setViewportWidth] = useState(0)
  const enabled = count > threshold

  const keyFn = useCallback(
    (index: number) => (getItemKey ? getItemKey(index) : index),
    [getItemKey]
  )

  // TanStack Virtual 返回的函数无法安全 memo，显式跳过 React Compiler
  // eslint-disable-next-line react-hooks/incompatible-library
  const virtualizer = useVirtualizer({
    count,
    getScrollElement: () => scrollRef.current as T | null,
    estimateSize: () => estimateSize,
    overscan,
    getItemKey: keyFn,
  })

  // 容器宽度变化（窗口缩放、侧边栏折叠、字体换行）需要重新测量
  useEffect(() => {
    if (!enabled) return
    const element = scrollRef.current
    if (!element) return
    const update = () => setViewportWidth(element.clientWidth)
    update()
    if (typeof ResizeObserver === 'undefined') {
      window.addEventListener('resize', update)
      return () => window.removeEventListener('resize', update)
    }
    const observer = new ResizeObserver(update)
    observer.observe(element)
    return () => observer.disconnect()
  }, [enabled, scrollRef])

  // 内容或宽度变化后重新测量动态行高
  useEffect(() => {
    if (!enabled) return
    virtualizer.measure()
  }, [enabled, contentVersion, viewportWidth, virtualizer])

  return {
    scrollRef,
    virtualizer,
    enabled,
    virtualItems: enabled ? virtualizer.getVirtualItems() : [],
    totalSize: enabled ? virtualizer.getTotalSize() : 0,
  }
}
