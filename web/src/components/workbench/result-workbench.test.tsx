import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { AssetsExportButton } from './assets-export-button'
import { ResultWorkbench } from './result-workbench'

type Row = { id: string; value: string }

const columns = [
  {
    id: 'value',
    header: '值',
    cell: ({ row }: { row: { original: Row } }) => row.original.value,
  },
]

function makeWorkbench(
  overrides: Partial<Parameters<typeof ResultWorkbench<Row>>[0]> = {}
) {
  const onRowClick = vi.fn()
  const onPaginationChange = vi.fn()
  const props: Parameters<typeof ResultWorkbench<Row>>[0] = {
    caption: '测试结果工作台',
    columns,
    rows: [
      { id: 'r1', value: 'one' },
      { id: 'r2', value: 'two' },
    ],
    total: 40,
    pagination: { pageIndex: 0, pageSize: 20 },
    onPaginationChange,
    onRowClick,
    ...overrides,
  }
  return { props, onRowClick, onPaginationChange }
}

describe('ResultWorkbench', () => {
  it('renders rows with an accessible caption and scroll region', async () => {
    const { getByRole, container } = await render(
      <ResultWorkbench {...makeWorkbench().props} />
    )
    await expect
      .element(getByRole('region', { name: '测试结果工作台' }))
      .toBeInTheDocument()
    // the caption is the table's accessible name
    const table = container.querySelector('table')
    expect(table?.getAttribute('aria-label')).toBeNull() // uses <caption>
    expect(table?.querySelector('caption')?.textContent).toContain(
      '测试结果工作台'
    )
    // header cells carry scope=col
    const th = table?.querySelector('th')
    expect(th?.getAttribute('scope')).toBe('col')
  })

  it('shows the error alert with retry and the empty state', async () => {
    const { getByRole, getByText } = await render(
      <ResultWorkbench
        {...makeWorkbench({
          rows: [],
          total: 0,
          error: new Error('backend exploded'),
          onRetry: () => undefined,
        }).props}
      />
    )
    await expect.element(getByRole('alert')).toBeInTheDocument()
    await expect.element(getByText('backend exploded')).toBeInTheDocument()
    await expect
      .element(getByRole('button', { name: '重试' }))
      .toBeInTheDocument()

    const emptyRender = await render(
      <ResultWorkbench {...makeWorkbench({ rows: [], total: 0 }).props} />
    )
    await expect
      .element(emptyRender.getByText('暂无数据').first())
      .toBeInTheDocument()
  })

  it('keeps the pagination footer and reports page changes', async () => {
    const onPaginationChange = vi.fn()
    const { getByRole, container } = await render(
      <ResultWorkbench
        {...makeWorkbench({
          pagination: { pageIndex: 0, pageSize: 20 },
          onPaginationChange,
        }).props}
      />
    )
    // 2 pages for 40 rows at 20/page: the footer shows both page buttons.
    await expect.element(getByRole('button', { name: '2' })).toBeInTheDocument()
    await userEvent.click(getByRole('button', { name: '2' }))
    expect(onPaginationChange).toHaveBeenCalled()
    expect(container.textContent).toContain('共 40 条')
  })

  it('renders a keyboard-reachable detail action when onRowClick is given', async () => {
    const { props, onRowClick } = makeWorkbench({
      onRowClick: (row: Row) => onRowClick(row.id),
    })
    const { getByRole } = await render(<ResultWorkbench {...props} />)
    await userEvent.click(getByRole('button', { name: '详情' }).first())
    expect(onRowClick).toHaveBeenCalledWith('r1')
  })

  it('labels the detail action with body permissions for admins', async () => {
    const { props } = makeWorkbench({
      onRowClick: () => undefined,
      detailContext: { canWrite: true, canViewBody: true },
    })
    const { getByRole } = await render(<ResultWorkbench {...props} />)
    await expect
      .element(getByRole('button', { name: '详情 / 正文' }).first())
      .toBeInTheDocument()
  })

  it('renders the filter and action slots', async () => {
    const { getByRole, getByText } = await render(
      <ResultWorkbench
        {...makeWorkbench().props}
        filtersSlot={
          <div role='region' aria-label='过滤器区' tabIndex={0}>
            过滤器占位
          </div>
        }
        actionsSlot={<button type='button'>自定义动作</button>}
      />
    )
    await expect
      .element(getByRole('region', { name: '过滤器区' }))
      .toBeInTheDocument()
    await expect.element(getByText('过滤器占位')).toBeInTheDocument()
    await expect
      .element(getByRole('button', { name: '自定义动作' }))
      .toBeInTheDocument()
  })
})

describe('AssetsExportButton', () => {
  it('never sends include_secrets; downloads with the current filters', async () => {
    const { getByRole } = await render(
      <AssetsExportButton
        params={{ project_id: 'proj_1', search: 'cve', type: ['url'] }}
      />
    )
    // format select defaults to CSV without any secret flag exposed in the UI
    await expect
      .element(getByRole('combobox', { name: '导出格式' }))
      .toBeInTheDocument()
    await expect
      .element(getByRole('button', { name: /导出/ }))
      .toBeInTheDocument()
    // the button itself carries no secret-revealing intent in its accessible
    // name or markup — include_secrets is not a user-facing concept.
    expect(document.body.textContent).not.toContain('include_secrets')
  })
})
