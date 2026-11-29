import { useCallback, useEffect, useRef, useState } from 'react'
import { fetchScanEvents } from '@/api'

const PAGE_LIMIT = 300
const MAX_EVENTS = 1000
const POLL_MS = 5_000

/**
 * 增量扫描事件日志。
 *
 * 用 `since=lastSeq` 游标只取新事件，避免整段回放；切换任务时重置。
 * 活跃任务每 5 秒拉一次，终态停止轮询。最多保留 1000 条，防止长时间
 * 运行的任务把内存撑爆。
 */
export function useScanEventLog(scanId: string, active: boolean) {
  const [events, setEvents] = useState<Api.Event.ScanEvent[]>([])
  const lastSeqRef = useRef(0)
  const lastScanIdRef = useRef('')
  const loadingRef = useRef(false)

  const load = useCallback(async () => {
    if (!scanId || loadingRef.current) return
    // 切换任务时先重置游标与已加载事件，再拉取新任务
    if (lastScanIdRef.current !== scanId) {
      lastScanIdRef.current = scanId
      lastSeqRef.current = 0
      setEvents([])
    }
    loadingRef.current = true
    try {
      const page = await fetchScanEvents(scanId, lastSeqRef.current, PAGE_LIMIT)
      if (!page?.length) return
      lastSeqRef.current = page[page.length - 1]!.seq
      setEvents((prev) => [...prev, ...page].slice(-MAX_EVENTS))
    } catch {
      // 轮询失败静默重试；用户手动刷新会走同一路径。
    } finally {
      loadingRef.current = false
    }
  }, [scanId])

  useEffect(() => {
    void load()
  }, [load])

  useEffect(() => {
    if (!active || !scanId) return
    const timer = setInterval(() => {
      void load()
    }, POLL_MS)
    return () => clearInterval(timer)
  }, [active, load, scanId])

  return { events, reload: load, clear: () => setEvents([]) }
}
