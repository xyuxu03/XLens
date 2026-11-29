import { type ColumnDef } from '@tanstack/react-table'
import { formatDuration } from '@/lib/format'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { StatusBadge } from '@/components/shared'

type ScanStagesTabProps = {
  stages: Api.Scan.Stage[]
  isLoading?: boolean
}

const columns: ColumnDef<Api.Scan.Stage>[] = [
  {
    id: 'ordinal',
    header: '#',
    enableSorting: false,
    cell: ({ row }) =>
      row.original.ordinal
        ? String(row.original.ordinal).padStart(2, '0')
        : '—',
    meta: { className: 'w-14 font-mono text-xs' },
  },
  {
    accessorKey: 'name',
    header: '阶段',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='font-medium' title={row.original.name}>
        {row.original.name}
      </span>
    ),
  },
  {
    accessorKey: 'capability',
    header: '能力',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='font-mono text-xs text-muted-foreground'>
        {row.original.capability}
      </span>
    ),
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
    cell: ({ row }) => (
      <span className='font-mono text-xs tabular-nums'>
        {row.original.done_jobs}/{row.original.total_jobs}
      </span>
    ),
    meta: { className: 'w-24' },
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
    meta: { className: 'w-24' },
  },
]

/** 阶段进度：按 ordinal 展示每个阶段的执行状态与耗时 */
export function ScanStagesTab({ stages, isLoading }: ScanStagesTabProps) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>阶段进度</CardTitle>
      </CardHeader>
      <CardContent>
        <ServerDataTable
          caption='扫描阶段进度'
          columns={columns}
          data={stages}
          total={stages.length}
          pagination={{ pageIndex: 0, pageSize: Math.max(stages.length, 10) }}
          onPaginationChange={() => undefined}
          isLoading={isLoading}
          isFetching={false}
          error={null}
          emptyMessage='任务开始执行后，各阶段的进度会显示在这里'
          getRowId={(row) => row.id}
          rowClassName={(stage) =>
            stage.status === 'running'
              ? 'bg-primary/5 shadow-[inset_3px_0_0_var(--primary)]'
              : undefined
          }
        />
      </CardContent>
    </Card>
  )
}
