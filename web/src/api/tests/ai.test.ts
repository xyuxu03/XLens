import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import {
  analyzeAIJS,
  approveAIAction,
  createAIAnalysis,
  createAIAssist,
  fetchAIEndpointCandidates,
  rejectAIAction,
  stopAIAction,
} from '../ai'
import { clearStoredSession } from '../auth-session'
import { restoreNetworkMock, useNetworkMock } from './network'

describe('AI workbench API contracts', () => {
  beforeEach(() => {
    clearStoredSession()
  })

  afterEach(() => {
    restoreNetworkMock()
    clearStoredSession()
  })

  it('creates asset insight and bounded assist runs from the selected asset', async () => {
    const calls = useNetworkMock(() => ({ data: {} }))

    await createAIAnalysis('asset-1')
    await createAIAssist('asset-1')

    expect(calls[0]).toMatchObject({
      url: '/ai/runs',
      method: 'post',
      data: { asset_id: 'asset-1' },
    })
    expect(calls[1]).toMatchObject({
      url: '/ai/assist/runs',
      method: 'post',
      data: { asset_id: 'asset-1' },
    })
  })

  it('keeps JS evidence in the analyze request and never posts candidates as facts', async () => {
    const payload: Api.AI.JSAnalyzeRequest = {
      project_id: 'project-1',
      base_origin: 'https://example.com',
      sources: [
        {
          url: 'https://example.com/app.js',
          content: 'fetch("/api/users")',
        },
      ],
    }
    const calls = useNetworkMock(() => ({ data: { written: 1 } }))

    await analyzeAIJS(payload)

    expect(calls[0]).toMatchObject({
      url: '/ai/js/analyze',
      method: 'post',
      data: payload,
    })
  })

  it('uses explicit human decisions for assist actions', async () => {
    const calls = useNetworkMock(() => ({ data: {} }))

    await approveAIAction('action/1')
    await rejectAIAction('action/1')
    await stopAIAction('action/1')

    expect(calls[0]).toMatchObject({
      url: '/ai/actions/action%2F1/approve',
      method: 'post',
    })
    expect(calls[1]).toMatchObject({
      url: '/ai/actions/action%2F1/reject',
      method: 'post',
    })
    expect(calls[2]).toMatchObject({
      url: '/ai/actions/action%2F1/stop',
      method: 'post',
    })
  })

  it('reads the independent candidate page with filters', async () => {
    const calls = useNetworkMock(() => ({
      data: { items: [], total: 0 },
    }))

    await fetchAIEndpointCandidates({
      project_id: 'project-1',
      promoted: false,
      limit: 50,
      offset: 50,
    })

    expect(calls[0]).toMatchObject({
      url: '/ai/endpoint-candidates',
      params: {
        project_id: 'project-1',
        promoted: false,
        limit: 50,
        offset: 50,
      },
    })
  })
})
