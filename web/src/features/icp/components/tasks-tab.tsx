import { useEffect, useMemo, useState } from 'react'
import type { ColumnDef } from '@tanstack/react-table'
import {
  fetchBatchExportICPTasks,
  fetchBatchICPTasks,
  fetchDeleteICPTask,
  fetchExportICPTask,
  fetchRetryICPTask,
  fetchStopICPTask,
} from '@/api'
import {
  DownloadIcon,
  MoreHorizontalIcon,
  PlusIcon,
  RotateCwIcon,
} from 'lucide-react'
import { toast } from 'sonner'
import { downloadBlob } from '@/lib/download'
import { formatDateTime, formatDuration } from '@/lib/format'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { BulkActionBar, StatusBadge } from '@/components/shared'
import { ICP_STATUS_LABELS, ICP_QUERY_TYPE_LABELS } from '../utils'
import { TaskDetailSheet } from './task-detail-sheet'
import { TaskFormDialog } from './task-form-dialog'

const ALL = '__all__'

type FiltersPatch = {
  project_id?: string
  status?: string
  q?: string
  page?: number
  pageSize?: number
}

type TasksTabProps = {
  canWrite: boolean
  tasks: Api.Enrich.Task[]
  total: number
  stats?: Record<Api.Enrich.TaskStatus, number>
  projects: Api.Project.Project[]
  projectId: string
  status: string
  q: string
  page: number
  pageSize: number
  isLoading: boolean
  isFetching: boolean
  isError: boolean
  error: unknown
  onFiltersChange: (patch: FiltersPatch) => void
  onRefresh: () => void
}

type TaskRowContext = {
  canWrite: boolean
  projectName: (projectId?: string) => string
  exporting: string | null
  busyId: string | null
  onDetail: (task: Api.Enrich.Task) => void
  onStop: (task: Api.Enrich.Task) => void
  onRetry: (task: Api.Enrich.Task) => void
  onDelete: (task: Api.Enrich.Task) => void
  onExport: (task: Api.Enrich.Task, format: 'csv' | 'json') => void
}

function buildColumns(context: TaskRowContext): ColumnDef<Api.Enrich.Task>[] {
  const selectColumn: ColumnDef<Api.Enrich.Task> = {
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
        aria-label={`选择任务 #${row.original.seq}`}
        className='translate-y-0.5'
      />
    ),
    enableSorting: false,
    enableHiding: false,
  }

  return [
    ...(context.canWrite ? [selectColumn] : []),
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
      id: 'query',
      header: '查询内容',
      enableSorting: false,
      cell: ({ row }) => (
        <button
          type='button'
          className='flex max-w-64 min-w-0 flex-col text-start'
          onClick={() => context.onDetail(row.original)}
        >
          <span
            className='truncate font-mono text-sm font-medium text-primary hover:underline'
            title={row.original.query}
          >
            {row.original.query}
          </span>
          <span className='truncate text-xs text-muted-foreground'>
            {ICP_QUERY_TYPE_LABELS[row.original.query_type] ??
              row.original.query_type}
            {row.original.name ? ` · ${row.original.name}` : ''}
          </span>
        </button>
      ),
      meta: { className: 'min-w-48' },
    },
    {
      id: 'project',
      header: '项目',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='block max-w-40 truncate text-xs text-muted-foreground'>
          {context.projectName(row.original.project_id)}
        </span>
      ),
      meta: { className: 'hidden w-36 md:table-cell' },
    },
    {
      id: 'status',
      header: '状态',
      enableSorting: false,
      cell: ({ row }) => <StatusBadge status={row.original.status} />,
      meta: { className: 'w-28' },
    },
    {
      id: 'records',
      header: '记录 / 总数',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='font-mono text-xs tabular-nums'>
          {row.original.record_count.toLocaleString('zh-CN')}
          <span className='text-muted-foreground'>
            {' '}
            / {row.original.total.toLocaleString('zh-CN')}
          </span>
        </span>
      ),
      meta: { className: 'hidden w-28 sm:table-cell' },
    },
    {
      id: 'pages',
      header: '页数',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='font-mono text-xs text-muted-foreground tabular-nums'>
          {row.original.pages} / {row.original.max_pages ?? '—'}
        </span>
      ),
      meta: { className: 'hidden w-20 lg:table-cell' },
    },
    {
      id: 'created_at',
      header: '创建时间',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {formatDateTime(row.original.created_at)}
        </span>
      ),
      meta: { className: 'hidden w-36 lg:table-cell' },
    },
    {
      id: 'duration',
      header: '耗时',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='font-mono text-xs whitespace-nowrap text-muted-foreground'>
          {formatDuration(row.original.started_at, row.original.finished_at)}
        </span>
      ),
      meta: { className: 'hidden w-24 xl:table-cell' },
    },
    {
      id: 'actions',
      header: () => <span className='sr-only'>操作</span>,
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) => {
        const task = row.original
        const canStop = task.status === 'pending' || task.status === 'running'
        const canRetry = task.status === 'failed' || task.status === 'stopped'
        return (
          <div className='flex items-center justify-end gap-1'>
            <Button
              type='button'
              variant='link'
              size='sm'
              className='hidden h-8 px-1 sm:inline-flex'
              onClick={() => context.onDetail(task)}
            >
              详情
            </Button>
            {canStop ? (
              <Button
                type='button'
                variant='ghost'
                size='sm'
                className='hidden h-8 px-1 sm:inline-flex'
                disabled={context.busyId === task.id}
                onClick={() => context.onStop(task)}
              >
                {context.busyId === task.id ? '停止中…' : '停止'}
              </Button>
            ) : null}
            {canRetry ? (
              <Button
                type='button'
                variant='ghost'
                size='sm'
                className='hidden h-8 px-1 sm:inline-flex'
                disabled={context.busyId === task.id}
                onClick={() => context.onRetry(task)}
              >
                {context.busyId === task.id ? '重试中…' : '重试'}
              </Button>
            ) : null}
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  type='button'
                  variant='ghost'
                  size='icon'
                  className='size-8'
                  aria-label={`更多任务操作：#${task.seq}`}
                >
                  <MoreHorizontalIcon />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align='end' className='w-36'>
                <DropdownMenuItem onSelect={() => context.onDetail(task)}>
                  详情
                </DropdownMenuItem>
                {canStop ? (
                  <DropdownMenuItem
                    disabled={context.busyId === task.id}
                    onSelect={() => context.onStop(task)}
                  >
                    停止
                  </DropdownMenuItem>
                ) : null}
                {canRetry ? (
                  <DropdownMenuItem
                    disabled={context.busyId === task.id}
                    onSelect={() => context.onRetry(task)}
                  >
                    重试
                  </DropdownMenuItem>
                ) : null}
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  disabled={context.exporting === `${task.id}:csv`}
                  onSelect={() => context.onExport(task, 'csv')}
                >
                  <DownloadIcon />
                  导出 CSV
                </DropdownMenuItem>
                <DropdownMenuItem
                  disabled={context.exporting === `${task.id}:json`}
                  onSelect={() => context.onExport(task, 'json')}
                >
                  <DownloadIcon />
                  导出 JSON
                </DropdownMenuItem>
                {context.canWrite ? (
                  <>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      variant='destructive'
                      onSelect={() => context.onDelete(task)}
                    >
                      删除任务
                    </DropdownMenuItem>
                  </>
                ) : null}
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        )
      },
      meta: { className: 'w-10 sm:w-40' },
    },
  ]
}

/** ICP 异步任务列表：轮询、停止、重试、导出与批量操作 */
export function TasksTab({
  canWrite,
  tasks,
  total,
  stats,
  projects,
  projectId,
  status,
  q,
  page,
  pageSize,
  isLoading,
  isFetching,
  isError,
  error,
  onFiltersChange,
  onRefresh,
}: TasksTabProps) {
  const [searchText, setSearchText] = useState(q)
  const [prevQ, setPrevQ] = useState(q)
  if (q !== prevQ) {
    setPrevQ(q)
    setSearchText(q)
  }

  useEffect(() => {
    if (searchText === q) return
    const timer = setTimeout(
      () => onFiltersChange({ q: searchText, page: 1 }),
      350
    )
    return () => clearTimeout(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [searchText, q])

  const [rowSelection, setRowSelection] = useState<Record<string, boolean>>({})
  const [formOpen, setFormOpen] = useState(false)
  const [detailTarget, setDetailTarget] = useState<Api.Enrich.Task | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Api.Enrich.Task | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [busyId, setBusyId] = useState<string | null>(null)
  const [exporting, setExporting] = useState<string | null>(null)
  const [batchBusy, setBatchBusy] = useState<
    'stop' | 'retry' | 'delete' | 'export' | null
  >(null)
  const [batchDeleteOpen, setBatchDeleteOpen] = useState(false)

  const projectNames = useMemo(() => {
    const map: Record<string, string> = {}
    for (const project of projects) map[project.id] = project.name
    return map
  }, [projects])

  const selected = useMemo(
    () => tasks.filter((task) => rowSelection[task.id]),
    [tasks, rowSelection]
  )

  const hasFilters = Boolean(projectId || status || q)

  function projectName(id?: string) {
    if (!id) return '—'
    return projectNames[id] ?? id
  }

  async function stopTask(task: Api.Enrich.Task) {
    setBusyId(task.id)
    try {
      await fetchStopICPTask(task.id)
      toast.success('任务已停止')
      onRefresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '停止任务失败'))
    } finally {
      setBusyId(null)
    }
  }

  async function retryTask(task: Api.Enrich.Task) {
    setBusyId(task.id)
    try {
      await fetchRetryICPTask(task.id)
      toast.success('任务已重新入队')
      onRefresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '重试任务失败'))
    } finally {
      setBusyId(null)
    }
  }

  async function exportTask(task: Api.Enrich.Task, format: 'csv' | 'json') {
    setExporting(`${task.id}:${format}`)
    try {
      const blob = await fetchExportICPTask(task.id, format)
      downloadBlob(blob, `icp-${task.seq}.${format}`)
      toast.success(`已导出 ${format.toUpperCase()}`)
    } catch (error) {
      toast.error(getErrorMessage(error, '导出失败'))
    } finally {
      setExporting(null)
    }
  }

  async function removeTask() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await fetchDeleteICPTask(deleteTarget.id)
      toast.success('任务已删除')
      setDeleteTarget(null)
      onRefresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '删除任务失败'))
    } finally {
      setDeleting(false)
    }
  }

  async function runBatch(action: 'stop' | 'retry' | 'delete') {
    if (!selected.length || batchBusy) return
    setBatchBusy(action)
    try {
      const result = await fetchBatchICPTasks({
        action,
        ids: selected.map((task) => task.id),
      })
      if (result.failed > 0) {
        toast.warning(`成功 ${result.succeeded} 项，失败 ${result.failed} 项`)
      } else {
        const label =
          action === 'delete' ? '删除' : action === 'stop' ? '停止' : '重试'
        toast.success(`已${label} ${result.succeeded} 项`)
      }
      setRowSelection({})
      setBatchDeleteOpen(false)
      onRefresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '批量操作失败'))
    } finally {
      setBatchBusy(null)
    }
  }

  async function batchExport() {
    if (!selected.length || batchBusy) return
    setBatchBusy('export')
    try {
      const blob = await fetchBatchExportICPTasks(
        selected.map((task) => task.id)
      )
      downloadBlob(blob, `icp-tasks-${Date.now()}.csv`)
      toast.success(`已导出 ${selected.length} 个任务的记录`)
    } catch (error) {
      toast.error(getErrorMessage(error, '批量导出失败'))
    } finally {
      setBatchBusy(null)
    }
  }

  const columns = buildColumns({
    canWrite,
    projectName,
    exporting,
    busyId,
    onDetail: setDetailTarget,
    onStop: (task) => void stopTask(task),
    onRetry: (task) => void retryTask(task),
    onDelete: setDeleteTarget,
    onExport: (task, format) => void exportTask(task, format),
  })

  return (
    <div className='flex flex-col gap-4'>
      <div className='flex flex-wrap items-center gap-2'>
        {canWrite ? (
          <Button type='button' size='sm' onClick={() => setFormOpen(true)}>
            <PlusIcon />
            新建任务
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

        <Select
          value={projectId || ALL}
          onValueChange={(value) =>
            onFiltersChange({
              project_id: value === ALL ? '' : value,
              page: 1,
            })
          }
        >
          <SelectTrigger size='sm' className='w-44' aria-label='按项目筛选'>
            <SelectValue placeholder='全部项目' />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>全部项目</SelectItem>
            {projects.map((project) => (
              <SelectItem key={project.id} value={project.id}>
                {project.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        <Select
          value={status || ALL}
          onValueChange={(value) =>
            onFiltersChange({ status: value === ALL ? '' : value, page: 1 })
          }
        >
          <SelectTrigger size='sm' className='w-32' aria-label='按状态筛选'>
            <SelectValue placeholder='全部状态' />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>全部状态</SelectItem>
            {Object.entries(ICP_STATUS_LABELS).map(([value, label]) => (
              <SelectItem key={value} value={value}>
                {label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        <Input
          value={searchText}
          onChange={(event) => setSearchText(event.target.value)}
          placeholder='搜索查询内容'
          aria-label='搜索 ICP 任务'
          className='h-9 w-full max-w-64'
        />

        {hasFilters ? (
          <Button
            type='button'
            variant='ghost'
            size='sm'
            onClick={() =>
              onFiltersChange({ project_id: '', status: '', q: '', page: 1 })
            }
          >
            重置
          </Button>
        ) : null}

        <span className='ms-auto flex flex-wrap items-center gap-2 text-xs text-muted-foreground'>
          {stats ? (
            <>
              <span>等待 {stats.pending ?? 0}</span>
              <span>运行 {stats.running ?? 0}</span>
              <span>完成 {stats.completed ?? 0}</span>
              <span>失败 {stats.failed ?? 0}</span>
              <span>停止 {stats.stopped ?? 0}</span>
            </>
          ) : null}
        </span>
      </div>

      <ServerDataTable
        caption='ICP 异步任务列表'
        columns={columns}
        data={tasks}
        total={total}
        pagination={{ pageIndex: page - 1, pageSize }}
        onPaginationChange={(updater) => {
          const next =
            typeof updater === 'function'
              ? updater({ pageIndex: page - 1, pageSize })
              : updater
          onFiltersChange({
            page: Math.max(1, next.pageIndex + 1),
            pageSize: next.pageSize,
          })
        }}
        isLoading={isLoading}
        isFetching={isFetching}
        error={isError && error instanceof Error ? error : null}
        onRetry={onRefresh}
        emptyMessage={
          hasFilters
            ? '当前筛选条件下没有匹配的 ICP 任务'
            : '还没有 ICP 查询任务，新建后系统会异步抓取备案记录'
        }
        getRowId={(row) => row.id}
        rowSelection={canWrite ? rowSelection : undefined}
        onRowSelectionChange={canWrite ? setRowSelection : undefined}
        bulkActions={
          canWrite ? (
            <BulkActionBar
              selectedCount={selected.length}
              onClearSelection={() => setRowSelection({})}
              notice={`当前选择仅覆盖已加载的行（共 ${total} 条）`}
            >
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={batchBusy !== null}
                onClick={() => void runBatch('stop')}
              >
                批量停止
              </Button>
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={batchBusy !== null}
                onClick={() => void runBatch('retry')}
              >
                批量重试
              </Button>
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={batchBusy !== null}
                onClick={() => void batchExport()}
              >
                导出 CSV
              </Button>
              <Button
                type='button'
                variant='destructive'
                size='sm'
                disabled={batchBusy !== null}
                onClick={() => setBatchDeleteOpen(true)}
              >
                批量删除
              </Button>
            </BulkActionBar>
          ) : null
        }
      />

      <TaskFormDialog
        open={formOpen}
        onOpenChange={setFormOpen}
        projects={projects}
        onSaved={onRefresh}
      />

      <TaskDetailSheet
        task={detailTarget}
        onOpenChange={(open) => {
          if (!open) setDetailTarget(null)
        }}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null)
        }}
        title='删除 ICP 任务'
        desc={
          deleteTarget
            ? `确认删除任务 #${deleteTarget.seq}「${deleteTarget.query}」及其备案记录？该操作不可恢复。`
            : ''
        }
        confirmText='删除'
        destructive
        isLoading={deleting}
        handleConfirm={() => void removeTask()}
      />

      <ConfirmDialog
        open={batchDeleteOpen}
        onOpenChange={setBatchDeleteOpen}
        title='批量删除 ICP 任务'
        desc={`删除选中的 ${selected.length} 个任务及其备案记录？该操作不可恢复。`}
        confirmText='全部删除'
        destructive
        isLoading={batchBusy === 'delete'}
        handleConfirm={() => void runBatch('delete')}
      />
    </div>
  )
}
