import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { StreamHttpError, type connectSse } from '@/api/stream'
import { RealtimeClient, type RealtimeState } from './connection'

type Attempt = {
  url: string
  signal: AbortSignal
  lastEventId?: string | null
  callbacks: Parameters<typeof connectSse>[1]['callbacks']
  resolve: () => void
  reject: (error: unknown) => void
}

function fakeTransport() {
  const attempts: Attempt[] = []
  const fetchImpl: typeof connectSse = async (url, options) => {
    return new Promise<void>((resolve, reject) => {
      const attempt: Attempt = {
        url,
        signal: options.signal,
        lastEventId: options.lastEventId,
        callbacks: options.callbacks,
        resolve,
        reject,
      }
      attempts.push(attempt)
      options.signal.addEventListener('abort', () => {
        const error = new Error('aborted')
        error.name = 'AbortError'
        reject(error)
      })
    })
  }
  return { attempts, fetchImpl }
}

async function flush() {
  await Promise.resolve()
  await Promise.resolve()
}

describe('RealtimeClient', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('goes live on ready, tracks event ids and resets on reset frames', async () => {
    const transport = fakeTransport()
    const states: RealtimeState[] = []
    const events: string[] = []
    const client = new RealtimeClient({
      url: '/api/v1/scans/s1/stream',
      fetchImpl: transport.fetchImpl,
      jitter: 0,
      backoffMs: [10, 20, 30],
      pollProbeMs: 100,
      onEvent: (frame) => events.push(frame.event),
      onStateChange: (state) => states.push(state),
    })
    client.start()
    await flush()
    expect(states).toContain('connecting')
    expect(transport.attempts).toHaveLength(1)

    const first = transport.attempts[0]!
    // Avoid the abort listener turning the resolved promise into a rejection.
    first.callbacks.onEvent({ event: 'ready', id: 'v1.inst.1', data: {} })
    expect(client.getState()).toBe('live')
    expect(client.getMeta().lastEventId).toBe('v1.inst.1')

    first.callbacks.onEvent({
      event: 'snapshot',
      id: 'v1.inst.2',
      data: { scan_id: 's1' },
    })
    expect(client.getMeta().lastSyncedAt).not.toBeNull()
    expect(client.getMeta().lastEventId).toBe('v1.inst.2')

    first.callbacks.onEvent({ event: 'reset', id: 'v1.inst.3', data: {} })
    expect(client.getState()).toBe('stale')
    expect(client.getMeta().lastEventId).toBeNull()

    first.callbacks.onEvent({ event: 'snapshot', id: 'v1.inst.4', data: {} })
    expect(client.getState()).toBe('live')
    expect(events).toEqual(['ready', 'snapshot', 'reset', 'snapshot'])

    // Reconnect sends Last-Event-ID of the last applied frame.
    first.callbacks.onEvent({
      event: 'changed',
      id: 'v1.inst.5',
      data: { resources: ['stages'] },
    })
    first.resolve()
    await flush()
    await vi.advanceTimersByTimeAsync(10)
    expect(transport.attempts).toHaveLength(2)
    expect(transport.attempts[1]?.lastEventId).toBe('v1.inst.5')
    client.stop()
  })

  it('falls back to polling after three failures and probes again', async () => {
    const transport = fakeTransport()
    const states: RealtimeState[] = []
    let fallback = 0
    const client = new RealtimeClient({
      url: '/stream',
      fetchImpl: transport.fetchImpl,
      jitter: 0,
      backoffMs: [10, 10, 10],
      pollProbeMs: 100,
      onEvent: () => {},
      onFallbackPoll: () => {
        fallback += 1
      },
      onStateChange: (state) => states.push(state),
    })
    client.start()
    await flush()
    expect(transport.attempts).toHaveLength(1)
    transport.attempts[0]!.reject(new Error('network'))
    await flush()
    await vi.advanceTimersByTimeAsync(10)
    await flush()
    expect(transport.attempts).toHaveLength(2)
    transport.attempts[1]!.reject(new Error('network'))
    await flush()
    await vi.advanceTimersByTimeAsync(10)
    await flush()
    expect(transport.attempts).toHaveLength(3)
    transport.attempts[2]!.reject(new Error('network'))
    await flush()
    expect(client.getState()).toBe('polling')
    expect(fallback).toBe(1)

    await vi.advanceTimersByTimeAsync(100)
    await flush()
    expect(transport.attempts).toHaveLength(4)
    transport.attempts[3]!.callbacks.onEvent({
      event: 'ready',
      id: 'v1.inst.1',
      data: {},
    })
    expect(client.getState()).toBe('live')
    expect(states).toContain('polling')
    client.stop()
  })

  it('stops permanently on 403/401 and settles on terminal', async () => {
    const transport = fakeTransport()
    const forbidden = vi.fn()
    const client = new RealtimeClient({
      url: '/stream',
      fetchImpl: transport.fetchImpl,
      jitter: 0,
      onEvent: () => {},
      onForbidden: forbidden,
    })
    client.start()
    await flush()
    transport.attempts[0]!.reject(new StreamHttpError('forbidden', 403))
    await flush()
    expect(client.getState()).toBe('forbidden')
    expect(forbidden).toHaveBeenCalledWith('forbidden')
    await vi.advanceTimersByTimeAsync(30_000)
    expect(transport.attempts).toHaveLength(1)

    const other = fakeTransport()
    const second = new RealtimeClient({
      url: '/stream',
      fetchImpl: other.fetchImpl,
      jitter: 0,
      onEvent: () => {},
    })
    second.start()
    await flush()
    second.settle()
    expect(second.getState()).toBe('settled')
    expect(second.getMeta().lastEventId).toBeNull()
  })

  it('restarts after settle with a clean cursor and resets attempts', async () => {
    const transport = fakeTransport()
    const client = new RealtimeClient({
      url: '/stream',
      fetchImpl: transport.fetchImpl,
      jitter: 0,
      onEvent: () => {},
    })
    client.start()
    await flush()
    transport.attempts[0]!.callbacks.onEvent({
      event: 'terminal',
      id: 'v1.testinst.9',
      data: { status: 'failed' },
    })
    expect(client.getMeta().lastEventId).toBe('v1.testinst.9')
    client.settle()
    expect(client.getState()).toBe('settled')
    expect(client.getMeta().lastEventId).toBe('v1.testinst.9')

    client.restart()
    await flush()
    expect(client.getState()).toBe('connecting')
    expect(transport.attempts).toHaveLength(2)
    expect(transport.attempts[1]?.lastEventId).toBeNull()
    expect(client.getMeta().attempts).toBe(0)
    client.stop()
  })

  it('pauses on hidden and reconnects with a resume callback', async () => {
    const transport = fakeTransport()
    const resumed = vi.fn()
    const client = new RealtimeClient({
      url: '/stream',
      fetchImpl: transport.fetchImpl,
      jitter: 0,
      onEvent: () => {},
      onResume: resumed,
    })
    client.start()
    await flush()
    client.setHidden(true)
    expect(client.getState()).toBe('hidden')
    client.setHidden(false)
    await flush()
    expect(client.getState()).toBe('connecting')
    expect(transport.attempts.length).toBeGreaterThanOrEqual(2)
    expect(resumed).toHaveBeenCalledTimes(1)
    client.stop()
  })
})
