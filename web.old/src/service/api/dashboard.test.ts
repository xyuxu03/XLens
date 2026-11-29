import { beforeEach, describe, expect, it, vi } from 'vitest';

const { requestMock } = vi.hoisted(() => ({ requestMock: vi.fn() }));
vi.mock('../request', () => ({ request: requestMock }));

import { fetchDashboardLatestEvents, fetchDashboardOverview, fetchDashboardRecentEvents } from './dashboard';

describe('dashboard API contracts', () => {
  beforeEach(() => {
    requestMock.mockReset();
    requestMock.mockResolvedValue({ data: null, error: null });
  });

  it('requests the full overview with project and trend window', async () => {
    await fetchDashboardOverview({ project_id: 'project-1', days: 30 });

    expect(requestMock).toHaveBeenCalledWith({
      url: '/dashboard/overview',
      params: { project_id: 'project-1', days: 30 }
    });
  });

  it('uses exclusive backwards and forwards event cursors', async () => {
    await fetchDashboardRecentEvents({ before_seq: 42, limit: 20, type: 'asset_discovered' });
    await fetchDashboardLatestEvents({ since_seq: 42, limit: 100, type: 'scan_failed' });

    expect(requestMock).toHaveBeenNthCalledWith(1, {
      url: '/events',
      params: { before_seq: 42, limit: 20, type: 'asset_discovered' }
    });
    expect(requestMock).toHaveBeenNthCalledWith(2, {
      url: '/events',
      params: { since_seq: 42, limit: 100, type: 'scan_failed' }
    });
  });
});
