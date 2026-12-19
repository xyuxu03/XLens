import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { VirtualList } from './virtual-list'

type Item = { id: number; label: string }

const items: Item[] = Array.from({ length: 200 }, (_, index) => ({
  id: index,
  label: `row-${index}`,
}))

describe('VirtualList', () => {
  it('长列表只挂载视口附近的行', async () => {
    const screen = await render(
      <VirtualList
        items={items}
        getItemKey={(item) => item.id}
        renderItem={(item) => <span>{item.label}</span>}
        estimateSize={24}
        style={{ height: 160, overflowY: 'auto' }}
      />
    )

    await vi.waitFor(() => {
      const rows = screen.container.querySelectorAll('[role="listitem"]')
      expect(rows.length).toBeGreaterThan(0)
      expect(rows.length).toBeLessThan(items.length)
    })
  })

  it('小列表走普通渲染分支，全部挂载', async () => {
    const screen = await render(
      <VirtualList
        items={items.slice(0, 10)}
        getItemKey={(item) => item.id}
        renderItem={(item) => <span>{item.label}</span>}
        style={{ height: 160, overflowY: 'auto' }}
      />
    )

    expect(screen.container.querySelectorAll('[role="listitem"]')).toHaveLength(
      10
    )
  })

  it('空列表渲染占位内容', async () => {
    const screen = await render(
      <VirtualList
        items={[]}
        getItemKey={(item: Item) => item.id}
        renderItem={(item) => <span>{item.label}</span>}
        empty={<span>暂无日志</span>}
        style={{ height: 160, overflowY: 'auto' }}
      />
    )

    await expect.element(screen.getByText('暂无日志')).toBeInTheDocument()
  })
})
