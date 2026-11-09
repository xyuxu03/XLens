import { beforeEach, describe, expect, it, vi } from 'vitest';

const { requestMock } = vi.hoisted(() => ({ requestMock: vi.fn() }));
vi.mock('../request', () => ({ request: requestMock }));

import {
  fetchCreateCustomPolicy,
  fetchDeleteCustomPolicy,
  fetchGetCustomPolicy,
  fetchListCustomPolicies,
  fetchUpdateCustomPolicy
} from './policy';

const body: Api.Policy.CustomPolicyRequest = {
  project_id: 'project-1',
  name: 'careful web',
  preset: 'stealth',
  spec: { capability: { port: { ports: '80,443' } } }
};

describe('custom policy API contracts', () => {
  beforeEach(() => requestMock.mockReset());

  it('scopes list and get requests to the selected project', async () => {
    requestMock.mockResolvedValue({ data: [], error: null });
    await fetchListCustomPolicies({ project_id: 'project-1' });
    await fetchGetCustomPolicy('policy/a b', { project_id: 'project-1' });

    expect(requestMock).toHaveBeenNthCalledWith(1, {
      url: '/policies/custom',
      params: { project_id: 'project-1' }
    });
    expect(requestMock).toHaveBeenNthCalledWith(2, {
      url: '/policies/custom/policy%2Fa%20b',
      params: { project_id: 'project-1' }
    });
  });

  it('posts and puts the exact create/update body, including project_id on update query', async () => {
    requestMock.mockResolvedValue({ data: { id: 'pol_1' }, error: null });
    await fetchCreateCustomPolicy(body);
    await fetchUpdateCustomPolicy('pol_1', body);

    expect(requestMock).toHaveBeenNthCalledWith(1, { url: '/policies/custom', method: 'post', data: body });
    expect(requestMock).toHaveBeenNthCalledWith(2, {
      url: '/policies/custom/pol_1',
      method: 'put',
      params: { project_id: 'project-1' },
      data: body
    });
  });

  it('uses the single-item DELETE endpoint for bulk UI iterations', async () => {
    requestMock.mockResolvedValue({ data: null, error: null });
    await fetchDeleteCustomPolicy('pol_1', { project_id: 'project-1' });
    expect(requestMock).toHaveBeenCalledWith({
      url: '/policies/custom/pol_1',
      method: 'delete',
      params: { project_id: 'project-1' }
    });
  });
});
