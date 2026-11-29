import { useState } from 'react'
import type { ColumnDef } from '@tanstack/react-table'
import {
  fetchDeleteIntelMonitor,
  fetchRunIntelMonitor,
  fetchSetIntelMonitorEnabled,
} from '@/api'
import {
  MoreHorizontalIcon,
  PlayIcon,
  PlusIcon,
  RotateCwIcon,
} from 'lucide-react'
import { toast } from 'sonner'
import { formatFromNow } from '@/lib/format'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Switch } from '@/components/ui/switch'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { StatusBadge } from '@/components/shared'
import { MONITOR_KIND_LABELS, monitorLabel } from '../utils'
import { MonitorDetailSheet } from './monitor-detail-sheet'
import { MonitorFormDialog } from './monitor-form-dialog'

type MonitorsTabProps = {
  canWrite: boolean
  monitors: Api.Intel.Monitor[]
  isLoading: boolean
  isFetching: boolean
  isError: boolean
  error: unknown
  onRefresh: () => void
}

type MonitorRowContext = {
  canWrite: boolean
  toggleBusyId: string | null
  runningId: string | null
  onToggle: (monitor: Api.Intel.Monitor, enabled: boolean) => void
  onRun: (monitor: Api.Intel.Monitor) => void
  onEdit: (monitor: Api.Intel.Monitor) => void
  onDetail: (monitor: Api.Intel.Monitor) => void
  onDelete: (monitor: Api.Intel.Monitor) => void
}

function buildColumns(
  context: MonitorRowContext
): ColumnDef<Api.Intel.Monitor>[] {
  return [
    {
      id: 'seq',
      header: 'ID',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='font-mono text-xs text-muted-foreground tabular-nums'>
          {row.original.seq}
        </span>
      ),
      meta: { className: 'w-14' },
    },
    {
      id: 'name',
      header: '监控',
      enableSorting: false,
      cell: ({ row }) => (
        <button
          type='button'
          className='flex max-w-64 min-w-0 flex-col text-start'
          onClick={() => context.onDetail(row.original)}
        >
          <span
            className='truncate font-medium text-primary hover:underline'
            title={monitorLabel(row.original)}
          >
            {monitorLabel(row.original)}
          </span>
          <span className='truncate font-mono text-xs text-muted-foreground'>
            {row.original.query}
          </span>
        </button>
      ),
      meta: { className: 'min-w-48' },
    },
    {
      id: 'kind',
      header: '类型',
      enableSorting: false,
      cell: ({ row }) => (
        <Badge
          variant={row.original.kind === 'github' ? 'outline' : 'secondary'}
          className='text-xs'
        >
          {MONITOR_KIND_LABELS[row.original.kind] ?? row.original.kind}
        </Badge>
      ),
      meta: { className: 'w-28' },
    },
    {
      id: 'cron',
      header: 'Cron',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='font-mono text-xs'>{row.original.cron}</span>
      ),
      meta: { className: 'hidden w-32 md:table-cell' },
    },
    {
      id: 'run_count',
      header: '次数',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='font-mono text-xs tabular-nums'>
          {row.original.run_count}
        </span>
      ),
      meta: { className: 'hidden w-16 sm:table-cell' },
    },
    {
      id: 'last_run_at',
      header: '上次运行',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {formatFromNow(row.original.last_run_at)}
        </span>
      ),
      meta: { className: 'hidden w-24 lg:table-cell' },
    },
    {
      id: 'next_run_at',
      header: '下次运行',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {row.original.enabled ? formatFromNow(row.original.next_run_at) : '—'}
        </span>
      ),
      meta: { className: 'hidden w-24 xl:table-cell' },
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
            aria-label={`${row.original.enabled ? '停用' : '启用'}监控`}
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
      cell: ({ row }) => (
        <div className='flex items-center justify-end gap-1'>
          <Button
            type='button'
            variant='link'
            size='sm'
            className='hidden h-8 px-1 sm:inline-flex'
            onClick={() => context.onDetail(row.original)}
          >
            结果
          </Button>
          {context.canWrite ? (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  type='button'
                  variant='ghost'
                  size='icon'
                  className='size-8'
                  aria-label={`更多监控操作：${monitorLabel(row.original)}`}
                >
                  <MoreHorizontalIcon />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align='end' className='w-32'>
                <DropdownMenuItem
                  onSelect={() => context.onDetail(row.original)}
                >
                  结果
                </DropdownMenuItem>
                <DropdownMenuItem
                  disabled={context.runningId === row.original.id}
                  onSelect={() => context.onRun(row.original)}
                >
                  <PlayIcon />
                  {context.runningId === row.original.id
                    ? '执行中…'
                    : '立即执行'}
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={() => context.onEdit(row.original)}>
                  编辑
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  variant='destructive'
                  onSelect={() => context.onDelete(row.original)}
                >
                  删除
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          ) : null}
        </div>
      ),
      meta: { className: 'w-10 sm:w-32' },
    },
  ]
}

/** 定时情报监控列表 */
export function MonitorsTab({
  canWrite,
  monitors,
  isLoading,
  isFetching,
  isError,
  error,
  onRefresh,
}: MonitorsTabProps) {
  const [pagination, setPagination] = useState({
    pageIndex: 0,
    pageSize: 10,
  })
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Api.Intel.Monitor | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Api.Intel.Monitor | null>(
    null
  )
  const [detailTarget, setDetailTarget] = useState<Api.Intel.Monitor | null>(
    null
  )
  const [toggleBusyId, setToggleBusyId] = useState<string | null>(null)
  const [runningId, setRunningId] = useState<string | null>(null)
  const [deleting, setDeleting] = useState(false)

  const pageCount = Math.max(
    1,
    Math.ceil(monitors.length / pagination.pageSize)
  )
  const safePageIndex = Math.min(pagination.pageIndex, pageCount - 1)
  const paged = monitors.slice(
    safePageIndex * pagination.pageSize,
    (safePageIndex + 1) * pagination.pageSize
  )

  async function toggle(monitor: Api.Intel.Monitor, enabled: boolean) {
    setToggleBusyId(monitor.id)
    try {
      await fetchSetIntelMonitorEnabled(monitor.id, enabled)
      toast.success(enabled ? '已启用监控' : '已停用监控')
      onRefresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '切换监控状态失败'))
    } finally {
      setToggleBusyId(null)
    }
  }

  async function run(monitor: Api.Intel.Monitor) {
    if (runningId) return
    setRunningId(monitor.id)
    try {
      await fetchRunIntelMonitor(monitor.id)
      toast.success('监控已执行')
      onRefresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '执行监控失败'))
    } finally {
      setRunningId(null)
    }
  }

  async function remove() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await fetchDeleteIntelMonitor(deleteTarget.id)
      toast.success('监控已删除')
      setDeleteTarget(null)
      onRefresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '删除监控失败'))
    } finally {
      setDeleting(false)
    }
  }

  const columns = buildColumns({
    canWrite,
    toggleBusyId,
    runningId,
    onToggle: (monitor, enabled) => void toggle(monitor, enabled),
    onRun: (monitor) => void run(monitor),
    onEdit: (monitor) => {
      setEditing(monitor)
      setFormOpen(true)
    },
    onDetail: setDetailTarget,
    onDelete: setDeleteTarget,
  })

  return (
    <div className='flex flex-col gap-4'>
      <div className='flex flex-wrap items-center gap-2'>
        {canWrite ? (
          <Button
            type='button'
            size='sm'
            onClick={() => {
              setEditing(null)
              setFormOpen(true)
            }}
          >
            <PlusIcon />
            新建监控
          </Button>
        ) : null}
        <Button
          type='button'
          variant='ghost'
          size='sm'
          onClick={onRefresh}
          disabled={isFetching}
        >
          <RotateCwIcon className={isFetching ? 'animate-spin' : ''} />
          刷新
        </Button>
        <span className='text-xs text-muted-foreground'>
          {monitors.length} 个监控 ·{' '}
          {monitors.filter((item) => item.enabled).length} 个启用
        </span>
      </div>

      <ServerDataTable
        caption='情报监控任务列表'
        columns={columns}
        data={paged}
        total={monitors.length}
        pagination={{ pageIndex: safePageIndex, pageSize: pagination.pageSize }}
        onPaginationChange={(updater) => {
          const next =
            typeof updater === 'function'
              ? updater({
                  pageIndex: safePageIndex,
                  pageSize: pagination.pageSize,
                })
              : updater
          setPagination(next)
        }}
        isLoading={isLoading}
        isFetching={isFetching}
        error={isError && error instanceof Error ? error : null}
        onRetry={onRefresh}
        emptyMessage='暂无监控任务，新建后系统会按 Cron 周期自动检索并记录新增结果'
        getRowId={(row) => row.id}
      />

      <MonitorFormDialog
        open={formOpen}
        onOpenChange={(open) => {
          setFormOpen(open)
          if (!open) setEditing(null)
        }}
        monitor={editing}
        onSaved={onRefresh}
      />

      <MonitorDetailSheet
        monitor={detailTarget}
        onOpenChange={(open) => {
          if (!open) setDetailTarget(null)
        }}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null)
        }}
        title='删除监控'
        desc={
          deleteTarget
            ? `确认删除「${monitorLabel(deleteTarget)}」及其历史结果？该操作不可恢复。`
            : ''
        }
        confirmText='删除'
        destructive
        isLoading={deleting}
        handleConfirm={() => void remove()}
      />
    </div>
  )
}
