import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { buildRuleColumns, type RuleRowContext } from './rule-columns'
import { RuleFormDialog } from './rule-form-dialog'

function makeRowContext(
  overrides: Partial<RuleRowContext> = {}
): RuleRowContext {
  return {
    canWrite: true,
    canManageSystem: false,
    scope: 'project',
    onToggle: vi.fn(),
    onEdit: vi.fn(),
    onDelete: vi.fn(),
    ...overrides,
  }
}

function renderCell(column: unknown, rule: Api.Sensitive.Rule) {
  const cell = (column as { cell?: (ctx: unknown) => React.ReactNode }).cell
  return render(
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    <>{cell?.({ row: { original: rule } } as any)}</>
  )
}

const makeRule = (
  overrides: Partial<Api.Sensitive.Rule> = {}
): Api.Sensitive.Rule => ({
  id: 'jwt',
  name: '内置 JWT',
  pattern: 'eyJ[0-9]+',
  severity: 'medium',
  enabled: true,
  source: 'builtin',
  ...overrides,
})

describe('敏感规则行级权限', () => {
  it('viewer rows carry no switch: status renders as a badge and write actions vanish', async () => {
    const columns = buildRuleColumns(makeRowContext({ canWrite: false }))
    const enabledColumn = columns.find((column) => column.id === 'enabled')
    const actionsColumn = columns.find((column) => column.id === 'actions')
    if (!enabledColumn || !actionsColumn) throw new Error('columns missing')

    const { container: enabledDom } = await renderCell(
      enabledColumn,
      makeRule()
    )
    expect(enabledDom.querySelectorAll('[role="switch"]').length).toBe(0)

    const { container: actionsDom } = await renderCell(
      actionsColumn,
      makeRule()
    )
    expect(actionsDom.querySelectorAll('button').length).toBe(0)
  })

  it('project view hides edit/delete for builtin and global rows (override-only)', async () => {
    const context = makeRowContext()
    const columns = buildRuleColumns(context)
    const actionsColumn = columns.find((column) => column.id === 'actions')
    if (!actionsColumn) throw new Error('actions missing')

    const builtinView = await renderCell(
      actionsColumn,
      makeRule({ source: 'builtin' })
    )
    expect(builtinView.container.textContent).toContain('内置规则')

    const globalView = await renderCell(
      actionsColumn,
      makeRule({ source: 'custom', project_id: undefined })
    )
    expect(globalView.container.textContent).toContain('全局规则')

    const projectView = await renderCell(
      actionsColumn,
      makeRule({
        source: 'custom',
        project_id: 'proj_1',
      })
    )
    expect(projectView.container.querySelectorAll('button').length).toBe(2)
  })

  it('global catalog offers edit/delete only to system_admin', async () => {
    const adminColumns = buildRuleColumns(
      makeRowContext({ scope: 'global', canManageSystem: false })
    )
    const adminActions = adminColumns.find((column) => column.id === 'actions')
    if (!adminActions) throw new Error('actions missing')
    const nonRootView = await renderCell(
      adminActions,
      makeRule({ source: 'custom' })
    )
    expect(nonRootView.container.querySelectorAll('button').length).toBe(0)

    const rootColumns = buildRuleColumns(
      makeRowContext({ scope: 'global', canManageSystem: true })
    )
    const rootActions = rootColumns.find((column) => column.id === 'actions')
    if (!rootActions) throw new Error('actions missing')
    const rootView = await renderCell(
      rootActions,
      makeRule({ source: 'custom' })
    )
    expect(rootView.container.querySelectorAll('button').length).toBe(2)
  })

  it('builtins stay read-only in the global catalog even for system_admin', async () => {
    const rootColumns = buildRuleColumns(
      makeRowContext({ scope: 'global', canManageSystem: true })
    )
    const rootActions = rootColumns.find((column) => column.id === 'actions')
    if (!rootActions) throw new Error('actions missing')
    const viewBox = await renderCell(
      rootActions,
      makeRule({ source: 'builtin' })
    )
    expect(viewBox.container.querySelectorAll('button').length).toBe(0)
  })
})

describe('敏感规则创建对话框', () => {
  const baseProps = {
    open: true,
    onOpenChange: () => undefined,
    rule: null,
    scope: 'project' as const,
    projectId: 'proj_1',
    projectOptions: [{ label: '项目一', value: 'proj_1' }],
    saving: false,
  }

  it('blocks save until required fields validate', async () => {
    const onSubmit = vi.fn()
    const { getByRole, getByLabelText, getByText } = await render(
      <RuleFormDialog {...baseProps} onSubmit={onSubmit} />
    )
    await userEvent.click(getByRole('button', { name: '创建规则' }))
    expect(onSubmit).not.toHaveBeenCalled()
    await expect.element(getByText('请填写规则名称')).toBeInTheDocument()

    await userEvent.fill(getByLabelText('规则名称'), '内部 SSO')
    await userEvent.fill(getByLabelText('匹配正则'), '\\bSSO-[0-9]{6}\\b')
    await userEvent.click(getByRole('button', { name: '创建规则' }))
    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({
        name: '内部 SSO',
        pattern: '\\bSSO-[0-9]{6}\\b',
        project_id: 'proj_1',
      }),
      undefined
    )
  })

  it('rejects an empty-string pattern with a live message and does not post', async () => {
    const onSubmit = vi.fn()
    const { getByRole, getByLabelText, getByText } = await render(
      <RuleFormDialog {...baseProps} onSubmit={onSubmit} />
    )
    await userEvent.fill(getByLabelText('规则名称'), 'X')
    await userEvent.fill(getByLabelText('匹配正则'), 'A*')
    await userEvent.click(getByRole('button', { name: '创建规则' }))
    expect(onSubmit).not.toHaveBeenCalled()
    await expect
      .element(getByText('正则不能匹配空字符串（会命中每一处文本）'))
      .toBeInTheDocument()
  })

  it('global scope form sends no project_id and normalizes keywords', async () => {
    const onSubmit = vi.fn()
    const { getByRole, getByLabelText } = await render(
      <RuleFormDialog
        {...baseProps}
        scope='global'
        projectId=''
        projectOptions={[]}
        onSubmit={onSubmit}
      />
    )
    await userEvent.fill(getByLabelText('规则名称'), '全局规则')
    await userEvent.fill(getByLabelText('匹配正则'), 'GLOBAL-[0-9]+')
    await userEvent.fill(getByLabelText(/预筛关键词/), 'GLOBAL, global ,Tok ')
    await userEvent.click(getByRole('button', { name: '创建规则' }))
    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({
        project_id: undefined,
        keywords: ['global', 'tok'],
      }),
      undefined
    )
  })
})
