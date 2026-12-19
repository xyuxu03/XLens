import type { QueryClient } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  createDebouncedPrefetch,
  prefetchPage,
  prefetchTargetsForPath,
} from './prefetch'

afterEach(() => {
  vi.useRealTimers()
})

describe('prefetchTargetsForPath', () => {
  it('maps only high-frequency list screens', () => {
    expect(prefetchTargetsForPath('/projects')).toEqual([
      'projects',
      'project-scan-counts',
    ])
    expect(prefetchTargetsForPath('/scans')).toEqual([
      'scans',
      'scan-status-counts',
      'projects',
    ])
    expect(prefetchTargetsForPath('/assets')).toEqual(['assets', 'projects'])
  })

  it('never prefetches detail, logs, graphs or write screens', () => {
    expect(prefetchTargetsForPath('/scans/42')).toEqual([])
    expect(prefetchTargetsForPath('/scans/new')).toEqual([])
    expect(prefetchTargetsForPath('/projects/1')).toEqual([])
    expect(prefetchTargetsForPath('/assets/42/graph')).toEqual([])
    expect(prefetchTargetsForPath('/rules')).toEqual([])
  })
})

describe('prefetchPage', () => {
  it('issues one prefetch per target', async () => {
    const prefetchQuery = vi.fn(() => Promise.resolve())
    const queryClient = { prefetchQuery } as unknown as QueryClient

    await prefetchPage(queryClient, '/projects')

    expect(prefetchQuery).toHaveBeenCalledTimes(2)
  })

  it('does nothing for unknown screens', async () => {
    const prefetchQuery = vi.fn(() => Promise.resolve())
    const queryClient = { prefetchQuery } as unknown as QueryClient

    await prefetchPage(queryClient, '/scans/42/log')

    expect(prefetchQuery).not.toHaveBeenCalled()
  })
})

describe('createDebouncedPrefetch', () => {
  it('fires once after sustained intent', () => {
    vi.useFakeTimers()
    const task = vi.fn()
    const debounced = createDebouncedPrefetch(task, 120)

    debounced.trigger()
    debounced.trigger()
    vi.advanceTimersByTime(119)
    expect(task).not.toHaveBeenCalled()

    vi.advanceTimersByTime(1)
    expect(task).toHaveBeenCalledOnce()
  })

  it('cancels when the pointer leaves before the delay', () => {
    vi.useFakeTimers()
    const task = vi.fn()
    const debounced = createDebouncedPrefetch(task, 120)

    debounced.trigger()
    debounced.cancel()
    vi.advanceTimersByTime(500)

    expect(task).not.toHaveBeenCalled()
  })
})
