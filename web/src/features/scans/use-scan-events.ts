import { useCallback, useEffect, useRef, useState } from 'react'
import { fetchScanEventWindow, fetchScanEvents } from '@/api'
import { formatDateTime } from '@/lib/format'

export const PAGE_LIMIT = 300
export const MAX_EVENTS = 1000
export const POLL_MS = 5_000
/** 增量追赶/终态补拉最多翻页数，防御异常数据导致死循环 */
const MAX_DRAIN_PAGES = 20

export type ScanLogEntry = {
  seq: number
  /** Exact decimal cursor from the window contract (BIGSERIAL-safe). */
  seqText: string
  scanId: string
  scan_id: string
  type: Api.Event.ScanEventType
  createdAt: string
  created_at: string
  /** 格式化后的时间，按 seq 缓存 */
  timeText: string
  /** 格式化后的 payload，按 seq 缓存；无 payload 为 null */
  payloadText: string | null
  payload: Record<string, unknown> | undefined
}

function toWindowEvent(event: Api.Event.ScanEvent): Api.Event.WindowEvent {
  return {
    seq: String(event.seq),
    scan_id: event.scan_id,
    type: event.type,
    payload: event.payload,
    created_at: event.created_at,
  }
}

function compareSeq(a: Api.Event.WindowEvent, b: Api.Event.WindowEvent) {
  const left = BigInt(a.seq)
  const right = BigInt(b.seq)
  return left < right ? -1 : left > right ? 1 : 0
}

async function legacyEvents(
  scanId: string,
  since: number,
  limit: number,
  signal: AbortSignal
): Promise<Api.Event.WindowEvent[]> {
  const events = await fetchScanEvents(scanId, since, limit, { signal })
  return (events ?? []).map(toWindowEvent)
}

/**
 * Compatibility adapter for older servers without GET /events/window.
 * The legacy endpoint is ascending + `since` only; assemble the same window
 * contract (including before/after semantics) in bounded pages.
 */
async function fetchLegacyWindow(
  scanId: string,
  opts: { limit?: number; before?: string; after?: string },
  signal: AbortSignal
): Promise<Api.Event.EventWindow> {
  const limit = opts.limit ?? PAGE_LIMIT
  if (opts.after) {
    const items = await legacyEvents(scanId, Number(opts.after), limit, signal)
    return {
      items,
      oldest_seq: items[0]?.seq ?? '',
      newest_seq: items[items.length - 1]?.seq ?? '',
      has_older: opts.after !== '0',
      has_newer: items.length >= limit,
    }
  }

  if (opts.before) {
    const before = BigInt(opts.before)
    const collected: Api.Event.WindowEvent[] = []
    let since = 0
    let pages = 0
    while (pages < MAX_DRAIN_PAGES) {
      const page = await legacyEvents(scanId, since, 1000, signal)
      if (!page.length) break
      pages += 1
      for (const item of page) {
        if (BigInt(item.seq) < before) collected.push(item)
      }
      const last = page[page.length - 1]!
      if (page.length < 1000 || BigInt(last.seq) >= before) break
      since = Number(last.seq)
    }
    collected.sort(compareSeq)
    const hasOlder = collected.length > limit
    const items = collected.slice(-limit)
    return {
      items,
      oldest_seq: items[0]?.seq ?? '',
      newest_seq: items[items.length - 1]?.seq ?? '',
      has_older: hasOlder,
      has_newer: true,
    }
  }

  // Legacy list is oldest-first: drain bounded pages and keep the tail.
  const all: Api.Event.WindowEvent[] = []
  let since = 0
  let pages = 0
  for (;;) {
    const page = await legacyEvents(scanId, since, 1000, signal)
    pages += 1
    all.push(...page)
    if (all.length > MAX_EVENTS) all.splice(0, all.length - MAX_EVENTS)
    if (page.length < 1000 || pages >= MAX_DRAIN_PAGES) break
    since = Number(page[page.length - 1]!.seq)
  }
  const items = all.slice(-limit)
  return {
    items,
    oldest_seq: items[0]?.seq ?? '',
    newest_seq: items[items.length - 1]?.seq ?? '',
    has_older: all.length > limit,
    has_newer: false,
  }
}

function fetchWindowPage(
  scanId: string,
  opts: { limit?: number; before?: string; after?: string },
  signal: AbortSignal,
  useWindow: boolean
) {
  return useWindow
    ? fetchScanEventWindow(scanId, opts, { signal })
    : fetchLegacyWindow(scanId, opts, signal)
}

function formatEntry(event: Api.Event.WindowEvent): ScanLogEntry {
  const seqText = String(event.seq)
  return {
    seq: Number(seqText),
    seqText,
    scanId: event.scan_id,
    scan_id: event.scan_id,
    type: event.type as Api.Event.ScanEventType,
    createdAt: event.created_at,
    created_at: event.created_at,
    timeText: formatDateTime(event.created_at),
    payloadText: event.payload ? JSON.stringify(event.payload) : null,
    payload: event.payload,
  }
}

/** Sort and de-duplicate by `scan_id + seq`, keeping the event clock order. */
function mergeEntries(
  base: ScanLogEntry[],
  incoming: Api.Event.WindowEvent[],
  mode: 'append' | 'prepend' | 'replace'
): ScanLogEntry[] {
  if (!incoming.length && mode !== 'replace') return base
  const byKey = new Map<string, ScanLogEntry>()
  if (mode !== 'replace') {
    for (const entry of base)
      byKey.set(`${entry.scanId}:${entry.seqText}`, entry)
  }
  for (const raw of incoming) {
    const key = `${raw.scan_id}:${raw.seq}`
    if (!byKey.has(key)) byKey.set(key, formatEntry(raw))
  }
  const merged = [...byKey.values()].sort((a, b) => {
    const left = BigInt(a.seqText)
    const right = BigInt(b.seqText)
    return left < right ? -1 : left > right ? 1 : 0
  })
  if (mode === 'append' && merged.length > MAX_EVENTS) {
    return merged.slice(merged.length - MAX_EVENTS)
  }
  if (mode === 'prepend' && merged.length > MAX_EVENTS) {
    return merged.slice(0, MAX_EVENTS)
  }
  return merged.length > MAX_EVENTS
    ? merged.slice(merged.length - MAX_EVENTS)
    : merged
}

/**
 * 扫描事件日志（历史窗口契约）。
 *
 * - 首次打开/切换任务：直接读取最新一页（`/events/window` 默认末页），
 *   不再从 seq=0 正序逐页追赶；长历史首屏立即显示最后一条。
 * - 回看历史：`before=oldest_seq` 向前翻页；滑动窗口最多缓存 1000 条，
 *   超出时保留用户正在阅读的旧端，提供“回到最新”。
 * - 活跃期间：SSE live 时由页面事件刷新；轮询降级时用 `after=newest_seq`
 *   增量补齐并去重，停止轮询/隐藏页面/卸载时取消在途请求。
 * - 终态：不再轮询，但重新读取一次最新窗口并确保尾部事件完整。
 * - 切换到旧任务延迟返回的响应由 generation + AbortController 双重拦截。
 */
export function useScanEventLog(
  scanId: string,
  active: boolean,
  options: {
    live?: boolean
    pollEnabled?: boolean
    pollMs?: number
    /** false: use the legacy /events?since endpoint (old server). */
    eventWindow?: boolean
    /** false while capability detection is pending. */
    ready?: boolean
  } = {}
) {
  const {
    live = false,
    pollEnabled = true,
    pollMs = POLL_MS,
    eventWindow = true,
    ready = true,
  } = options
  const [entries, setEntries] = useState<ScanLogEntry[]>([])
  const [visible, setVisible] = useState(
    () =>
      typeof document === 'undefined' || document.visibilityState !== 'hidden'
  )
  const [isFetching, setIsFetching] = useState(false)
  const [isLoadingOlder, setIsLoadingOlder] = useState(false)
  const [hasOlder, setHasOlder] = useState(false)
  const [hasNewer, setHasNewer] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const oldestSeqRef = useRef<string>('')
  const newestSeqRef = useRef<string>('')
  const lastScanIdRef = useRef('')
  const loadingRef = useRef(false)
  const generationRef = useRef(0)
  const mountedRef = useRef(true)
  const abortRef = useRef<AbortController | null>(null)
  const pendingDrainRef = useRef(false)
  const loadRef = useRef<(mode: 'latest' | 'tail') => Promise<void>>(
    async () => {}
  )
  const entriesRef = useRef<ScanLogEntry[]>(entries)

  const applyWindow = useCallback(
    (page: Api.Event.EventWindow, mode: 'append' | 'prepend' | 'replace') => {
      const items = page.items ?? []
      const previous = entriesRef.current
      const next = mergeEntries(previous, items, mode)
      if (mode === 'replace') {
        oldestSeqRef.current = next[0]?.seqText ?? page.oldest_seq ?? ''
        newestSeqRef.current =
          next[next.length - 1]?.seqText ?? page.newest_seq ?? ''
        setHasOlder(Boolean(page.has_older))
        setHasNewer(Boolean(page.has_newer))
      } else if (mode === 'prepend') {
        oldestSeqRef.current = next[0]?.seqText ?? oldestSeqRef.current
        setHasOlder(Boolean(page.has_older))
        const previousNewest = newestSeqRef.current
        const nextNewest = next[next.length - 1]?.seqText ?? ''
        if (previousNewest && nextNewest && nextNewest !== previousNewest) {
          setHasNewer(true)
          newestSeqRef.current = nextNewest
        }
      } else if (items.length) {
        const previousOldest = oldestSeqRef.current
        const previousNewest = newestSeqRef.current
        const nextOldest = next[0]?.seqText ?? previousOldest
        const nextNewest =
          next[next.length - 1]?.seqText ?? page.newest_seq ?? previousNewest
        if (previousOldest && nextOldest !== previousOldest) {
          // Sliding window trimmed the oldest rows: older history exists.
          setHasOlder(true)
        }
        oldestSeqRef.current = nextOldest
        newestSeqRef.current = nextNewest
        setHasNewer(Boolean(page.has_newer))
      }
      entriesRef.current = next
      setEntries(next)
    },
    []
  )

  const load = useCallback(
    async (mode: 'latest' | 'tail' = 'tail') => {
      if (!scanId) return

      // 任务切换：清空旧记录、重置游标并作废在途请求
      if (lastScanIdRef.current !== scanId) {
        lastScanIdRef.current = scanId
        generationRef.current += 1
        abortRef.current?.abort()
        abortRef.current = null
        loadingRef.current = false
        pendingDrainRef.current = false
        oldestSeqRef.current = ''
        newestSeqRef.current = ''
        entriesRef.current = []
        setEntries([])
        setHasOlder(false)
        setHasNewer(false)
        setError(null)
        setIsFetching(false)
        setIsLoadingOlder(false)
        mode = 'latest'
      }

      if (loadingRef.current) {
        if (mode === 'latest') pendingDrainRef.current = true
        return
      }

      const generation = generationRef.current
      const controller = new AbortController()
      abortRef.current = controller
      loadingRef.current = true
      setIsFetching(true)
      let pages = 0

      try {
        if (mode === 'latest' || !newestSeqRef.current) {
          const page = await fetchWindowPage(
            scanId,
            { limit: PAGE_LIMIT },
            controller.signal,
            eventWindow
          )
          if (
            !mountedRef.current ||
            generation !== generationRef.current ||
            controller.signal.aborted
          ) {
            return
          }
          applyWindow(page, 'replace')
        } else {
          let after = newestSeqRef.current
          let hasMore = true
          while (hasMore && pages < MAX_DRAIN_PAGES) {
            const page = await fetchWindowPage(
              scanId,
              { after, limit: PAGE_LIMIT },
              controller.signal,
              eventWindow
            )
            if (
              !mountedRef.current ||
              generation !== generationRef.current ||
              controller.signal.aborted
            ) {
              return
            }
            pages += 1
            applyWindow(page, 'append')
            if (!page.items?.length) {
              hasMore = false
              break
            }
            const nextNewest =
              page.newest_seq || String(page.items[page.items.length - 1]!.seq)
            if (nextNewest === after) break
            after = nextNewest
            hasMore = Boolean(page.has_newer)
          }
        }
        setError(null)
      } catch (cause) {
        if (!mountedRef.current || generation !== generationRef.current) return
        if ((cause as { name?: string })?.name === 'AbortError') return
        setError(cause instanceof Error ? cause.message : '日志加载失败')
      } finally {
        if (abortRef.current === controller) abortRef.current = null
        if (mountedRef.current && generation === generationRef.current) {
          loadingRef.current = false
          setIsFetching(false)
          if (pendingDrainRef.current) {
            pendingDrainRef.current = false
            void loadRef.current('latest')
          }
        }
      }
    },
    [applyWindow, eventWindow, scanId]
  )

  useEffect(() => {
    loadRef.current = load
  }, [load])

  const loadOlder = useCallback(async () => {
    if (!scanId || loadingRef.current || isLoadingOlder) return
    if (!hasOlder || !oldestSeqRef.current) return
    const generation = generationRef.current
    const controller = new AbortController()
    abortRef.current = controller
    loadingRef.current = true
    setIsLoadingOlder(true)
    try {
      const page = await fetchWindowPage(
        scanId,
        { before: oldestSeqRef.current, limit: PAGE_LIMIT },
        controller.signal,
        eventWindow
      )
      if (
        !mountedRef.current ||
        generation !== generationRef.current ||
        controller.signal.aborted
      ) {
        return
      }
      applyWindow(page, 'prepend')
      setError(null)
    } catch (cause) {
      if (!mountedRef.current || generation !== generationRef.current) return
      if ((cause as { name?: string })?.name === 'AbortError') return
      setError(cause instanceof Error ? cause.message : '历史日志加载失败')
    } finally {
      if (abortRef.current === controller) abortRef.current = null
      if (mountedRef.current && generation === generationRef.current) {
        loadingRef.current = false
        setIsLoadingOlder(false)
      }
    }
  }, [applyWindow, eventWindow, hasOlder, isLoadingOlder, scanId])

  const goLatest = useCallback(async () => {
    setHasNewer(false)
    await load('latest')
  }, [load])

  // 卸载后丢弃迟到的响应并取消在途请求
  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
      generationRef.current += 1
      abortRef.current?.abort()
      abortRef.current = null
    }
  }, [])

  // 首次 / 切换任务时读取最新窗口（等待能力检测完成以选择兼容端点）
  useEffect(() => {
    if (!ready) return
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void load('latest')
  }, [load, ready])

  // 页面隐藏暂停轮询，可见时立即刷新
  useEffect(() => {
    if (typeof document === 'undefined') return
    const onVisibilityChange = () => {
      setVisible(document.visibilityState !== 'hidden')
    }
    document.addEventListener('visibilitychange', onVisibilityChange)
    return () =>
      document.removeEventListener('visibilitychange', onVisibilityChange)
  }, [])

  useEffect(() => {
    if (!ready || !active || !scanId || !visible || !pollEnabled) return
    // SSE live 时不叠加高频轮询，由 changed 事件触发 refresh。
    if (live) return
    const timer = setInterval(() => {
      void load('tail')
    }, pollMs)
    return () => clearInterval(timer)
  }, [active, scanId, visible, load, live, pollEnabled, pollMs, ready])

  // 可见且从隐藏恢复/开始活跃时立刻同步一次尾部
  useEffect(() => {
    if (!ready || !active || !scanId || !visible || live || !pollEnabled) return
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void load('tail')
  }, [active, scanId, visible, live, pollEnabled, load, ready])

  // 终态：停止轮询，重新读取最新窗口确保尾部事件完整（仅活跃→终态转换时）。
  const prevActiveRef = useRef<{ scanId: string; active: boolean } | null>(null)
  useEffect(() => {
    const previous = prevActiveRef.current
    prevActiveRef.current = { scanId, active }
    if (active || !scanId) return
    // 初次挂载/切任务已由首屏 load('latest') 负责，避免重复请求。
    if (!ready || !previous || previous.scanId !== scanId || !previous.active)
      return
    pendingDrainRef.current = false
    void load('latest')
  }, [active, ready, scanId, load])

  const reload = useCallback(() => load('latest'), [load])
  const refresh = useCallback(() => load('tail'), [load])

  const clear = useCallback(() => {
    abortRef.current?.abort()
    abortRef.current = null
    generationRef.current += 1
    oldestSeqRef.current = ''
    newestSeqRef.current = ''
    loadingRef.current = false
    pendingDrainRef.current = false
    entriesRef.current = []
    setEntries([])
    setHasOlder(false)
    setHasNewer(false)
    setError(null)
    setIsFetching(false)
    setIsLoadingOlder(false)
  }, [])

  return {
    entries,
    /** 兼容旧 API：事件即已格式化条目 */
    events: entries,
    reload,
    refresh,
    loadOlder,
    goLatest,
    clear,
    isFetching,
    isLoadingOlder,
    hasOlder,
    hasNewer,
    error,
    latestSeq: entries.length ? entries[entries.length - 1]!.seq : 0,
    loadedCount: entries.length,
  }
}
