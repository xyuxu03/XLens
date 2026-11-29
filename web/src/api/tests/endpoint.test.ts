import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { fetchAIEndpointCandidates } from '../ai'
import { clearStoredSession } from '../auth-session'
import {
  fetchAllEndpoints,
  fetchGetEndpoint,
  fetchListAPIs,
  fetchListEndpointsPaged,
  fetchWebAppAPIs,
} from '../endpoint'
import { restoreNetworkMock, useNetworkMock } from './network'

function makeEndpoint(index: number): Api.Endpoint.Endpoint {
  return {
    id: `endpoint-${index}`,
    project_id: 'project-1',
    method: 'GET',
    url: `http://example.com/${index}`,
    source: 'katana',
    confidence: 'candidate',
    first_seen: '2026-11-29T08:00:00Z',
    last_seen: '2026-11-29T08:00:00Z',
  }
}

describe('endpoint API contracts', () => {
  beforeEach(() => {
    clearStoredSession()
  })

  afterEach(() => {
    restoreNetworkMock()
    clearStoredSession()
  })

  it('requests a paged endpoint list with filters', async () => {
    const page: Api.Endpoint.EndpointsPage = {
      items: [],
      total: 0,
      limit: 20,
      offset: 40,
    }
    const calls = useNetworkMock(() => ({ data: page }))

    const result = await fetchListEndpointsPaged({
      project_id: 'project-1',
      method: 'POST',
      search: '/api',
      source: 'js',
      status: 403,
      auth_required: true,
      limit: 20,
      offset: 40,
    })

    expect(calls[0]).toMatchObject({
      url: '/endpoints',
      params: {
        project_id: 'project-1',
        method: 'POST',
        search: '/api',
        source: 'js',
        status: 403,
        auth_required: true,
        limit: 20,
        offset: 40,
        with_total: 1,
      },
    })
    expect(result).toEqual(page)
  })

  it('iterates every page for a complete export', async () => {
    const firstPage = Array.from({ length: 1000 }, (_, index) =>
      makeEndpoint(index)
    )
    let call = 0
    const calls = useNetworkMock(() => {
      call += 1
      return {
        data:
          call === 1
            ? { items: firstPage, total: 1002, limit: 1000, offset: 0 }
            : {
                items: [makeEndpoint(1000), makeEndpoint(1001)],
                total: 1002,
                limit: 1000,
                offset: 1000,
              },
      }
    })

    const endpoints = await fetchAllEndpoints({ project_id: 'project-1' })

    expect(endpoints).toHaveLength(1002)
    expect(calls).toHaveLength(2)
    expect(calls[1]).toMatchObject({
      params: { project_id: 'project-1', limit: 1000, offset: 1000 },
    })
  })

  it('fetches one endpoint by id', async () => {
    const calls = useNetworkMock(() => ({ data: makeEndpoint(1) }))

    await fetchGetEndpoint('endpoint-1')

    expect(calls[0]).toMatchObject({ url: '/endpoints/endpoint-1' })
  })

  it('fetches the authoritative API inventory', async () => {
    const calls = useNetworkMock(() => ({ data: [] }))

    await fetchListAPIs({ project_id: 'project-1', limit: 50 })

    expect(calls[0]).toMatchObject({
      url: '/apis',
      params: { project_id: 'project-1', limit: 50 },
    })
  })

  it('fetches endpoints for one webapp origin', async () => {
    const calls = useNetworkMock(() => ({ data: [] }))

    await fetchWebAppAPIs({
      project_id: 'project-1',
      origin: 'http://example.com',
    })

    expect(calls[0]).toMatchObject({
      url: '/webapp-apis',
      params: { project_id: 'project-1', origin: 'http://example.com' },
    })
  })

  it('fetches AI endpoint candidates', async () => {
    const page: Api.AI.Page<Api.AI.EndpointCandidate> = {
      items: [],
      total: 0,
      offset: 0,
      limit: 20,
      has_more: false,
    }
    const calls = useNetworkMock(() => ({ data: page }))

    await fetchAIEndpointCandidates({ project_id: 'project-1', limit: 20 })

    expect(calls[0]).toMatchObject({
      url: '/ai/endpoint-candidates',
      params: { project_id: 'project-1', limit: 20 },
    })
  })
})
