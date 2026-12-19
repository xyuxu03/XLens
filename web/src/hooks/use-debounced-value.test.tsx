import { describe, expect, it, vi } from 'vitest'
import { renderHook } from 'vitest-browser-react'
import { useDebouncedValue } from './use-debounced-value'

describe('useDebouncedValue', () => {
  it('只在停止输入后更新值', async () => {
    const { result, rerender } = await renderHook(
      ({ value }: { value: string } = { value: 'a' }) =>
        useDebouncedValue(value, 40),
      { initialProps: { value: 'a' } }
    )

    await rerender({ value: 'ab' })
    expect(result.current).toBe('a')

    await rerender({ value: 'abc' })
    expect(result.current).toBe('a')

    await vi.waitFor(() => expect(result.current).toBe('abc'), {
      timeout: 1000,
    })
  })
})
