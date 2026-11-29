import { beforeEach, describe, expect, it, vi } from 'vitest';

const { requestMock } = vi.hoisted(() => ({ requestMock: vi.fn() }));
vi.mock('../request', () => ({ request: requestMock }));

import { fetchAllAssets } from './asset';

describe('asset API contracts', () => {
  beforeEach(() => {
    requestMock.mockReset();
  });

  it('iterates every page for a complete export', async () => {
    const firstPage = Array.from({ length: 1000 }, (_, index) => ({ id: `asset-${index}` }));
    requestMock
      .mockResolvedValueOnce({ data: { items: firstPage, total: 1002, limit: 1000, offset: 0 }, error: null })
      .mockResolvedValueOnce({
        data: { items: [{ id: 'asset-1000' }, { id: 'asset-1001' }], total: 1002, limit: 1000, offset: 1000 },
        error: null
      });

    const result = await fetchAllAssets({ project_id: 'project-1', search: 'example' });

    expect(result.error).toBeNull();
    expect(result.data).toHaveLength(1002);
    expect(requestMock).toHaveBeenCalledTimes(2);
    expect(requestMock).toHaveBeenNthCalledWith(1, {
      url: '/assets',
      params: { project_id: 'project-1', search: 'example', limit: 1000, offset: 0, with_total: 1 }
    });
    expect(requestMock).toHaveBeenNthCalledWith(2, {
      url: '/assets',
      params: { project_id: 'project-1', search: 'example', limit: 1000, offset: 1000, with_total: 1 }
    });
  });

  it('stops and returns a page error instead of exporting partial data', async () => {
    const error = new Error('request failed');
    requestMock.mockResolvedValue({ data: null, error });

    const result = await fetchAllAssets();

    expect(result).toEqual({ data: null, error });
    expect(requestMock).toHaveBeenCalledTimes(1);
  });
});
