import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { DetailSheet } from './detail-sheet'

describe('DetailSheet', () => {
  it('renders title, description and body content when open', async () => {
    const { getByRole, getByText } = await render(
      <DetailSheet
        open
        onOpenChange={vi.fn()}
        title='Scan details'
        description='Full scan configuration and progress.'
      >
        <p>Sheet body</p>
      </DetailSheet>
    )

    await expect
      .element(getByRole('dialog', { name: 'Scan details' }))
      .toBeInTheDocument()
    await expect
      .element(getByText('Full scan configuration and progress.'))
      .toBeInTheDocument()
    await expect.element(getByText('Sheet body')).toBeInTheDocument()
  })

  it('closes via the built-in close button', async () => {
    const onOpenChange = vi.fn()
    const { getByRole } = await render(
      <DetailSheet open onOpenChange={onOpenChange} title='Scan details'>
        <p>Sheet body</p>
      </DetailSheet>
    )

    await userEvent.click(getByRole('button', { name: 'Close' }))
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })

  it('renders a footer when provided', async () => {
    const { getByRole } = await render(
      <DetailSheet
        open
        onOpenChange={vi.fn()}
        title='Scan details'
        footer={<button type='button'>Save</button>}
      />
    )

    await expect
      .element(getByRole('button', { name: 'Save' }))
      .toBeInTheDocument()
  })
})
