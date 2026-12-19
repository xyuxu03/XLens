import { Link } from '@tanstack/react-router'
import { type ColumnDef } from '@tanstack/react-table'
import {
  formatDateTime,
  formatDuration,
  formatFromNow,
  progressPercent,
} from '@/lib/format'
import { Checkbox } from '@/components/ui/checkbox'
import { StatusBadge } from '@/components/shared'
import {
  scanTargetCount,
  scanTargetPreview,
  strategyVisual,
  targetPreviewSummary,
} from '../utils'
import { ScansRowActions, type ScanRowContext } from './scans-row-actions'

type ScanColumnContext = ScanRowContext & {
  /** 项目 id → 名称 */
  projectName: (projectId: string) => string
  /** pipeline → 策略标题 */
  strategyTitle: (pipeline: string) => string
}

/** 扫描任务列表列定义；回调经 context 注入，不直接触碰路由或 mutation */
export function buildScanColumns(
  context: ScanColumnContext
): ColumnDef<Api.Scan.Scan>[] {
  const { canWrite, projectName, strategyTitle } = context

  const selectColumn: ColumnDef<Api.Scan.Scan> = {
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
        aria-label={`选择任务 ${row.original.name || `#${row.original.seq}`}`}
        className='translate-y-0.5'
      />
    ),
    enableSorting: false,
    enableHiding: false,
  }

  return [
    ...(canWrite ? [selectColumn] : []),
    {
      accessorKey: 'seq',
      header: 'ID',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='font-mono text-xs text-muted-foreground tabular-nums'>
          #{row.original.seq}
        </span>
      ),
      meta: { className: 'hidden w-16 md:table-cell' },
    },
    {
      id: 'name',
      header: '任务',
      enableSorting: false,
      cell: ({ row }) => {
        const scan = row.original
        const visual = strategyVisual(scan.pipeline)
        const Icon = visual.icon
        const name = scan.name?.trim()
        const strategy = strategyTitle(scan.pipeline)
        // 后端默认任务名就是策略标题，重复展示没有信息量
        const secondary = name && name !== strategy ? strategy : scan.pipeline
        return (
          <div className='flex max-w-44 min-w-0 flex-col gap-0.5 sm:max-w-64'>
            <Link
              to='/scans/$scanId'
              params={{ scanId: String(scan.seq) }}
              viewTransition
              className='truncate font-medium text-primary hover:underline'
              title={name || strategy}
            >
              {name || strategy}
            </Link>
            <span className='flex items-center gap-1 truncate text-xs text-muted-foreground'>
              <Icon
                aria-hidden='true'
                className={`size-3.5 ${visual.className}`}
              />
              <span className='font-mono'>{secondary}</span>
            </span>
          </div>
        )
      },
    },
    {
      id: 'targets',
      header: '目标',
      enableSorting: false,
      cell: ({ row }) => {
        const scan = row.original
        const total = scanTargetCount(scan)
        const preview = scanTargetPreview(scan, 3)
        const summary = targetPreviewSummary(preview, total, 1)
        const title =
          preview.length > 0
            ? [
                preview.join('\n'),
                typeof total === 'number' ? `共 ${total} 个目标` : null,
              ]
                .filter(Boolean)
                .join('\n')
            : typeof total === 'number' && total > 0
              ? `共 ${total} 个目标`
              : undefined
        return (
          <span
            className='block max-w-44 truncate font-mono text-xs text-muted-foreground tabular-nums'
            title={title}
          >
            {summary}
          </span>
        )
      },
      meta: { className: 'hidden lg:table-cell' },
    },
    {
      id: 'project',
      header: '所属项目',
      enableSorting: false,
      cell: ({ row }) => (
        <span
          className='block max-w-36 truncate text-sm text-muted-foreground'
          title={projectName(row.original.project_id)}
        >
          {projectName(row.original.project_id)}
        </span>
      ),
      meta: { className: 'hidden xl:table-cell' },
    },
    {
      accessorKey: 'status',
      header: '状态',
      enableSorting: false,
      cell: ({ row }) => <StatusBadge status={row.original.status} />,
      meta: { className: 'hidden w-24 xl:table-cell' },
    },
    {
      id: 'progress',
      header: '进度',
      enableSorting: false,
      cell: ({ row }) => {
        const done = row.original.progress?.done ?? 0
        const total = row.original.progress?.total_jobs ?? 0
        const percent = progressPercent(done, total)
        return (
          <div className='flex items-center gap-2'>
            <div
              role='progressbar'
              aria-valuenow={percent}
              aria-valuemin={0}
              aria-valuemax={100}
              aria-label='扫描进度'
              className='h-1.5 w-20 shrink-0 overflow-hidden rounded-full bg-muted'
            >
              <div
                className='h-full rounded-full bg-primary transition-all'
                style={{ width: `${percent}%` }}
              />
            </div>
            <span className='shrink-0 font-mono text-xs text-muted-foreground tabular-nums'>
              {done}/{total}
            </span>
          </div>
        )
      },
      meta: { className: 'hidden w-36 sm:table-cell' },
    },
    {
      id: 'findings',
      header: '发现',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='tabular-nums'>
          {(row.original.progress?.findings ?? 0).toLocaleString('zh-CN')}
        </span>
      ),
      meta: { className: 'hidden w-16 text-end lg:table-cell' },
    },
    {
      id: 'duration',
      header: '耗时',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='font-mono text-xs whitespace-nowrap text-muted-foreground tabular-nums'>
          {formatDuration(row.original.started_at, row.original.finished_at)}
        </span>
      ),
      meta: { className: 'hidden w-24 xl:table-cell' },
    },
    {
      accessorKey: 'created_at',
      header: '创建',
      enableSorting: false,
      cell: ({ row }) => (
        <time
          dateTime={row.original.created_at}
          className='text-sm whitespace-nowrap text-muted-foreground tabular-nums'
          title={formatDateTime(row.original.created_at)}
        >
          {formatFromNow(row.original.created_at)}
        </time>
      ),
      meta: { className: 'hidden w-24 md:table-cell' },
    },
    {
      id: 'actions',
      header: () => <span className='sr-only'>操作</span>,
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) => (
        <ScansRowActions scan={row.original} context={context} />
      ),
      meta: { className: 'w-32' },
    },
  ]
}
