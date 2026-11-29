import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { BulkActionBar } from './bulk-action-bar'

describe('BulkActionBar', () => {
  it('renders nothing when nothing is selected', async () => {
    const { getByRole, getByText } = await render(
      <BulkActionBar selectedCount={0} onClearSelection={vi.fn()}>
        <button type='button'>Delete</button>
      </BulkActionBar>
    )

    await expect.element(getByRole('status')).not.toBeInTheDocument()
    await expect.element(getByText('Delete')).not.toBeInTheDocument()
  })

  it('shows the selection count, actions and notice', async () => {
    const { getByRole, getByText } = await render(
      <BulkActionBar
        selectedCount={3}
        notice='Selection includes rows from other pages.'
      >
        <button type='button'>Delete</button>
      </BulkActionBar>
    )

    await expect.element(getByRole('status')).toBeInTheDocument()
    await expect.element(getByText('已选 3 项')).toBeInTheDocument()
    await expect
      .element(getByText('Selection includes rows from other pages.'))
      .toBeInTheDocument()
    await expect
      .element(getByRole('button', { name: 'Delete' }))
      .toBeInTheDocument()
  })

  it('clears the selection from the bar', async () => {
    const onClearSelection = vi.fn()
    const { getByRole } = await render(
      <BulkActionBar selectedCount={5} onClearSelection={onClearSelection} />
    )

    await userEvent.click(getByRole('button', { name: '取消选择' }))
    expect(onClearSelection).toHaveBeenCalledOnce()
  })
})
