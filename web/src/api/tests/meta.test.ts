import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { clearStoredSession } from '../auth-session'
import { fetchGetProfile } from '../meta'
import { restoreNetworkMock, useNetworkMock } from './network'

describe('profile API contracts', () => {
  beforeEach(() => {
    clearStoredSession()
  })

  afterEach(() => {
    restoreNetworkMock()
    clearStoredSession()
  })

  it.each([
    ['domain', 'root'],
    ['ip', 'ip'],
    ['cidr', 'cidr'],
    ['webapp', 'origin'],
    ['service', 'service'],
  ] as const)('maps profile kind %s to the %s param', async (kind, param) => {
    const calls = useNetworkMock(() => ({
      data: { subject: 'example.com' },
    }))

    await fetchGetProfile(kind, 'example.com', 'project-1', 10)

    expect(calls[0]).toMatchObject({
      url: `/profiles/${kind}`,
      params: {
        [param]: 'example.com',
        project_id: 'project-1',
        limit: 10,
      },
    })
  })
})
