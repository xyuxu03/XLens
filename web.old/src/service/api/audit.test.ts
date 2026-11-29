import { beforeEach, describe, expect, it, vi } from 'vitest';

const { requestMock } = vi.hoisted(() => ({ requestMock: vi.fn() }));
vi.mock('../request', () => ({ request: requestMock }));

import { deleteAuditLogs, fetchAuditLogs } from './audit';

describe('audit log API', () => {
  beforeEach(() => {
    requestMock.mockReset();
    requestMock.mockResolvedValue({ data: null, error: null });
  });

  it('loads the paginated envelope', async () => {
    await fetchAuditLogs({ action: 'login_success', limit: 50, offset: 100 });
    expect(requestMock).toHaveBeenCalledWith({
      url: '/audit-logs',
      params: { action: 'login_success', limit: 50, offset: 100, with_total: 1 }
    });
  });

  it('deletes only the selected IDs', async () => {
    await deleteAuditLogs(['audit-1', 'audit-2']);
    expect(requestMock).toHaveBeenCalledWith({
      url: '/audit-logs/delete',
      method: 'post',
      data: { ids: ['audit-1', 'audit-2'] }
    });
  });
});
