import { type ColumnDef } from '@tanstack/react-table'
import { MoreHorizontalIcon } from 'lucide-react'
import { formatDateTime, formatFromNow } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Switch } from '@/components/ui/switch'
import { StatusBadge } from '@/components/shared'
import { KIND_LABELS, scheduleRuleLabel } from '../utils'

export type ScheduleRowContext = {
  canWrite: boolean
  projectName: (projectId: string) => string
  toggleBusyId?: string | null
  runningId?: string | null
  onToggle: (schedule: Api.Schedule.Schedule, enabled: boolean) => void
  onRun: (schedule: Api.Schedule.Schedule) => void
  onEdit: (schedule: Api.Schedule.Schedule) => void
  onChanges: (schedule: Api.Schedule.Schedule) => void
  onDelete: (schedule: Api.Schedule.Schedule) => void
}

export function buildScheduleColumns(
  context: ScheduleRowContext
): ColumnDef<Api.Schedule.Schedule>[] {
  const selectColumn: ColumnDef<Api.Schedule.Schedule> = {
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
        aria-label={`选择调度 ${row.original.name || `#${row.original.seq}`}`}
        className='translate-y-0.5'
      />
    ),
    enableSorting: false,
    enableHiding: false,
  }

  return [
    ...(context.canWrite ? [selectColumn] : []),
    {
      id: 'name',
      header: '任务名称',
      enableSorting: false,
      cell: ({ row }) => (
        <div className='flex max-w-56 min-w-0 flex-col'>
          <span
            className='truncate font-medium'
            title={row.original.name || '—'}
          >
            {row.original.name || '—'}
          </span>
          <span className='truncate font-mono text-xs text-muted-foreground'>
            #{row.original.seq} · {context.projectName(row.original.project_id)}
          </span>
        </div>
      ),
    },
    {
      id: 'targets',
      header: '目标',
      enableSorting: false,
      cell: ({ row }) => (
        <span
          className='block max-w-48 truncate font-mono text-xs text-muted-foreground'
          title={row.original.targets.join(', ')}
        >
          {row.original.targets.join(', ')}
        </span>
      ),
      meta: { className: 'hidden md:table-cell' },
    },
    {
      id: 'source',
      header: '扫描配置',
      enableSorting: false,
      cell: ({ row }) => (
        <div className='flex flex-col gap-0.5'>
          <Badge variant='outline' className='w-fit font-mono text-xs'>
            {row.original.strategy || row.original.pipeline || '—'}
          </Badge>
          <span className='font-mono text-xs text-muted-foreground'>
            {row.original.preset}
          </span>
        </div>
      ),
      meta: { className: 'hidden w-28 lg:table-cell' },
    },
    {
      id: 'kind',
      header: '计划类型',
      enableSorting: false,
      cell: ({ row }) => (
        <Badge variant='secondary' className='text-xs'>
          {KIND_LABELS[row.original.kind] ?? row.original.kind}
        </Badge>
      ),
      meta: { className: 'hidden w-28 sm:table-cell' },
    },
    {
      id: 'rule',
      header: '执行规则',
      enableSorting: false,
      cell: ({ row }) => (
        <span
          className='block max-w-32 truncate font-mono text-xs'
          title={scheduleRuleLabel(row.original)}
        >
          {row.original.kind === 'once'
            ? row.original.run_at
              ? formatDateTime(row.original.run_at)
              : '—'
            : row.original.cron || '—'}
        </span>
      ),
      meta: { className: 'hidden w-32 md:table-cell' },
    },
    {
      accessorKey: 'last_run_at',
      header: '上次运行',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {row.original.last_run_at
            ? formatFromNow(row.original.last_run_at)
            : '—'}
        </span>
      ),
      meta: { className: 'hidden w-24 lg:table-cell' },
    },
    {
      accessorKey: 'next_run_at',
      header: '下次运行',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {row.original.enabled && row.original.next_run_at
            ? formatFromNow(row.original.next_run_at)
            : '—'}
        </span>
      ),
      meta: { className: 'hidden w-24 xl:table-cell' },
    },
    {
      id: 'run_count',
      header: '次数',
      enableSorting: false,
      cell: ({ row }) => (
        <div className='flex flex-col'>
          <span className='font-mono text-xs tabular-nums'>
            {row.original.run_count}
          </span>
          {row.original.last_error ? (
            <span
              className='max-w-32 truncate text-xs text-destructive'
              title={row.original.last_error}
            >
              {row.original.last_error}
            </span>
          ) : null}
        </div>
      ),
      meta: { className: 'hidden w-20 lg:table-cell' },
    },
    {
      id: 'enabled',
      header: '状态',
      enableSorting: false,
      cell: ({ row }) =>
        context.canWrite ? (
          <Switch
            checked={row.original.enabled}
            disabled={context.toggleBusyId === row.original.id}
            onCheckedChange={(enabled) =>
              context.onToggle(row.original, enabled)
            }
            aria-label={`${row.original.enabled ? '停用' : '启用'}调度`}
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
        const schedule = row.original
        if (!context.canWrite) {
          return (
            <div className='text-end'>
              <Button
                type='button'
                variant='link'
                size='sm'
                className='h-8 px-1'
                onClick={() => context.onChanges(schedule)}
              >
                变更
              </Button>
            </div>
          )
        }
        return (
          <div className='flex items-center justify-end gap-1'>
            <Button
              type='button'
              variant='link'
              size='sm'
              className='h-8 px-1'
              disabled={context.runningId === schedule.id}
              onClick={() => context.onRun(schedule)}
            >
              {context.runningId === schedule.id ? '执行中…' : '执行'}
            </Button>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              className='h-8 px-1'
              disabled={schedule.kind === 'once' && schedule.run_count > 0}
              onClick={() => context.onEdit(schedule)}
            >
              编辑
            </Button>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  type='button'
                  variant='ghost'
                  size='icon'
                  className='size-8'
                  aria-label={`更多调度操作：${schedule.name || `#${schedule.seq}`}`}
                >
                  <MoreHorizontalIcon />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align='end' className='w-32'>
                <DropdownMenuItem onSelect={() => context.onChanges(schedule)}>
                  变更
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  variant='destructive'
                  onSelect={() => context.onDelete(schedule)}
                >
                  删除
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        )
      },
      meta: { className: 'w-40' },
    },
  ]
}
