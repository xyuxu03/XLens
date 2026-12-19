import { beforeEach, describe, expect, it, vi } from 'vitest'
import { StreamHttpError, connectSse } from './stream'

const authFetchMock = vi.hoisted(() => vi.fn())

vi.mock('./auth-fetch', () => ({ authFetch: authFetchMock }))

function streamResponse(chunks: string[], contentType = 'text/event-stream') {
  const encoder = new TextEncoder()
  return new Response(
    new ReadableStream<Uint8Array>({
      start(controller) {
        for (const chunk of chunks) controller.enqueue(encoder.encode(chunk))
        controller.close()
      },
    }),
    {
      status: 200,
      headers: { 'Content-Type': contentType },
    }
  )
}

describe('connectSse', () => {
  beforeEach(() => {
    authFetchMock.mockReset()
  })

  it('sends auth headers and parses multi-line frames and comments', async () => {
    authFetchMock.mockResolvedValue(
      streamResponse([
        ': heartbeat\n\n',
        'id: v1.inst.1\nevent: ready\ndata: {"stream_version":1}\n\n',
        'id: v1.inst.2\nevent: changed\ndata: {"resources":\n',
        'data: ["stages"]}\n\n',
      ])
    )
    const events: Array<{ event: string; id?: string; data: unknown }> = []
    const comments: string[] = []
    await connectSse('/api/v1/scans/s1/stream', {
      signal: new AbortController().signal,
      lastEventId: 'v1.inst.0',
      callbacks: {
        onEvent: (frame) => events.push(frame),
        onActivity: () => comments.push('activity'),
      },
    })
    expect(authFetchMock).toHaveBeenCalledOnce()
    const [url, init] = authFetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/v1/scans/s1/stream')
    const headers = init.headers as Headers
    expect(headers.get('Accept')).toBe('text/event-stream')
    expect(headers.get('Last-Event-ID')).toBe('v1.inst.0')
    expect(events).toEqual([
      { event: 'ready', id: 'v1.inst.1', data: { stream_version: 1 } },
      {
        event: 'changed',
        id: 'v1.inst.2',
        data: { resources: ['stages'] },
      },
    ])
    expect(comments.length).toBeGreaterThan(0)
  })

  it('reports malformed JSON without crashing the stream', async () => {
    authFetchMock.mockResolvedValue(
      streamResponse([
        'id: 1\nevent: snapshot\ndata: not-json\n\n',
        'id: 2\nevent: changed\ndata: {"resources":[]}\n\n',
      ])
    )
    const events: string[] = []
    const malformed: string[] = []
    await connectSse('/stream', {
      signal: new AbortController().signal,
      callbacks: {
        onEvent: (frame) => events.push(frame.event),
        onMalformed: (reason) => malformed.push(reason),
      },
    })
    expect(events).toEqual(['changed'])
    expect(malformed[0]).toContain('invalid JSON')
  })

  it('rejects HTML proxy responses and HTTP failures with retry-after', async () => {
    authFetchMock.mockResolvedValueOnce(
      streamResponse(['<html>buffer</html>'], 'text/html')
    )
    await expect(
      connectSse('/stream', {
        signal: new AbortController().signal,
        callbacks: { onEvent: () => {} },
      })
    ).rejects.toMatchObject({ status: 200 })

    authFetchMock.mockResolvedValueOnce(
      new Response('slow down', {
        status: 429,
        headers: { 'Retry-After': '7' },
      })
    )
    await expect(
      connectSse('/stream', {
        signal: new AbortController().signal,
        callbacks: { onEvent: () => {} },
      })
    ).rejects.toMatchObject({ status: 429, retryAfterMs: 7000 })
    await expect(
      Promise.reject(new StreamHttpError('x', 403))
    ).rejects.toMatchObject({ status: 403 })
  })
})
