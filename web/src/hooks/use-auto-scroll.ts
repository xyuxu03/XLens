import { useCallback, useEffect, useRef, useState } from 'react'

export type AutoScrollOptions<T extends HTMLElement = HTMLElement> = {
  /**
   * 内容版本（建议传最新 seq）。变化时：
   * - 跟随中：滚动到底部；
   * - 已暂停：累计“有新日志”提示。
   */
  contentVersion?: number
  /** 手动跟随开关（Switch）。关闭后不因 hover / 滚动自动打开 */
  enabled?: boolean
  /** 距底部多少像素内视为“在底部” */
  bottomOffset?: number
  /** 自定义滚动到底部的实现（虚拟列表建议 scrollToIndex） */
  scrollToEnd?: (behavior?: ScrollBehavior) => void
  /** 可选外部滚动容器 */
  scrollRef?: React.RefObject<T | null>
}

/**
 * 日志自动滚动状态机。
 *
 * - 首次打开 / 新日志：跟随中自动定位最新；
 * - 用户向上滚动：暂停跟随并累计未读；
 * - hover 暂停与手动开关相互独立（hover 不会覆盖 Switch 状态）；
 * - 点击“回到底部”恢复跟随；
 * - 删除最早历史时由虚拟列表保持稳定（见调用方）。
 */
export function useAutoScroll<T extends HTMLElement = HTMLDivElement>(
  options: AutoScrollOptions<T> = {}
) {
  const {
    contentVersion,
    enabled = true,
    bottomOffset = 24,
    scrollToEnd,
    scrollRef: externalScrollRef,
  } = options

  const internalScrollRef = useRef<T | null>(null)
  const scrollRef = externalScrollRef ?? internalScrollRef
  const [isAtBottom, setIsAtBottom] = useState(true)
  const [pausedByScroll, setPausedByScroll] = useState(false)
  const [hoverPaused, setHoverPaused] = useState(false)
  const [unread, setUnread] = useState(0)
  const lastVersionRef = useRef<number | undefined>(undefined)
  const programmaticRef = useRef(false)

  const following = enabled && !pausedByScroll && !hoverPaused

  const scrollToBottom = useCallback(
    (behavior: ScrollBehavior = 'auto') => {
      programmaticRef.current = true
      setIsAtBottom(true)
      setPausedByScroll(false)
      setUnread(0)
      if (scrollToEnd) {
        scrollToEnd(behavior)
      } else {
        const element = scrollRef.current
        element?.scrollTo({ top: element.scrollHeight, behavior })
      }
      if (typeof requestAnimationFrame === 'undefined') {
        programmaticRef.current = false
        return
      }
      requestAnimationFrame(() => {
        programmaticRef.current = false
      })
    },
    [scrollRef, scrollToEnd]
  )

  const resume = useCallback(() => {
    setHoverPaused(false)
    scrollToBottom()
  }, [scrollToBottom])

  // 内容变化：跟随则滚底，暂停则累计未读
  useEffect(() => {
    if (contentVersion === undefined) return
    const previous = lastVersionRef.current
    lastVersionRef.current = contentVersion
    if (previous === undefined) {
      if (following) queueMicrotask(() => scrollToBottom())
      return
    }
    if (contentVersion === previous) return
    if (contentVersion < previous) {
      // 切换任务：重置暂停状态与未读
      queueMicrotask(() => {
        setPausedByScroll(false)
        setHoverPaused(false)
        setUnread(0)
      })
      return
    }
    const delta = contentVersion - previous
    if (following) {
      queueMicrotask(() => scrollToBottom())
      return
    }
    queueMicrotask(() => setUnread((count) => count + Math.max(1, delta)))
  }, [contentVersion, following, scrollToBottom])

  const handleScroll = useCallback(() => {
    if (programmaticRef.current) return
    const element = scrollRef.current
    if (!element) return
    const distance =
      element.scrollHeight - element.scrollTop - element.clientHeight
    const atBottom = distance <= bottomOffset
    setIsAtBottom(atBottom)
    if (atBottom) {
      setPausedByScroll(false)
      setUnread(0)
    } else {
      setPausedByScroll(true)
    }
  }, [bottomOffset, scrollRef])

  const handleMouseEnter = useCallback(() => {
    setHoverPaused(true)
  }, [])

  const handleMouseLeave = useCallback(() => {
    setHoverPaused(false)
    // 只有仍处于跟随状态时才回到底部；用户主动上滚或关闭 Switch 时不打扰
    if (enabled && !pausedByScroll) scrollToBottom()
  }, [enabled, pausedByScroll, scrollToBottom])

  return {
    scrollRef,
    scrollToBottom,
    resume,
    handleScroll,
    handleMouseEnter,
    handleMouseLeave,
    following,
    isAtBottom,
    pausedByScroll,
    hoverPaused,
    unread,
  }
}
