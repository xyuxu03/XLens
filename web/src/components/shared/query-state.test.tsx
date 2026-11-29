import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { QueryState } from './query-state'

describe('QueryState', () => {
  it('renders a loading status with skeletons instead of children', async () => {
    const { getByRole, getByText } = await render(
      <QueryState isLoading>Content</QueryState>
    )

    await expect.element(getByRole('status')).toBeInTheDocument()
    await expect.element(getByText('正在加载')).toBeInTheDocument()
    await expect.element(getByText('Content')).not.toBeInTheDocument()
  })

  it('renders a custom loading node when provided', async () => {
    const { getByText, getByRole } = await render(
      <QueryState isLoading loading={<div>Custom loader</div>} />
    )

    await expect.element(getByText('Custom loader')).toBeInTheDocument()
    await expect.element(getByRole('status')).toBeInTheDocument()
  })

  it('renders an error alert with the error message', async () => {
    const { getByRole, getByText } = await render(
      <QueryState isError error={new Error('Boom')}>
        Content
      </QueryState>
    )

    await expect.element(getByRole('alert')).toBeInTheDocument()
    await expect.element(getByText('Boom')).toBeInTheDocument()
    await expect.element(getByText('Content')).not.toBeInTheDocument()
    await expect
      .element(getByRole('button', { name: '重试' }))
      .not.toBeInTheDocument()
  })

  it('calls onRetry from the error alert', async () => {
    const onRetry = vi.fn()
    const { getByRole } = await render(
      <QueryState isError error='Boom' onRetry={onRetry} />
    )

    await userEvent.click(getByRole('button', { name: '重试' }))
    expect(onRetry).toHaveBeenCalledOnce()
  })

  it('renders the empty state', async () => {
    const { getByText } = await render(
      <QueryState
        isEmpty
        emptyTitle='No scans yet'
        emptyDescription='Start a scan to see results.'
      />
    )

    await expect.element(getByText('No scans yet')).toBeInTheDocument()
    await expect
      .element(getByText('Start a scan to see results.'))
      .toBeInTheDocument()
  })

  it('renders children when data is available', async () => {
    const { getByText, getByRole } = await render(
      <QueryState>
        <p>Content</p>
      </QueryState>
    )

    await expect.element(getByText('Content')).toBeInTheDocument()
    await expect.element(getByRole('alert')).not.toBeInTheDocument()
    await expect.element(getByRole('status')).not.toBeInTheDocument()
  })
})
