import { describe, expect, it } from 'vitest'
import { render } from 'vitest-browser-react'
import { StatusBadge } from './status-badge'

describe('StatusBadge', () => {
  it.each([
    ['pending', '等待中'],
    ['running', '运行中'],
    ['pausing', '暂停中'],
    ['paused', '已暂停'],
    ['cancelling', '取消中'],
    ['completed', '已完成'],
    ['failed', '失败'],
    ['cancelled', '已取消'],
    ['enabled', '已启用'],
    ['disabled', '已停用'],
  ])('renders a labeled badge for "%s"', async (status, label) => {
    const { getByText } = await render(<StatusBadge status={status} />)

    await expect.element(getByText(label)).toBeInTheDocument()
    expect(document.querySelector(`[data-status='${status}']`)).not.toBeNull()
  })

  it('keeps unknown statuses as a neutral badge with the raw value', async () => {
    const { getByText } = await render(<StatusBadge status='weird_state' />)

    await expect.element(getByText('weird_state')).toBeInTheDocument()
    expect(document.querySelector("[data-status='weird_state']")).not.toBeNull()
  })

  it('matches known statuses case-insensitively', async () => {
    const { getByText } = await render(<StatusBadge status='RUNNING' />)

    await expect.element(getByText('运行中')).toBeInTheDocument()
  })

  it('renders a 未知 fallback for blank statuses', async () => {
    const { getByText } = await render(<StatusBadge status='' />)

    await expect.element(getByText('未知')).toBeInTheDocument()
    expect(document.querySelector("[data-status='']")).not.toBeNull()
  })
})
