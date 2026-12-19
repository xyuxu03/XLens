import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { useAutoScroll } from './use-auto-scroll'

function AutoScrollHarness({ version }: { version: number }) {
  const { scrollRef, resume, handleScroll, following, unread } =
    useAutoScroll<HTMLDivElement>({ contentVersion: version })

  return (
    <div>
      <div
        ref={scrollRef}
        data-testid='scroll'
        onScroll={handleScroll}
        style={{ height: 80, overflowY: 'auto' }}
      >
        {Array.from({ length: 20 }, (_, index) => (
          <div key={index} className='h-5'>
            row {index}
          </div>
        ))}
      </div>
      <span data-testid='following'>{String(following)}</span>
      <span data-testid='unread'>{unread}</span>
      <button type='button' onClick={resume}>
        回到底部
      </button>
    </div>
  )
}

describe('useAutoScroll', () => {
  it('向上滚动暂停跟随并累计未读，回到底部后恢复', async () => {
    const screen = await render(<AutoScrollHarness version={0} />)
    const scroll = screen.getByTestId('scroll').element() as HTMLDivElement

    await vi.waitFor(() => expect(scroll.scrollTop).toBeGreaterThan(0))

    scroll.scrollTop = 0
    scroll.dispatchEvent(new Event('scroll', { bubbles: true }))
    await vi.waitFor(() =>
      expect(screen.getByTestId('following').element().textContent).toBe(
        'false'
      )
    )

    await screen.rerender(<AutoScrollHarness version={3} />)
    await vi.waitFor(() =>
      expect(screen.getByTestId('unread').element().textContent).toBe('3')
    )

    await userEvent.click(screen.getByRole('button', { name: '回到底部' }))
    await vi.waitFor(() => {
      expect(screen.getByTestId('following').element().textContent).toBe('true')
      expect(screen.getByTestId('unread').element().textContent).toBe('0')
      expect(scroll.scrollTop).toBeGreaterThan(0)
    })
  })
})
