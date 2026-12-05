import { type ColumnDef } from '@tanstack/react-table'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { SeverityBadge, StatusBadge } from '@/components/shared'

export type RuleScope = 'project' | 'global'

export type RuleRowContext = {
  canWrite: boolean
  /** system_admin：全局目录视图的写操作才有意义 */
  canManageSystem: boolean
  /** 当前列表作用域：global = 全局目录（无项目覆盖），project = 生效视图 */
  scope: RuleScope
  busyId?: string | null
  onToggle: (rule: Api.Sensitive.Rule, enabled: boolean) => void
  onEdit: (rule: Api.Sensitive.Rule) => void
  onDelete: (rule: Api.Sensitive.Rule) => void
}

/** builtin/全局规则共享目录，行级编辑/删除只对“本作用域可写的行”开放。 */
function rowWritable(
  rule: Api.Sensitive.Rule,
  context: RuleRowContext
): boolean {
  if (!context.canWrite) return false
  if (context.scope === 'global') {
    return context.canManageSystem && rule.source === 'custom'
  }
  // 项目视图：builtin/全局自定义只可 override 启停；项目本地行可编辑删除。
  return (
    rule.source === 'custom' &&
    rule.project_id !== undefined &&
    rule.project_id !== null &&
    rule.project_id !== ''
  )
}

export function buildRuleColumns(
  context: RuleRowContext
): ColumnDef<Api.Sensitive.Rule>[] {
  return [
    {
      id: 'name',
      header: '名称',
      enableSorting: false,
      cell: ({ row }) => (
        <div className='flex max-w-64 min-w-0 flex-col'>
          <span
            className='truncate font-medium'
            title={row.original.name || '—'}
          >
            {row.original.name || '—'}
          </span>
          <span
            className='truncate font-mono text-xs text-muted-foreground'
            title={row.original.id}
          >
            {row.original.id}
          </span>
        </div>
      ),
    },
    {
      id: 'pattern',
      header: '匹配正则',
      enableSorting: false,
      cell: ({ row }) => (
        <code
          className='block max-w-72 truncate font-mono text-xs'
          title={row.original.pattern}
        >
          {row.original.pattern}
        </code>
      ),
      meta: { className: 'hidden md:table-cell' },
    },
    {
      id: 'keywords',
      header: '预筛关键词',
      enableSorting: false,
      cell: ({ row }) => {
        const keywords = row.original.keywords ?? []
        return (
          <span
            className='block max-w-44 truncate font-mono text-xs text-muted-foreground'
            title={keywords.join(', ') || '—（全量扫描）'}
          >
            {keywords.length ? keywords.join(', ') : '—（全量扫描）'}
          </span>
        )
      },
      meta: { className: 'hidden lg:table-cell' },
    },
    {
      id: 'severity',
      header: '严重度',
      enableSorting: false,
      cell: ({ row }) => <SeverityBadge severity={row.original.severity} />,
      meta: { className: 'w-20' },
    },
    {
      id: 'source',
      header: '来源',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs text-muted-foreground'>
          {row.original.source === 'builtin' ? '内置' : '自定义'}
          {row.original.project_id
            ? ' · 项目'
            : row.original.source === 'custom'
              ? ' · 全局'
              : ''}
        </span>
      ),
      meta: { className: 'hidden sm:table-cell w-24' },
    },
    {
      id: 'enabled',
      header: '状态',
      enableSorting: false,
      cell: ({ row }) =>
        context.canWrite ? (
          <Switch
            checked={row.original.enabled}
            disabled={context.busyId === row.original.id}
            onCheckedChange={(enabled) =>
              context.onToggle(row.original, enabled)
            }
            aria-label={`${row.original.enabled ? '停用' : '启用'}规则 ${row.original.name}`}
          />
        ) : (
          <StatusBadge status={row.original.enabled ? 'enabled' : 'disabled'} />
        ),
      meta: { className: 'w-20' },
    },
    {
      id: 'actions',
      header: () => <span className='sr-only'>操作</span>,
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) => {
        const rule = row.original
        if (!context.canWrite) return <span className='sr-only'>只读</span>
        const writable = rowWritable(rule, context)
        return (
          <div className='flex items-center justify-end gap-1'>
            {writable ? (
              <>
                <Button
                  type='button'
                  variant='ghost'
                  size='sm'
                  className='h-8 px-1'
                  onClick={() => context.onEdit(rule)}
                >
                  编辑
                </Button>
                <Button
                  type='button'
                  variant='ghost'
                  size='sm'
                  className='h-8 px-1 text-destructive hover:text-destructive'
                  onClick={() => context.onDelete(rule)}
                >
                  删除
                </Button>
              </>
            ) : (
              <span className='text-xs text-muted-foreground'>
                {rule.source === 'builtin' ? '内置规则' : '全局规则'}
              </span>
            )}
          </div>
        )
      },
      meta: { className: 'w-32 text-right' },
    },
  ]
}
