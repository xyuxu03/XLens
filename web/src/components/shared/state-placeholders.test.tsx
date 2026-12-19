import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { CardSkeleton } from './card-skeleton'
import { ChartSkeleton } from './chart-skeleton'
import { EmptyState } from './empty-state'
import { ErrorState } from './error-state'
import { PageSkeleton } from './page-skeleton'
import { RefreshIndicator } from './refresh-indicator'
import { TableSkeleton } from './table-skeleton'

describe('shared state placeholders', () => {
  it('announces the page skeleton as a loading status', async () => {
    const screen = await render(<PageSkeleton rows={2} />)
    await expect.element(screen.getByRole('status')).toBeInTheDocument()
    await expect.element(screen.getByText('正在加载')).toBeInTheDocument()
  })

  it('renders table skeleton rows with the requested density', async () => {
    const screen = await render(
      <TableSkeleton rows={3} columns={2} density='comfortable' />
    )
    expect(
      screen.container.querySelectorAll('[data-slot="table-skeleton"]')
    ).toHaveLength(1)
    expect(
      screen.container.querySelector('[data-density="comfortable"]')
    ).not.toBeNull()
  })

  it('renders card and chart skeletons without exposing content', async () => {
    const { container } = await render(
      <div>
        <CardSkeleton lines={2} />
        <ChartSkeleton bars={3} />
      </div>
    )
    expect(
      container.querySelector('[data-slot="card-skeleton"]')
    ).not.toBeNull()
    expect(
      container.querySelector('[data-slot="chart-skeleton"]')
    ).not.toBeNull()
  })

  it('renders a neutral empty state with an optional action', async () => {
    const screen = await render(
      <EmptyState
        title='没有结果'
        description='调整过滤条件后重试。'
        action={<button type='button'>清除过滤</button>}
      />
    )
    await expect.element(screen.getByText('没有结果')).toBeInTheDocument()
    await expect
      .element(screen.getByText('调整过滤条件后重试。'))
      .toBeInTheDocument()
    await expect
      .element(screen.getByRole('button', { name: '清除过滤' }))
      .toBeInTheDocument()
  })

  it('calls onRetry from the error state and normalises error messages', async () => {
    const onRetry = vi.fn()
    const screen = await render(
      <ErrorState error='后端连接失败' onRetry={onRetry} />
    )

    await expect.element(screen.getByRole('alert')).toBeInTheDocument()
    await expect.element(screen.getByText('后端连接失败')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: '重试' }))
    expect(onRetry).toHaveBeenCalledOnce()
  })

  it('hides the refresh indicator when idle', async () => {
    const { container } = await render(<RefreshIndicator active={false} />)
    expect(
      container.querySelector('[data-slot="refresh-indicator"]')
    ).toBeNull()
  })

  it('announces background refreshes politely', async () => {
    const screen = await render(<RefreshIndicator />)
    await expect.element(screen.getByRole('status')).toBeInTheDocument()
    await expect.element(screen.getByText('正在刷新…')).toBeInTheDocument()
  })
})
