import { beforeEach, describe, expect, it, vi } from 'vitest';

const { requestMock } = vi.hoisted(() => ({ requestMock: vi.fn() }));
vi.mock('../request', () => ({ request: requestMock, xlensBaseURL: '/api/v1' }));
vi.mock('../request/shared', () => ({ getAuthorization: () => null }));

import { fetchNucleiSyncStatus, fetchSyncNucleiTemplates } from './rules';

describe('Nuclei background sync API', () => {
  beforeEach(() => {
    requestMock.mockReset();
    requestMock.mockResolvedValue({ data: null, error: null });
  });

  it('starts a background job without a ten-minute request timeout', async () => {
    await fetchSyncNucleiTemplates();
    await fetchSyncNucleiTemplates('https://mirror.example/templates.zip');

    expect(requestMock).toHaveBeenNthCalledWith(1, {
      url: '/rules/nuclei/sync',
      method: 'post',
      data: undefined
    });
    expect(requestMock).toHaveBeenNthCalledWith(2, {
      url: '/rules/nuclei/sync',
      method: 'post',
      data: { source_url: 'https://mirror.example/templates.zip' }
    });
  });

  it('reads job state independently from the start request', async () => {
    await fetchNucleiSyncStatus();
    expect(requestMock).toHaveBeenCalledWith({ url: '/rules/nuclei/sync' });
  });
});
