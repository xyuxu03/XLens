import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { Input } from '@/components/ui/input'
import { FilterBar } from './filter-bar'

describe('FilterBar', () => {
  it('renders controls and triggers the reset action', async () => {
    const onReset = vi.fn()
    const { getByRole } = await render(
      <FilterBar onReset={onReset}>
        <Input placeholder='Search hosts' />
      </FilterBar>
    )

    await expect
      .element(getByRole('textbox', { name: 'Search hosts' }))
      .toBeInTheDocument()

    await userEvent.click(getByRole('button', { name: 'Reset' }))
    expect(onReset).toHaveBeenCalledOnce()
  })

  it('renders the active filter chips below the controls', async () => {
    const onRemove = vi.fn()
    const onClearAll = vi.fn()
    const { getByRole } = await render(
      <FilterBar
        filters={[
          { id: 'status', label: 'Status: running', onRemove },
          { id: 'q', label: 'Query: acme', onRemove },
        ]}
        onClearAll={onClearAll}
      >
        <Input placeholder='Search hosts' />
      </FilterBar>
    )

    await expect
      .element(getByRole('group', { name: 'Active filters' }))
      .toBeInTheDocument()

    await userEvent.click(
      getByRole('button', { name: 'Remove filter: Status: running' })
    )
    expect(onRemove).toHaveBeenCalledOnce()

    await userEvent.click(getByRole('button', { name: 'Clear all' }))
    expect(onClearAll).toHaveBeenCalledOnce()
  })

  it('renders no chips and no reset without handlers', async () => {
    const { getByRole } = await render(
      <FilterBar>
        <Input placeholder='Search hosts' />
      </FilterBar>
    )

    await expect.element(getByRole('group')).not.toBeInTheDocument()
    await expect
      .element(getByRole('button', { name: 'Reset' }))
      .not.toBeInTheDocument()
  })
})
