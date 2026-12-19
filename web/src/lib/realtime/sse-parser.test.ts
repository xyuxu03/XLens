import { describe, expect, it, vi } from 'vitest'
import { createSseParser, readSseBody, type SseFrame } from './sse-parser'

function collect() {
  const frames: SseFrame[] = []
  const comments: string[] = []
  const errors: Array<{ code: string; detail: string }> = []
  const parser = createSseParser({
    onFrame: (frame) => frames.push(frame),
    onComment: (comment) => comments.push(comment),
    onError: (code, detail) => errors.push({ code, detail }),
  })
  return { parser, frames, comments, errors }
}

describe('SSE frame parser', () => {
  it('parses fields, multi-line data and comments across arbitrary chunks', () => {
    const { parser, frames, comments } = collect()
    const raw =
      ': heartbeat\r\n\r\n' +
      'id: v1.demo.41\r\nevent: snapshot\r\ndata: {"v":1,\r\ndata: "status":"running"}\r\n\r\n' +
      'event: changed\nid: 42\ndata: {"resources":["stages"]}\n\n'
    // split inside CRLF, field, and JSON
    for (const chunk of [
      raw.slice(0, 3),
      raw.slice(3, 18),
      raw.slice(18, 67),
      raw.slice(67),
    ]) {
      parser.push(chunk)
    }
    expect(comments).toEqual(['heartbeat'])
    expect(frames).toEqual([
      {
        event: 'snapshot',
        id: 'v1.demo.41',
        data: '{"v":1,\n"status":"running"}',
      },
      { event: 'changed', id: '42', data: '{"resources":["stages"]}' },
    ])
  })

  it('handles CR-only line endings, retry, unknown fields and BOM', () => {
    const { parser, frames } = collect()
    parser.push('\ufeffretry: 1500\runknown: x\r\nevent: ready\rdata: ok\r\r')
    parser.end()
    expect(frames).toEqual([{ event: 'ready', data: 'ok', retry: 1500 }])
  })

  it('ignores malformed retry and NUL ids, and skips empty data frames', () => {
    const { parser, frames, errors } = collect()
    parser.push('retry: nope\n\nid: a\0b\ndata: x\n\n')
    expect(frames).toEqual([{ event: 'message', data: 'x' }])
    expect(frames[0]?.id).toBeUndefined()
    expect(errors[0]?.code).toBe('invalid-retry')
    parser.push('event: ping\ndata: 1\n\n')
    expect(frames[1]?.event).toBe('ping')
  })

  it('caps oversized frames and recovers at the next blank line', () => {
    const frames: SseFrame[] = []
    const errors: string[] = []
    const parser = createSseParser({
      maxFrameChars: 25,
      onFrame: (frame) => frames.push(frame),
      onError: (code) => errors.push(code),
    })
    parser.push('data: 012345678901234567890123456789\n\n')
    parser.push('event: ok\ndata: 1\n\n')
    expect(errors).toEqual(['frame-too-large'])
    expect(frames).toEqual([{ event: 'ok', data: '1' }])
  })

  it('handles a final unterminated frame on end()', () => {
    const { parser, frames } = collect()
    parser.push('event: last\ndata: hello')
    parser.end()
    expect(frames).toEqual([{ event: 'last', data: 'hello' }])
  })

  it('decodes split UTF-8 code points from a byte stream', async () => {
    const encoder = new TextEncoder()
    const bytes = encoder.encode('event: log\ndata: 中文\n\n')
    // cut inside the multi-byte Chinese character
    const cut = bytes.indexOf(0xe4) + 1
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(bytes.slice(0, cut))
        controller.enqueue(bytes.slice(cut))
        controller.close()
      },
    })
    const onFrame = vi.fn()
    await readSseBody(stream, { onFrame })
    expect(onFrame).toHaveBeenCalledWith({ event: 'log', data: '中文' })
  })
})
