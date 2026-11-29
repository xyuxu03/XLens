import { beforeEach, describe, expect, it, vi } from 'vitest';

const { requestMock } = vi.hoisted(() => ({ requestMock: vi.fn() }));
vi.mock('../request', () => ({ request: requestMock }));

import { fetchBatchScans, fetchCreateScan, fetchListScansPaged } from './scan';

describe('scan API contracts', () => {
  beforeEach(() => {
    requestMock.mockReset();
  });

  it('posts batch actions without collapsing per-item failures', async () => {
    const response = {
      succeeded: 1,
      failed: 1,
      items: [
        { id: 'scan-1', ok: true },
        { id: 'scan-2', ok: false, error: 'invalid state' }
      ]
    };
    requestMock.mockResolvedValue({ data: response, error: null });

    const result = await fetchBatchScans({ action: 'pause', ids: ['scan-1', 'scan-2'], mode: 'drain' });

    expect(requestMock).toHaveBeenCalledWith({
      url: '/scans/batch',
      method: 'post',
      data: { action: 'pause', ids: ['scan-1', 'scan-2'], mode: 'drain' }
    });
    expect(result.data).toEqual(response);
    expect(result.data?.items[1]?.error).toBe('invalid state');
  });

  it('passes task search and strategy filters to the backend', async () => {
    requestMock.mockResolvedValue({ data: { items: [], total: 0, offset: 0, limit: 50 }, error: null });

    await fetchListScansPaged({ search: 'api.example.com', strategy: 'web', limit: 50, offset: 100 });

    expect(requestMock).toHaveBeenCalledWith({
      url: '/scans',
      params: { search: 'api.example.com', strategy: 'web', limit: 50, offset: 100, with_total: '1' }
    });
  });

  it('sends an existing-asset query with vulnerability_scan', async () => {
    requestMock.mockResolvedValue({ data: { requires_confirmation: false }, error: null });
    const payload: Api.Scan.CreateScanRequest = {
      project_id: 'project-1',
      targets: [],
      pipeline: 'vulnerability_scan',
      asset_query: {
        types: ['url', 'endpoint'],
        status_codes: [200, 301],
        auth_required: true,
        attrs: { title: 'admin' },
        since: '2026-11-03T12:00:00.000Z'
      }
    };

    await fetchCreateScan(payload);
    expect(requestMock).toHaveBeenCalledWith({ url: '/scans', method: 'post', data: payload });
  });
});
