import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import type { ColumnDef } from '@tanstack/react-table'
import { fetchListScansPaged, queryKeys } from '@/api'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { StatusBadge } from '@/components/shared/status-badge'
import { formatFromNow, toStringRoute } from '../../utils'

type ProjectScansTabProps = {
  /** 项目 ID（完整 id 或公开序号均可，后端双寻址） */
  projectId: string
}

const columns: ColumnDef<Api.Scan.Scan>[] = [
  {
    accessorKey: 'seq',
    header: '任务 ID',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='font-mono'>
        #{row.original.seq ?? row.original.id.slice(0, 6)}
      </span>
    ),
    meta: { className: 'w-24' },
  },
  {
    accessorKey: 'name',
    header: '任务名称',
    enableSorting: false,
    cell: ({ row }) => (
      <Link
        to={toStringRoute(`/scans/${encodeURIComponent(row.original.id)}`)}
        viewTransition
        className='max-w-56 truncate font-medium text-primary hover:underline'
        title={row.original.name || `#${row.original.seq ?? ''}`}
      >
        {row.original.name || '未命名任务'}
      </Link>
    ),
  },
  {
    id: 'targets',
    header: '目标范围',
    enableSorting: false,
    cell: ({ row }) => {
      const targets = row.original.targets ?? []
      const text = targets.join(', ')
      return (
        <span
          className='block max-w-48 truncate text-sm text-muted-foreground'
          title={text}
        >
          {text || '—'}
        </span>
      )
    },
  },
  {
    accessorKey: 'status',
    header: '状态',
    enableSorting: false,
    cell: ({ row }) => <StatusBadge status={row.original.status} />,
    meta: { className: 'w-28' },
  },
  {
    id: 'progress',
    header: '进度',
    enableSorting: false,
    cell: ({ row }) => {
      const progress = row.original.progress
      const pct = progress?.total_jobs
        ? Math.round((progress.done / progress.total_jobs) * 100)
        : 0
      return (
        <div className='flex w-32 items-center gap-2'>
          <div
            role='progressbar'
            aria-valuenow={pct}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-label='扫描进度'
            className='h-1.5 flex-1 overflow-hidden rounded-full bg-muted'
          >
            <div
              className='h-full rounded-full bg-primary transition-all'
              style={{ width: `${pct}%` }}
            />
          </div>
          <span className='shrink-0 font-mono text-xs text-muted-foreground'>
            {progress?.done ?? 0}/{progress?.total_jobs ?? 0}
          </span>
        </div>
      )
    },
    meta: { className: 'w-40' },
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
    meta: { className: 'w-20 text-end' },
  },
  {
    accessorKey: 'created_at',
    header: '创建',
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
]

/** 扫描任务 Tab：服务端分页 + with_total，不再有旧版 limit=100 截断 */
export function ProjectScansTab({ projectId }: ProjectScansTabProps) {
  const [pagination, setPagination] = useState({
    pageIndex: 0,
    pageSize: 10,
  })

  const scansQuery = useQuery({
    queryKey: queryKeys.scans.list({
      project_id: projectId,
      limit: pagination.pageSize,
      offset: pagination.pageIndex * pagination.pageSize,
      with_total: true,
    }),
    queryFn: () =>
      fetchListScansPaged({
        project_id: projectId,
        limit: pagination.pageSize,
        offset: pagination.pageIndex * pagination.pageSize,
        with_total: true,
      }),
    enabled: !!projectId,
  })

  const data = useMemo(() => scansQuery.data?.items ?? [], [scansQuery.data])
  const total = scansQuery.data?.total ?? 0

  return (
    <ServerDataTable
      caption={`项目扫描任务列表（项目 ${projectId}）`}
      columns={columns}
      data={data}
      total={total}
      pagination={pagination}
      onPaginationChange={setPagination}
      isLoading={scansQuery.isLoading}
      isFetching={scansQuery.isFetching}
      error={scansQuery.error instanceof Error ? scansQuery.error : null}
      onRetry={() => scansQuery.refetch()}
      emptyMessage='该项目还没有扫描任务'
    />
  )
}
