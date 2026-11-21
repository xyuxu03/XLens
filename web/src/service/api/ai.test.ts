import { beforeEach, describe, expect, it, vi } from 'vitest';

const { requestMock, authFetchMock } = vi.hoisted(() => ({
  requestMock: vi.fn(),
  authFetchMock: vi.fn()
}));
vi.mock('../request', () => ({
  request: requestMock,
  getAuthorization: vi.fn(),
  authFetch: authFetchMock,
  xlensBaseURL: '/api/v1'
}));

import {
  analyzeAIJS,
  approveAIAction,
  createAIAnalysis,
  createAIAssist,
  fetchAIEndpointCandidates,
  rejectAIAction,
  stopAIAction
} from './ai';

describe('AI workbench API contracts', () => {
  beforeEach(() => requestMock.mockReset());

  it('creates asset insight and bounded assist runs from the selected asset', async () => {
    requestMock.mockResolvedValue({ data: {}, error: null });
    await createAIAnalysis('asset-1');
    await createAIAssist('asset-1');
    expect(requestMock).toHaveBeenNthCalledWith(1, { url: '/ai/runs', method: 'post', data: { asset_id: 'asset-1' } });
    expect(requestMock).toHaveBeenNthCalledWith(2, { url: '/ai/assist/runs', method: 'post', data: { asset_id: 'asset-1' } });
  });

  it('keeps JS evidence in the analyze request and never posts candidates as facts', async () => {
    const payload: Api.AI.JSAnalyzeRequest = {
      project_id: 'project-1',
      base_origin: 'https://example.com',
      sources: [{ url: 'https://example.com/app.js', content: 'fetch("/api/users")' }]
    };
    requestMock.mockResolvedValue({ data: { written: 1 }, error: null });
    await analyzeAIJS(payload);
    expect(requestMock).toHaveBeenCalledWith({ url: '/ai/js/analyze', method: 'post', data: payload });
  });

  it('uses explicit human decisions for assist actions', async () => {
    requestMock.mockResolvedValue({ data: {}, error: null });
    await approveAIAction('action/1');
    await rejectAIAction('action/1');
    await stopAIAction('action/1');
    expect(requestMock).toHaveBeenNthCalledWith(1, { url: '/ai/actions/action%2F1/approve', method: 'post' });
    expect(requestMock).toHaveBeenNthCalledWith(2, { url: '/ai/actions/action%2F1/reject', method: 'post' });
    expect(requestMock).toHaveBeenNthCalledWith(3, { url: '/ai/actions/action%2F1/stop', method: 'post' });
  });

  it('reads the independent candidate page with filters', async () => {
    requestMock.mockResolvedValue({ data: { items: [], total: 0 }, error: null });
    await fetchAIEndpointCandidates({ project_id: 'project-1', promoted: false, limit: 50, offset: 50 });
    expect(requestMock).toHaveBeenCalledWith({
      url: '/ai/endpoint-candidates',
      params: { project_id: 'project-1', promoted: false, limit: 50, offset: 50 }
    });
  });
});
