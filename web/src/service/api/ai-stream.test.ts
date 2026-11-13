import { beforeEach, describe, expect, it, vi } from 'vitest';

const { requestMock, getAuthorizationMock } = vi.hoisted(() => ({
  requestMock: vi.fn(),
  getAuthorizationMock: vi.fn(() => 'Bearer test-token')
}));

vi.mock('../request', () => ({
  request: requestMock,
  getAuthorization: getAuthorizationMock,
  xlensBaseURL: 'http://backend.test/api/v1'
}));

import { streamAIChat } from './ai';

/** 把若干原始分片包成 fetch 的响应体（TextDecoder 需要字节）。 */
function sseResponse(chunks: string[]) {
  const encoder = new TextEncoder();
  let index = 0;
  return {
    ok: true,
    status: 200,
    body: {
      getReader: () => ({
        read: async () => {
          if (index >= chunks.length) return { done: true, value: undefined };
          const value = encoder.encode(chunks[index]);
          index += 1;
          return { done: false, value };
        }
      })
    }
  } as unknown as Response;
}

describe('streamAIChat', () => {
  beforeEach(() => {
    vi.unstubAllGlobals();
    getAuthorizationMock.mockReturnValue('Bearer test-token');
  });

  it('dispatches every event and returns the done response', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      sseResponse([
        'event: tool\ndata: {"type":"tool","tool_call":{"name":"recon_start","args":{},"result":"ok"}}\n\n',
        'event: delta\ndata: {"type":"delta","text":"你"}\n\nevent: delta\ndata: {"type":"delta","text":"好"}\n\n',
        'event: done\ndata: {"type":"done","response":{"answer":"你好","tool_calls":[],"run":{}}}\n\n'
      ])
    );
    vi.stubGlobal('fetch', fetchMock);

    const events: string[] = [];
    const result = await streamAIChat({ message: 'hi' }, { onEvent: event => events.push(event.type) });

    expect(events).toEqual(['tool', 'delta', 'delta', 'done']);
    expect(result.answer).toBe('你好');
    expect(fetchMock).toHaveBeenCalledWith(
      'http://backend.test/api/v1/ai/chat',
      expect.objectContaining({
        method: 'POST',
        headers: expect.objectContaining({ Accept: 'text/event-stream', Authorization: 'Bearer test-token' })
      })
    );
  });

  it('reassembles events split across network chunks', async () => {
    // 一个事件被拆到两个 TCP 分片里，解析器必须等齐再分发。
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        sseResponse([
          'event: delta\ndata: {"type":"delta","te',
          'xt":"断点续传"}\n\nevent: done\ndata: {"type":"done","response":{"answer":"断点续传","tool_calls":[],"run":{}}}\n\n'
        ])
      )
    );

    const texts: string[] = [];
    const result = await streamAIChat({ message: 'hi' }, { onEvent: event => texts.push(event.text ?? '') });

    expect(texts).toEqual(['断点续传', '']);
    expect(result.answer).toBe('断点续传');
  });

  it('throws the error event message', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(sseResponse(['event: error\ndata: {"type":"error","error":"模型不可用"}\n\n']))
    );

    await expect(streamAIChat({ message: 'hi' }, { onEvent: () => {} })).rejects.toThrow('模型不可用');
  });

  it('rejects a stream that ends without a done event', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(sseResponse(['event: delta\ndata: {"type":"delta","text":"半"}\n\n'])));

    await expect(streamAIChat({ message: 'hi' }, { onEvent: () => {} })).rejects.toThrow('对话流意外结束');
  });
});
