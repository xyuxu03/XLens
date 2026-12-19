/**
 * Incremental Server-Sent Events frame parser.
 *
 * The WHATWG SSE format is line-oriented: a blank line dispatches the current
 * event, one leading colon marks a comment (heartbeat), multiple `data:` lines
 * are joined with `\n`, and CRLF / LF / CR are all valid line endings. Chunks
 * can split a UTF-8 code point, a CRLF pair, or a single field at any byte, so
 * the parser keeps its buffer across pushes.
 */

export type SseFrame = {
  event: string
  data: string
  id?: string
  retry?: number
}

export type SseParseErrorCode =
  | 'frame-too-large'
  | 'invalid-field'
  | 'invalid-retry'

export interface SseParserOptions {
  /** Maximum buffered frame size in UTF-16 code units. Defaults to 1 MiB. */
  maxFrameChars?: number
  onFrame: (frame: SseFrame) => void
  /** Heartbeats/comments are reported separately from business frames. */
  onComment?: (comment: string) => void
  onActivity?: () => void
  onError?: (code: SseParseErrorCode, detail: string) => void
}

const DEFAULT_MAX_FRAME_CHARS = 1024 * 1024

function nextLineEnding(
  buffer: string,
  from: number
): { index: number; length: number } | null {
  for (let i = from; i < buffer.length; i += 1) {
    const char = buffer[i]
    if (char === '\n') return { index: i, length: 1 }
    if (char === '\r') {
      // Wait for the next chunk to know whether this is CRLF.
      if (i === buffer.length - 1) return null
      return { index: i, length: buffer[i + 1] === '\n' ? 2 : 1 }
    }
  }
  return null
}

export function createSseParser(options: SseParserOptions) {
  const maxFrameChars = options.maxFrameChars ?? DEFAULT_MAX_FRAME_CHARS
  let buffer = ''
  let started = false
  let eventName = ''
  let dataLines: string[] = []
  let eventId: string | undefined
  let retry: number | undefined
  let sawField = false
  let droppedOversized = false

  function resetEvent() {
    eventName = ''
    dataLines = []
    retry = undefined
    sawField = false
  }

  function dispatch() {
    if (!sawField) return
    const frame: SseFrame = {
      event: eventName || 'message',
      data: dataLines.join('\n'),
    }
    if (eventId !== undefined) frame.id = eventId
    if (retry !== undefined) frame.retry = retry
    resetEvent()
    if (frame.event === 'message' && frame.data === '') return
    options.onFrame(frame)
  }

  function processLine(rawLine: string) {
    options.onActivity?.()
    if (rawLine === '') {
      if (droppedOversized) {
        droppedOversized = false
        resetEvent()
        return
      }
      dispatch()
      return
    }
    if (droppedOversized) return
    if (rawLine.startsWith(':')) {
      options.onComment?.(rawLine.slice(1).trimStart())
      return
    }
    const colon = rawLine.indexOf(':')
    const field = colon === -1 ? rawLine : rawLine.slice(0, colon)
    let value = colon === -1 ? '' : rawLine.slice(colon + 1)
    if (value.startsWith(' ')) value = value.slice(1)
    switch (field) {
      case 'event':
        eventName = value
        sawField = true
        break
      case 'data':
        dataLines.push(value)
        sawField = true
        break
      case 'id':
        // Per spec an id containing NUL is ignored.
        if (!value.includes('\0')) {
          eventId = value
          sawField = true
        }
        break
      case 'retry':
        if (/^\d+$/.test(value)) {
          retry = Number(value)
          sawField = true
        } else {
          options.onError?.('invalid-retry', value)
        }
        break
      default:
        // Unknown fields are ignored for forward compatibility.
        break
    }
  }

  function push(chunk: string) {
    if (!chunk) return
    if (!started) {
      started = true
      if (chunk.charCodeAt(0) === 0xfeff) chunk = chunk.slice(1)
    }
    buffer += chunk
    if (buffer.length > maxFrameChars && !droppedOversized) {
      // An unterminated frame exceeded the hard cap. Drop its lines until the
      // next blank line so the stream can recover without unbounded memory
      // growth.
      options.onError?.('frame-too-large', `buffer exceeded ${maxFrameChars}`)
      droppedOversized = true
    }

    for (;;) {
      const ending = nextLineEnding(buffer, 0)
      if (!ending) break
      const line = buffer.slice(0, ending.index)
      buffer = buffer.slice(ending.index + ending.length)
      processLine(line)
    }
    if (droppedOversized && buffer.length > maxFrameChars) buffer = ''
  }

  function end() {
    // Flush a final unterminated line as the last event, if any data remains.
    if (buffer) {
      const line = buffer.endsWith('\r') ? buffer.slice(0, -1) : buffer
      buffer = ''
      if (!droppedOversized) processLine(line)
    }
    if (!droppedOversized) dispatch()
    resetEvent()
    droppedOversized = false
  }

  return { push, end }
}

/**
 * Convenience wrapper that turns a fetch Response body into SSE frames. UTF-8
 * byte boundaries are handled by the streaming TextDecoder, not by slicing
 * the decoded string.
 */
export async function readSseBody(
  body: ReadableStream<Uint8Array>,
  options: SseParserOptions
): Promise<void> {
  const parser = createSseParser(options)
  const decoder = new TextDecoder('utf-8')
  const reader = body.getReader()
  try {
    for (;;) {
      const { value, done } = await reader.read()
      if (done) break
      if (value) parser.push(decoder.decode(value, { stream: true }))
    }
  } finally {
    try {
      reader.releaseLock()
    } catch {
      // ignore release errors from already-cancelled streams
    }
  }
  const tail = decoder.decode()
  if (tail) parser.push(tail)
  parser.end()
}
