import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { useDebouncedSearch } from './use-debounced-search'

function SearchHarness({
  onChange,
  delay = 40,
}: {
  onChange: (value: string) => void
  delay?: number
}) {
  const search = useDebouncedSearch('', onChange, delay)
  return <input aria-label='搜索' {...search.inputProps} />
}

describe('useDebouncedSearch', () => {
  it('输入停止后才提交搜索', async () => {
    const onChange = vi.fn()
    const screen = await render(<SearchHarness onChange={onChange} />)

    await userEvent.type(screen.getByRole('textbox', { name: '搜索' }), 'ab')

    await vi.waitFor(() => expect(onChange).toHaveBeenLastCalledWith('ab'), {
      timeout: 1000,
    })
  })

  it('Enter 立即提交，不等防抖', async () => {
    const onChange = vi.fn()
    const screen = await render(
      <SearchHarness onChange={onChange} delay={5_000} />
    )
    const input = screen.getByRole('textbox', { name: '搜索' })

    await userEvent.type(input, 'ab')
    onChange.mockClear()
    await userEvent.keyboard('{Enter}')

    await vi.waitFor(() => expect(onChange).toHaveBeenLastCalledWith('ab'), {
      timeout: 1000,
    })
  })

  it('清空立即提交', async () => {
    const onChange = vi.fn()
    const screen = await render(
      <SearchHarness onChange={onChange} delay={5_000} />
    )
    const input = screen.getByRole('textbox', { name: '搜索' })

    await userEvent.type(input, 'ab')
    onChange.mockClear()
    await userEvent.clear(input)

    await vi.waitFor(() => expect(onChange).toHaveBeenLastCalledWith(''), {
      timeout: 1000,
    })
  })

  it('输入法组合期间不搜索', async () => {
    const onChange = vi.fn()
    const screen = await render(<SearchHarness onChange={onChange} />)
    const input = screen.getByRole('textbox', { name: '搜索' }).element()

    const valueSetter = Object.getOwnPropertyDescriptor(
      HTMLInputElement.prototype,
      'value'
    )?.set
    const setNativeValue = (value: string) => {
      valueSetter?.call(input, value)
      input.dispatchEvent(new Event('input', { bubbles: true }))
    }

    input.dispatchEvent(
      new CompositionEvent('compositionstart', { bubbles: true })
    )
    setNativeValue('中')
    setNativeValue('中文')
    await new Promise((resolve) => setTimeout(resolve, 120))
    expect(onChange).not.toHaveBeenCalled()

    input.dispatchEvent(
      new CompositionEvent('compositionend', { bubbles: true })
    )
    await vi.waitFor(() => expect(onChange).toHaveBeenLastCalledWith('中文'), {
      timeout: 1000,
    })
  })
})
