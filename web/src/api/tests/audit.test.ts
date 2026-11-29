import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { deleteAuditLogs, fetchAuditLogs } from '../audit'
import { clearStoredSession } from '../auth-session'
import { restoreNetworkMock, useNetworkMock } from './network'

describe('audit log API', () => {
  beforeEach(() => {
    clearStoredSession()
  })

  afterEach(() => {
    restoreNetworkMock()
    clearStoredSession()
  })

  it('loads the paginated envelope', async () => {
    const calls = useNetworkMock(() => ({
      data: { items: [], total: 0 },
    }))

    await fetchAuditLogs({ action: 'login_success', limit: 50, offset: 100 })

    expect(calls[0]).toMatchObject({
      url: '/audit-logs',
      params: {
        action: 'login_success',
        limit: 50,
        offset: 100,
        with_total: 1,
      },
    })
  })

  it('deletes only the selected IDs', async () => {
    const calls = useNetworkMock(() => ({ data: { deleted: 2 } }))

    await deleteAuditLogs(['audit-1', 'audit-2'])

    expect(calls[0]).toMatchObject({
      url: '/audit-logs/delete',
      method: 'post',
      data: { ids: ['audit-1', 'audit-2'] },
    })
  })
})
