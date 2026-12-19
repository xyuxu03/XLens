import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderHook } from 'vitest-browser-react'
import { useScanEventLog } from './use-scan-events'

const api = vi.hoisted(() => ({
  fetchScanEventWindow: vi.fn(),
  fetchScanEvents: vi.fn(),
}))

vi.mock('@/api', () => ({
  fetchScanEventWindow: api.fetchScanEventWindow,
  fetchScanEvents: api.fetchScanEvents,
}))

function makeEvent(seq: number, scanId = 'scan-1'): Api.Event.WindowEvent {
  return {
    seq: String(seq),
    scan_id: scanId,
    type: 'scan_started',
    payload: { seq },
    created_at: '2026-01-01T00:00:00Z',
  }
}

function windowOf(
  items: Api.Event.WindowEvent[],
  overrides: Partial<Api.Event.EventWindow> = {}
): Api.Event.EventWindow {
  return {
    items,
    oldest_seq: items.length ? String(items[0]!.seq) : '',
    newest_seq: items.length ? String(items[items.length - 1]!.seq) : '',
    has_older: false,
    has_newer: false,
    ...overrides,
  }
}

describe('useScanEventLog', () => {
  beforeEach(() => {
    api.fetchScanEventWindow.mockReset()
    api.fetchScanEvents.mockReset()
  })

  it('首次直接读取最新窗口并缓存格式化结果', async () => {
    api.fetchScanEventWindow.mockResolvedValueOnce(
      windowOf([makeEvent(900), makeEvent(901)], {
        has_older: true,
        has_newer: false,
      })
    )

    const { result } = await renderHook(() => useScanEventLog('scan-1', false))

    await vi.waitFor(() => expect(result.current.entries).toHaveLength(2))
    expect(result.current.latestSeq).toBe(901)
    expect(result.current.hasOlder).toBe(true)
    expect(result.current.entries[0]!.timeText).not.toBe('—')
    expect(result.current.entries[0]!.payloadText).toBe('{"seq":900}')
    expect(api.fetchScanEventWindow).toHaveBeenCalledWith(
      'scan-1',
      { limit: 300 },
      expect.anything()
    )

    const first = result.current.entries[0]
    await new Promise((resolve) => setTimeout(resolve, 30))
    expect(result.current.entries[0]).toBe(first)
  })

  it('向前翻页读取更早历史并按 seq 去重', async () => {
    api.fetchScanEventWindow
      .mockResolvedValueOnce(
        windowOf([makeEvent(10), makeEvent(11)], {
          has_older: true,
          has_newer: false,
        })
      )
      .mockResolvedValueOnce(
        windowOf([makeEvent(7), makeEvent(8), makeEvent(9), makeEvent(10)], {
          has_older: false,
          has_newer: true,
        })
      )

    const { result } = await renderHook(() => useScanEventLog('scan-1', false))
    await vi.waitFor(() => expect(result.current.entries).toHaveLength(2))

    await result.current.loadOlder()
    await vi.waitFor(() => expect(result.current.entries).toHaveLength(5))
    expect(result.current.entries.map((entry) => entry.seq)).toEqual([
      7, 8, 9, 10, 11,
    ])
    expect(result.current.hasOlder).toBe(false)
    expect(api.fetchScanEventWindow).toHaveBeenLastCalledWith(
      'scan-1',
      { before: '10', limit: 300 },
      expect.anything()
    )
  })

  it('切换任务时清空旧记录并从新任务最新窗口开始', async () => {
    api.fetchScanEventWindow.mockImplementation(async (scanId: string) =>
      windowOf([makeEvent(scanId === 'scan-a' ? 10 : 20, scanId)])
    )

    const { result, rerender } = await renderHook(
      ({ id }: { id: string } = { id: 'scan-a' }) => useScanEventLog(id, false),
      { initialProps: { id: 'scan-a' } }
    )

    await vi.waitFor(() =>
      expect(result.current.entries[0]?.scanId).toBe('scan-a')
    )

    await rerender({ id: 'scan-b' })
    await vi.waitFor(() => {
      expect(result.current.entries).toHaveLength(1)
      expect(result.current.entries[0]!.scanId).toBe('scan-b')
      expect(result.current.entries[0]!.seq).toBe(20)
    })
  })

  it('活跃模式通过 after 增量补齐', async () => {
    api.fetchScanEventWindow
      .mockResolvedValueOnce(
        windowOf([makeEvent(1), makeEvent(2)], { has_newer: false })
      )
      .mockResolvedValueOnce(
        windowOf([makeEvent(3), makeEvent(4)], {
          has_newer: false,
        })
      )

    const { result } = await renderHook(() =>
      useScanEventLog('scan-1', true, {
        pollMs: 10_000,
      })
    )
    await vi.waitFor(() => expect(result.current.entries).toHaveLength(2))

    await result.current.refresh()
    await vi.waitFor(() => expect(result.current.entries).toHaveLength(4))
    expect(result.current.latestSeq).toBe(4)
    const calls = api.fetchScanEventWindow.mock.calls as unknown as Array<
      [string, { after?: string; limit?: number }]
    >
    expect(
      calls.some(
        ([id, opts]) =>
          id === 'scan-1' && opts.after === '2' && opts.limit === 300
      )
    ).toBe(true)
  })

  it('终态重新读取最新窗口以补齐尾部', async () => {
    api.fetchScanEventWindow
      .mockResolvedValueOnce(windowOf([makeEvent(1), makeEvent(2)]))
      .mockResolvedValueOnce(
        windowOf([makeEvent(2), makeEvent(3), makeEvent(4)], {
          has_older: true,
        })
      )

    const { result, rerender } = await renderHook(
      ({ active }: { active: boolean } = { active: true }) =>
        useScanEventLog('scan-1', active),
      { initialProps: { active: true } }
    )
    await vi.waitFor(() => expect(result.current.entries).toHaveLength(2))

    await rerender({ active: false })
    await vi.waitFor(() => expect(result.current.latestSeq).toBe(4))
  })

  it('旧服务降级为 /events?since 兼容模式', async () => {
    api.fetchScanEvents.mockResolvedValueOnce([
      {
        seq: 10,
        scan_id: 'scan-1',
        type: 'scan_started',
        payload: { seq: 10 },
        created_at: '2026-01-01T00:00:00Z',
      },
    ])

    const { result } = await renderHook(() =>
      useScanEventLog('scan-1', false, { eventWindow: false })
    )

    await vi.waitFor(() => expect(result.current.entries).toHaveLength(1))
    expect(result.current.latestSeq).toBe(10)
    expect(api.fetchScanEvents).toHaveBeenCalledWith(
      'scan-1',
      0,
      1000,
      expect.anything()
    )
    expect(api.fetchScanEventWindow).not.toHaveBeenCalled()
  })
})
