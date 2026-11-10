import { beforeEach, describe, expect, it, vi } from 'vitest';

const { requestMock } = vi.hoisted(() => ({ requestMock: vi.fn() }));
vi.mock('../request', () => ({ request: requestMock }));

import {
  createAIAssistRun,
  createAIRun,
  decideAIAction,
  fetchAIActions,
  fetchAIConfig,
  fetchAIInsights,
  fetchAIRuns,
  stopAIAction,
  testAIConfig,
  updateAIConfig
} from './ai';

describe('AI API contracts', () => {
  beforeEach(() => {
    requestMock.mockReset();
    requestMock.mockResolvedValue({ data: null, error: null });
  });

  it('creates a read-only evidence analysis for one existing asset', async () => {
    await createAIRun('asset-1');
    expect(requestMock).toHaveBeenCalledWith({
      url: '/ai/runs',
      method: 'post',
      data: { asset_id: 'asset-1' }
    });
  });

  it('keeps model configuration on the AI namespace', async () => {
    const config: Api.AI.Config = {
      enabled: true,
      provider: 'openai',
      base_url: 'http://127.0.0.1:11434/v1',
      model: 'test-model',
      timeout_seconds: 60,
      max_output_tokens: 2048
    };
    await fetchAIConfig();
    await updateAIConfig(config);
    await testAIConfig();

    expect(requestMock).toHaveBeenNthCalledWith(1, { url: '/ai/config' });
    expect(requestMock).toHaveBeenNthCalledWith(2, { url: '/ai/config', method: 'put', data: config });
    expect(requestMock).toHaveBeenNthCalledWith(3, { url: '/ai/config/test', method: 'post' });
  });

  it('filters runs and insights by project', async () => {
    await fetchAIRuns({ project_id: 'p1', limit: 20 });
    await fetchAIInsights({ project_id: 'p1', limit: 20 });
    expect(requestMock).toHaveBeenNthCalledWith(1, { url: '/ai/runs', params: { project_id: 'p1', limit: 20 } });
    expect(requestMock).toHaveBeenNthCalledWith(2, { url: '/ai/insights', params: { project_id: 'p1', limit: 20 } });
  });

  it('keeps assist execution behind structured approval endpoints', async () => {
    await createAIAssistRun('asset-1');
    await fetchAIActions({ run_id: 'run-1', limit: 10 });
    await decideAIAction('action-1', true);
    await decideAIAction('action-2', false);
    await stopAIAction('action-1');

    expect(requestMock).toHaveBeenNthCalledWith(1, {
      url: '/ai/assist/runs',
      method: 'post',
      data: { asset_id: 'asset-1' }
    });
    expect(requestMock).toHaveBeenNthCalledWith(2, { url: '/ai/actions', params: { run_id: 'run-1', limit: 10 } });
    expect(requestMock).toHaveBeenNthCalledWith(3, { url: '/ai/actions/action-1/approve', method: 'post' });
    expect(requestMock).toHaveBeenNthCalledWith(4, { url: '/ai/actions/action-2/reject', method: 'post' });
    expect(requestMock).toHaveBeenNthCalledWith(5, { url: '/ai/actions/action-1/stop', method: 'post' });
  });
});
