import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { ActiveFilterChips } from './active-filter-chips'

const filters = [
  { id: 'status', label: 'Status: running', onRemove: vi.fn() },
  { id: 'severity', label: 'Severity: high', onRemove: vi.fn() },
]

describe('ActiveFilterChips', () => {
  it('renders nothing when there are no filters', async () => {
    const { getByRole } = await render(<ActiveFilterChips filters={[]} />)

    await expect.element(getByRole('group')).not.toBeInTheDocument()
  })

  it('renders chips with accessible remove buttons', async () => {
    const { getByRole } = await render(<ActiveFilterChips filters={filters} />)

    await expect
      .element(getByRole('group', { name: 'Active filters' }))
      .toBeInTheDocument()
    await expect
      .element(getByRole('button', { name: 'Remove filter: Status: running' }))
      .toBeInTheDocument()
    await expect
      .element(getByRole('button', { name: 'Remove filter: Severity: high' }))
      .toBeInTheDocument()
  })

  it('calls the matching onRemove when a chip is dismissed', async () => {
    const onRemoveStatus = vi.fn()
    const onRemoveSeverity = vi.fn()
    const { getByRole } = await render(
      <ActiveFilterChips
        filters={[
          { id: 'status', label: 'Status: running', onRemove: onRemoveStatus },
          {
            id: 'severity',
            label: 'Severity: high',
            onRemove: onRemoveSeverity,
          },
        ]}
      />
    )

    await userEvent.click(
      getByRole('button', { name: 'Remove filter: Status: running' })
    )

    expect(onRemoveStatus).toHaveBeenCalledOnce()
    expect(onRemoveSeverity).not.toHaveBeenCalled()
  })

  it('shows Clear all when multiple filters are active', async () => {
    const onClearAll = vi.fn()
    const { getByRole } = await render(
      <ActiveFilterChips filters={filters} onClearAll={onClearAll} />
    )

    await userEvent.click(getByRole('button', { name: 'Clear all' }))
    expect(onClearAll).toHaveBeenCalledOnce()
  })

  it('hides Clear all when a single filter is active', async () => {
    const { getByText } = await render(
      <ActiveFilterChips filters={[filters[0]]} onClearAll={vi.fn()} />
    )

    await expect.element(getByText('Clear all')).not.toBeInTheDocument()
  })
})
