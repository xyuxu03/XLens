import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { CopyableText } from './copyable-text'

describe('CopyableText', () => {
  beforeEach(() => {
    vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue(undefined)
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('copies the value on click and shows copied feedback', async () => {
    const { getByRole } = await render(<CopyableText value='test-token-123' />)

    const button = getByRole('button', { name: 'Copy test-token-123' })
    await expect.element(button).toBeInTheDocument()

    await userEvent.click(button)

    expect(navigator.clipboard.writeText).toHaveBeenCalledWith('test-token-123')
    await expect
      .element(getByRole('button', { name: 'Copied test-token-123' }))
      .toBeInTheDocument()
  })

  it('exposes the full value via title and supports custom display content', async () => {
    const longValue = 'a'.repeat(120)
    const { getByRole, getByText } = await render(
      <CopyableText value={longValue} className='max-w-24'>
        <span>display</span>
      </CopyableText>
    )

    await expect
      .element(getByRole('button', { name: `Copy ${longValue}` }))
      .toHaveAttribute('title', longValue)
    await expect.element(getByText('display')).toBeInTheDocument()
  })

  it('uses the label prop for the accessible name', async () => {
    const { getByRole } = await render(
      <CopyableText value='10.0.0.1' label='host address' />
    )

    await expect
      .element(getByRole('button', { name: 'Copy host address' }))
      .toBeInTheDocument()
  })
})
