import { type ColumnDef } from '@tanstack/react-table'
import { describe, expect, it } from 'vitest'
import { render } from 'vitest-browser-react'
import { ServerDataTable } from './server-data-table'
import { MAX_SKELETON_ROWS, getSkeletonRowCount } from './table-density'

type Row = { id: string; value: string }

const columns: ColumnDef<Row>[] = [
  {
    accessorKey: 'value',
    header: '值',
    cell: ({ row }) => row.original.value,
  },
  {
    id: 'actions',
    header: '',
    cell: () => '操作',
    meta: { className: 'w-24 text-right' },
  },
]

const rows: Row[] = [
  { id: 'r1', value: 'one' },
  { id: 'r2', value: 'two' },
]

function makeProps(
  overrides: Partial<Parameters<typeof ServerDataTable<Row>>[0]> = {}
) {
  return {
    caption: '测试表格',
    columns,
    data: rows,
    total: 40,
    pagination: { pageIndex: 0, pageSize: 20 },
    onPaginationChange: () => undefined,
    emptyMessage: '暂无数据',
    ...overrides,
  }
}

describe('getSkeletonRowCount', () => {
  it('caps placeholder rows even when pageSize is huge', () => {
    const count = getSkeletonRowCount({
      pageSize: 100,
      rowHeight: 44,
      availableHeight: 2000,
    })
    expect(count).toBe(MAX_SKELETON_ROWS)
  })

  it('never returns more rows than the page itself', () => {
    expect(
      getSkeletonRowCount({ pageSize: 2, rowHeight: 44, availableHeight: 2000 })
    ).toBe(2)
  })

  it('reserves the full page even when the viewport is short', () => {
    // The loaded table is as tall as pageSize rows regardless of the
    // viewport; reserving the same height avoids a layout shift on load.
    expect(
      getSkeletonRowCount({ pageSize: 20, rowHeight: 44, availableHeight: 10 })
    ).toBe(20)
  })
})

describe('ServerDataTable', () => {
  it('renders at most the capped skeleton row count while loading', async () => {
    const screen = await render(
      <ServerDataTable
        {...makeProps({
          data: [],
          total: 0,
          pagination: { pageIndex: 0, pageSize: 100 },
          isLoading: true,
        })}
      />
    )

    await expect.element(screen.getByText('正在加载')).toBeInTheDocument()

    const skeletonRows = document.querySelectorAll(
      '[data-slot="table-skeleton-row"]'
    )
    expect(skeletonRows.length).toBeGreaterThan(0)
    expect(skeletonRows.length).toBeLessThanOrEqual(MAX_SKELETON_ROWS)
    expect(document.body.textContent).not.toContain('暂无数据')
  })

  it('applies the selected density to header, cells and skeleton height', async () => {
    const screen = await render(
      <ServerDataTable {...makeProps({ density: 'compact' })} />
    )

    const section = screen.container.querySelector('[data-density="compact"]')
    expect(section).not.toBeNull()
    expect(section?.getAttribute('style')).toContain('--table-row-height: 36px')

    const headerCell = screen.container.querySelector('th')
    expect(headerCell?.className).toContain('h-9')
    const bodyCell = screen.container.querySelector('tbody td')
    expect(bodyCell?.className).toContain('py-1.5')
  })

  it('keeps a meaningful total and page count while the next page loads', async () => {
    const screen = await render(<ServerDataTable {...makeProps()} />)
    expect(screen.container.textContent).toContain('共 40 条')

    await screen.rerender(
      <ServerDataTable
        {...makeProps({
          data: [],
          total: 0,
          isLoading: true,
          isFetching: true,
        })}
      />
    )

    expect(screen.container.textContent).toContain('共 40 条')
    expect(screen.container.textContent).not.toContain('共 0 条')
  })

  it('keeps stale rows visible and renders a compact error when refresh fails', async () => {
    const screen = await render(
      <ServerDataTable
        {...makeProps({
          error: new Error('refresh failed'),
          isFetching: false,
        })}
      />
    )

    await expect.element(screen.getByRole('alert')).toBeInTheDocument()
    expect(screen.container.textContent).toContain('one')
    expect(
      screen.container
        .querySelector('[data-slot="error-state"]')
        ?.getAttribute('data-compact')
    ).toBe('true')
  })

  it('renders the empty message when there is no data', async () => {
    const screen = await render(
      <ServerDataTable {...makeProps({ data: [], total: 0 })} />
    )

    await expect.element(screen.getByText('暂无数据')).toBeInTheDocument()
  })
})
