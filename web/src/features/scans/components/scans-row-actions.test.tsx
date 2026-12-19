import { describe, expect, it, vi } from 'vitest'
import { cleanup, render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { ScansRowActions, type ScanRowContext } from './scans-row-actions'

function makeScan(status: string): Api.Scan.Scan {
  return {
    id: `scan_${status}`,
    seq: 7,
    project_id: 'project-1',
    target_set_id: 'target-1',
    name: '外部暴露面',
    pipeline: 'web',
    status: status as Api.Scan.ScanStatus,
    progress: {
      total_jobs: 1,
      queued: 0,
      leased: 0,
      running: 0,
      done: 0,
      failed: 0,
      cancelled: 0,
      findings: 0,
    },
    created_at: '2026-11-29T08:00:00Z',
  }
}

function makeContext(overrides: Partial<ScanRowContext> = {}): ScanRowContext {
  return {
    canWrite: true,
    onDetail: vi.fn(),
    onLifecycle: vi.fn(),
    onRestart: vi.fn(),
    onDelete: vi.fn(),
    ...overrides,
  }
}

describe('ScansRowActions', () => {
  it('renders only the detail action for viewers', async () => {
    const { getByRole, container } = await render(
      <ScansRowActions
        scan={makeScan('running')}
        context={makeContext({ canWrite: false })}
      />
    )

    await expect
      .element(getByRole('button', { name: '详情' }))
      .toBeInTheDocument()
    expect(
      container.querySelector('button[aria-label^="更多任务操作"]')
    ).toBeNull()
  })

  it('offers pause and cancel for a running task', async () => {
    const context = makeContext()
    const { getByRole } = await render(
      <ScansRowActions scan={makeScan('running')} context={context} />
    )

    await userEvent.click(getByRole('button', { name: /更多任务操作/ }))
    await userEvent.click(getByRole('menuitem', { name: '暂停任务' }))
    expect(context.onLifecycle).toHaveBeenCalledWith(
      expect.objectContaining({ id: 'scan_running' }),
      'pause'
    )

    await userEvent.click(getByRole('button', { name: /更多任务操作/ }))
    expect(getByRole('menuitem', { name: '停止任务' })).toBeInTheDocument()
  })

  it('offers resume for a paused task', async () => {
    const { getByRole } = await render(
      <ScansRowActions scan={makeScan('paused')} context={makeContext()} />
    )

    await userEvent.click(getByRole('button', { name: /更多任务操作/ }))
    await expect
      .element(getByRole('menuitem', { name: '恢复任务' }))
      .toBeInTheDocument()
  })

  it('offers restart and delete for a terminal task', async () => {
    const context = makeContext()
    const { getByRole } = await render(
      <ScansRowActions scan={makeScan('completed')} context={context} />
    )

    await userEvent.click(getByRole('button', { name: /更多任务操作/ }))
    await userEvent.click(getByRole('menuitem', { name: '重新扫描' }))
    expect(context.onRestart).toHaveBeenCalledOnce()

    await userEvent.click(getByRole('button', { name: /更多任务操作/ }))
    await userEvent.click(getByRole('menuitem', { name: '删除记录' }))
    expect(context.onDelete).toHaveBeenCalledOnce()
  })

  it('offers only cancel for pending and resume + cancel for paused', async () => {
    const pending = await render(
      <ScansRowActions scan={makeScan('pending')} context={makeContext()} />
    )
    await userEvent.click(pending.getByRole('button', { name: /更多任务操作/ }))
    await expect
      .element(pending.getByRole('menuitem', { name: '停止任务' }))
      .toBeInTheDocument()
    expect(
      pending.getByRole('menuitem', { name: '暂停任务' }).query()
    ).toBeNull()
    await cleanup()

    const paused = await render(
      <ScansRowActions scan={makeScan('paused')} context={makeContext()} />
    )
    await userEvent.click(paused.getByRole('button', { name: /更多任务操作/ }))
    await expect
      .element(paused.getByRole('menuitem', { name: '恢复任务' }))
      .toBeInTheDocument()
    await expect
      .element(paused.getByRole('menuitem', { name: '停止任务' }))
      .toBeInTheDocument()
  })

  it('protects pausing and cancelling from duplicate actions', async () => {
    const pausing = await render(
      <ScansRowActions scan={makeScan('pausing')} context={makeContext()} />
    )
    await userEvent.click(pausing.getByRole('button', { name: /更多任务操作/ }))
    await expect
      .element(pausing.getByRole('menuitem', { name: '停止任务' }))
      .toBeInTheDocument()
    expect(
      pausing.getByRole('menuitem', { name: '暂停任务' }).query()
    ).toBeNull()
    await cleanup()

    const cancelling = await render(
      <ScansRowActions scan={makeScan('cancelling')} context={makeContext()} />
    )
    await userEvent.click(
      cancelling.getByRole('button', { name: /更多任务操作/ })
    )
    await expect
      .element(cancelling.getByRole('menuitem', { name: '查看详情' }))
      .toBeInTheDocument()
    expect(
      cancelling.getByRole('menuitem', { name: '停止任务' }).query()
    ).toBeNull()
    expect(
      cancelling.getByRole('menuitem', { name: '暂停任务' }).query()
    ).toBeNull()
  })

  it('honors backend allowed_actions and keeps unknown statuses read-only', async () => {
    const hinted = await render(
      <ScansRowActions
        scan={makeScan('running')}
        context={makeContext()}
        allowedActions={['view', 'cancel', 'unknown_action']}
      />
    )
    await userEvent.click(hinted.getByRole('button', { name: /更多任务操作/ }))
    await expect
      .element(hinted.getByRole('menuitem', { name: '停止任务' }))
      .toBeInTheDocument()
    expect(
      hinted.getByRole('menuitem', { name: '暂停任务' }).query()
    ).toBeNull()
    await cleanup()

    const unknown = await render(
      <ScansRowActions scan={makeScan('weird_state')} context={makeContext()} />
    )
    await userEvent.click(unknown.getByRole('button', { name: /更多任务操作/ }))
    await expect
      .element(unknown.getByText(/状态暂不可识别/))
      .toBeInTheDocument()
    expect(
      unknown.getByRole('menuitem', { name: '暂停任务' }).query()
    ).toBeNull()
    expect(
      unknown.getByRole('menuitem', { name: '停止任务' }).query()
    ).toBeNull()
  })
})
