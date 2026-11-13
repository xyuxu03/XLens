import { beforeEach, describe, expect, it, vi } from 'vitest';

const { requestMock } = vi.hoisted(() => ({ requestMock: vi.fn() }));
vi.mock('../request', () => ({ request: requestMock }));

import { createAIChat, fetchAIConfig, testAIConfig, updateAIConfig } from './ai';

describe('AI API contracts', () => {
  beforeEach(() => {
    requestMock.mockReset();
    requestMock.mockResolvedValue({ data: null, error: null });
  });

  it('keeps model configuration on the AI namespace', async () => {
    const config: Api.AI.Config = {
      enabled: true,
      provider: 'openai',
      base_url: 'http://127.0.0.1:11434/v1',
      model: 'test-model',
      timeout_seconds: 60,
      max_output_tokens: 2048,
      persona: '你叫小鲸，自称小鲸，句尾带波浪号～'
    };
    await fetchAIConfig();
    await updateAIConfig(config);
    await testAIConfig();

    expect(requestMock).toHaveBeenNthCalledWith(1, { url: '/ai/config' });
    expect(requestMock).toHaveBeenNthCalledWith(2, { url: '/ai/config', method: 'put', data: config });
    expect(requestMock).toHaveBeenNthCalledWith(3, { url: '/ai/config/test', method: 'post' });
  });

  it('posts chat messages with project binding and history', async () => {
    const payload: Api.AI.ChatRequest = {
      project_id: 'p1',
      message: '扫一下 example.com',
      history: [{ role: 'user', content: 'hi' }]
    };
    await createAIChat(payload);
    expect(requestMock).toHaveBeenCalledWith({ url: '/ai/chat', method: 'post', data: payload });
  });
});
