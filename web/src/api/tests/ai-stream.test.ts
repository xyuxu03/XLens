import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { streamAIChat } from '../ai'
import { clearStoredSession, setStoredSession } from '../auth-session'

/** Wrap raw text chunks as the byte stream returned by fetch. */
function sseResponse(chunks: string[]) {
  const encoder = new TextEncoder()
  let index = 0

  return {
    ok: true,
    status: 200,
    body: {
      getReader: () => ({
        read: async () => {
          if (index >= chunks.length) return { done: true, value: undefined }
          const value = encoder.encode(chunks[index])
          index += 1
          return { done: false, value }
        },
      }),
    },
  } as unknown as Response
}

describe('streamAIChat', () => {
  beforeEach(() => {
    setStoredSession({ accessToken: 'test-token', refreshToken: 'refresh' })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    clearStoredSession()
  })

  it('dispatches every event and returns the done response', async () => {
    const fetchMock = vi.fn(async () =>
      sseResponse([
        'event: tool\ndata: {"type":"tool","tool_call":{"name":"recon_start","args":{},"result":"ok"}}\n\n',
        'event: delta\ndata: {"type":"delta","text":"你"}\n\nevent: delta\ndata: {"type":"delta","text":"好"}\n\n',
        'event: done\ndata: {"type":"done","response":{"answer":"你好","tool_calls":[],"run":{}}}\n\n',
      ])
    )
    vi.stubGlobal('fetch', fetchMock)

    const events: string[] = []
    const result = await streamAIChat(
      { message: 'hi' },
      { onEvent: (event) => events.push(event.type) }
    )

    expect(events).toEqual(['tool', 'delta', 'delta', 'done'])
    expect(result.answer).toBe('你好')

    const [url, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ]
    expect(url).toBe('/api/v1/ai/chat')
    expect(init.method).toBe('POST')
    const headers = new Headers(init.headers)
    expect(headers.get('Accept')).toBe('text/event-stream')
    expect(headers.get('Authorization')).toBe('Bearer test-token')
  })

  it('reassembles events split across network chunks', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        sseResponse([
          'event: delta\ndata: {"type":"delta","te',
          'xt":"断点续传"}\n\nevent: done\ndata: {"type":"done","response":{"answer":"断点续传","tool_calls":[],"run":{}}}\n\n',
        ])
      )
    )

    const texts: string[] = []
    const result = await streamAIChat(
      { message: 'hi' },
      { onEvent: (event) => texts.push(event.text ?? '') }
    )

    expect(texts).toEqual(['断点续传', ''])
    expect(result.answer).toBe('断点续传')
  })

  it('throws the error event message', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        sseResponse([
          'event: error\ndata: {"type":"error","error":"模型不可用"}\n\n',
        ])
      )
    )

    await expect(
      streamAIChat({ message: 'hi' }, { onEvent: () => {} })
    ).rejects.toThrow('模型不可用')
  })

  it('rejects a stream that ends without a done event', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        sseResponse(['event: delta\ndata: {"type":"delta","text":"半"}\n\n'])
      )
    )

    await expect(
      streamAIChat({ message: 'hi' }, { onEvent: () => {} })
    ).rejects.toThrow('对话流意外结束')
  })

  it('forwards the caller AbortSignal to fetch', async () => {
    const fetchMock = vi.fn(async () =>
      sseResponse([
        'event: done\ndata: {"type":"done","response":{"answer":"ok","tool_calls":[],"run":{}}}\n\n',
      ])
    )
    vi.stubGlobal('fetch', fetchMock)
    const controller = new AbortController()

    await streamAIChat(
      { message: 'hi' },
      { onEvent: () => {}, signal: controller.signal }
    )

    const [, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    expect(init.signal).toBe(controller.signal)
  })
})
