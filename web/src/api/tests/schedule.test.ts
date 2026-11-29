import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { clearStoredSession } from '../auth-session'
import {
  fetchCreateSchedule,
  fetchDeleteSchedule,
  fetchListSchedules,
  fetchRunScheduleNow,
  fetchScheduleChanges,
  fetchSetScheduleEnabled,
  fetchUpdateSchedule,
} from '../schedule'
import { restoreNetworkMock, useNetworkMock } from './network'

describe('schedule API contracts', () => {
  beforeEach(() => {
    clearStoredSession()
  })

  afterEach(() => {
    restoreNetworkMock()
    clearStoredSession()
  })

  it('lists schedules scoped to a project', async () => {
    const calls = useNetworkMock(() => ({ data: [] }))

    await fetchListSchedules({ project_id: 'project-1' })

    expect(calls[0]).toMatchObject({
      url: '/schedules',
      params: { project_id: 'project-1' },
    })
  })

  it('creates and updates schedules with the cron payload', async () => {
    const calls = useNetworkMock(() => ({ data: {} }))
    const payload: Api.Schedule.Request = {
      name: '每日侦察',
      project_id: 'project-1',
      strategy: 'subdomain',
      preset: 'normal',
      targets: ['example.com'],
      kind: 'cron',
      cron: '0 3 * * *',
      enabled: true,
    }

    await fetchCreateSchedule(payload)
    await fetchUpdateSchedule('schedule/1', payload)

    expect(calls[0]).toMatchObject({
      url: '/schedules',
      method: 'post',
      data: payload,
    })
    expect(calls[1]).toMatchObject({
      url: '/schedules/schedule%2F1',
      method: 'put',
      data: payload,
    })
  })

  it('enables, disables, runs and deletes by ref', async () => {
    const calls = useNetworkMock(() => ({ data: {} }))

    await fetchSetScheduleEnabled('schedule-1', true)
    await fetchSetScheduleEnabled('schedule-1', false)
    await fetchRunScheduleNow('schedule-1')
    await fetchDeleteSchedule('schedule-1')

    expect(calls[0]).toMatchObject({
      url: '/schedules/schedule-1/enable',
      method: 'post',
    })
    expect(calls[1]).toMatchObject({
      url: '/schedules/schedule-1/disable',
      method: 'post',
    })
    expect(calls[2]).toMatchObject({
      url: '/schedules/schedule-1/run',
      method: 'post',
    })
    expect(calls[3]).toMatchObject({
      url: '/schedules/schedule-1',
      method: 'delete',
    })
  })

  it('reads monitor changes as an items envelope', async () => {
    const calls = useNetworkMock(() => ({ data: { items: [] } }))

    const result = await fetchScheduleChanges('schedule-1')

    expect(calls[0]).toMatchObject({
      url: '/schedules/schedule-1/changes',
    })
    expect(result).toEqual({ items: [] })
  })
})
