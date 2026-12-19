import { describe, expect, it, vi } from 'vitest'
import { cleanup, render } from 'vitest-browser-react'
import { ScanActions } from './scan-actions'

function renderActions(
  status: string,
  overrides: Partial<Parameters<typeof ScanActions>[0]> = {}
) {
  return render(
    <ScanActions
      status={status}
      canWrite
      pending={false}
      onLifecycle={vi.fn()}
      onRestart={vi.fn()}
      onExport={vi.fn()}
      onBack={vi.fn()}
      {...overrides}
    />
  )
}

describe('ScanActions', () => {
  it('offers pause + terminate for running', async () => {
    const running = await renderActions('running')
    await expect
      .element(running.getByRole('button', { name: '暂停' }))
      .toBeInTheDocument()
    await expect
      .element(running.getByRole('button', { name: '终止' }))
      .toBeInTheDocument()
  })

  it('offers resume + terminate for paused', async () => {
    const paused = await renderActions('paused')
    await expect
      .element(paused.getByRole('button', { name: '恢复' }))
      .toBeInTheDocument()
    await expect
      .element(paused.getByRole('button', { name: '终止' }))
      .toBeInTheDocument()
    await cleanup()
  })

  it('protects pausing/cancelling and offers only terminate for pending', async () => {
    const pending = await renderActions('pending')
    await expect
      .element(pending.getByRole('button', { name: '终止' }))
      .toBeInTheDocument()
    expect(pending.getByRole('button', { name: '暂停' }).query()).toBeNull()
    await cleanup()

    const pausing = await renderActions('pausing')
    await expect
      .element(pausing.getByRole('button', { name: '终止' }))
      .toBeInTheDocument()
    expect(pausing.getByRole('button', { name: '暂停' }).query()).toBeNull()
    await expect
      .element(pausing.getByText(/暂停请求已受理/))
      .toBeInTheDocument()
    await cleanup()

    const cancelling = await renderActions('cancelling')
    await expect
      .element(cancelling.getByText(/终止请求已受理/))
      .toBeInTheDocument()
    expect(cancelling.getByRole('button', { name: '暂停' }).query()).toBeNull()
    expect(cancelling.getByRole('button', { name: '终止' }).query()).toBeNull()
  })

  it('uses allowedActions hints and keeps unknown statuses read-only', async () => {
    const hinted = await renderActions('running', {
      allowedActions: ['view', 'cancel'],
    })
    await expect
      .element(hinted.getByRole('button', { name: '终止' }))
      .toBeInTheDocument()
    expect(hinted.getByRole('button', { name: '暂停' }).query()).toBeNull()
    await cleanup()

    const unknown = await renderActions('weird_state')
    await expect
      .element(unknown.getByText(/状态暂不可识别/))
      .toBeInTheDocument()
    expect(unknown.getByRole('button', { name: '暂停' }).query()).toBeNull()
    expect(unknown.getByRole('button', { name: '终止' }).query()).toBeNull()
  })

  it('disables lifecycle buttons while a request is pending', async () => {
    const pending = await renderActions('running', { pending: true })
    const pause = pending.getByRole('button', { name: '暂停' })
    await expect.element(pause).toBeDisabled()
  })
})
