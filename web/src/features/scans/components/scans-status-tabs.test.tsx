import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { ScansStatusTabs } from './scans-status-tabs'

const counts = {
  all: 12,
  running: 3,
  pending: 2,
  completed: 5,
  failed: 2,
} as const

describe('ScansStatusTabs', () => {
  it('renders every tab with its global count', async () => {
    const { getByText } = await render(
      <ScansStatusTabs value='' counts={counts} onChange={() => undefined} />
    )

    for (const label of ['全部', '运行中', '等待中', '已完成', '失败'])
      await expect.element(getByText(label)).toBeInTheDocument()

    expect(getByText('12')).toBeInTheDocument()
    expect(getByText('3')).toBeInTheDocument()
    expect(getByText('5')).toBeInTheDocument()
  })

  it('reports the selected status and maps 全部 back to an empty filter', async () => {
    const onChange = vi.fn()
    const { getByRole } = await render(
      <ScansStatusTabs value='running' counts={counts} onChange={onChange} />
    )

    await userEvent.click(getByRole('tab', { name: /全部/ }))
    expect(onChange).toHaveBeenLastCalledWith('')

    await userEvent.click(getByRole('tab', { name: /失败/ }))
    expect(onChange).toHaveBeenLastCalledWith('failed')
  })
})
