import { Link } from '@tanstack/react-router'
import { type ColumnDef } from '@tanstack/react-table'
import { Badge } from '@/components/ui/badge'
import { Checkbox } from '@/components/ui/checkbox'
import { formatFromNow, projectScopeList } from '../utils'
import {
  ProjectsRowActions,
  type ProjectRowContext,
} from './projects-row-actions'

/** 项目列表列定义。回调经 context 注入，这里不直接触碰路由或 mutation。 */
export function buildProjectsColumns(
  context: ProjectRowContext
): ColumnDef<Api.Project.Project>[] {
  const { canWrite } = context

  const selectColumn: ColumnDef<Api.Project.Project> = {
    id: 'select',
    header: ({ table }) => (
      <Checkbox
        checked={
          table.getIsAllPageRowsSelected() ||
          (table.getIsSomePageRowsSelected() && 'indeterminate')
        }
        onCheckedChange={(value) => table.toggleAllPageRowsSelected(!!value)}
        aria-label='全选本页'
        className='translate-y-0.5'
      />
    ),
    cell: ({ row }) => (
      <Checkbox
        checked={row.getIsSelected()}
        onCheckedChange={(value) => row.toggleSelected(!!value)}
        aria-label={`选择项目 ${row.original.name}`}
        className='translate-y-0.5'
      />
    ),
    enableSorting: false,
    enableHiding: false,
  }

  return [
    ...(canWrite ? [selectColumn] : []),
    {
      accessorKey: 'name',
      header: '项目名称',
      enableSorting: false,
      cell: ({ row }) => {
        const project = row.original
        return (
          <div className='flex max-w-64 min-w-0 flex-col'>
            <Link
              to='/projects/$projectId'
              params={{ projectId: String(project.seq) }}
              viewTransition
              className='truncate font-medium text-primary hover:underline'
            >
              {project.name}
            </Link>
            <span className='truncate font-mono text-xs text-muted-foreground'>
              #{project.seq} · {project.group || '未分组'}
            </span>
          </div>
        )
      },
    },
    {
      id: 'scope',
      header: '范围约束',
      enableSorting: false,
      cell: ({ row }) => {
        const scope = projectScopeList(row.original)
        if (!scope.length)
          return <span className='text-sm text-muted-foreground'>未设置</span>
        const shown = scope.slice(0, 2)
        return (
          <div className='flex max-w-64 flex-wrap items-center gap-1'>
            {shown.map((entry) => (
              <Badge
                key={entry}
                variant='outline'
                className='max-w-40 truncate font-mono text-xs'
                title={entry}
              >
                {entry}
              </Badge>
            ))}
            {scope.length > shown.length && (
              <span
                className='text-xs text-muted-foreground'
                title={scope.join('\n')}
              >
                +{scope.length - shown.length}
              </span>
            )}
          </div>
        )
      },
    },
    {
      id: 'scans',
      header: '任务数',
      enableSorting: false,
      cell: ({ row }) => {
        const total = context.scanTotals[row.original.id]
        const unavailable = context.scanStatsUnavailable || total === undefined
        return (
          <span
            className={
              unavailable ? 'text-xs text-muted-foreground' : 'tabular-nums'
            }
            title={unavailable ? '任务统计暂不可用，请稍后重试' : undefined}
          >
            {unavailable ? '暂不可用' : total.toLocaleString('zh-CN')}
          </span>
        )
      },
      meta: { className: 'w-24' },
    },
    {
      id: 'egress',
      header: '出站代理',
      enableSorting: false,
      cell: ({ row }) => (
        <span
          className='block max-w-40 truncate text-sm text-muted-foreground'
          title={context.proxyLabel(row.original)}
        >
          {context.proxyLabel(row.original)}
        </span>
      ),
    },
    {
      accessorKey: 'created_at',
      header: '创建时间',
      enableSorting: false,
      cell: ({ row }) => (
        <span
          className='text-sm whitespace-nowrap text-muted-foreground'
          title={row.original.created_at}
        >
          {formatFromNow(row.original.created_at)}
        </span>
      ),
      meta: { className: 'w-28' },
    },
    {
      id: 'actions',
      header: () => <span className='sr-only'>操作</span>,
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) => (
        <div className='text-end'>
          <ProjectsRowActions project={row.original} context={context} />
        </div>
      ),
      meta: { className: 'w-20' },
    },
  ]
}
