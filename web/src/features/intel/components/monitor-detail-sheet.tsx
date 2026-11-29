import type { ColumnDef } from '@tanstack/react-table'
import { formatDateTime, formatFromNow } from '@/lib/format'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import {
  DetailSheet,
  KeyValueList,
  QueryState,
  SeverityBadge,
  StatusBadge,
} from '@/components/shared'
import { useIntelMonitorResults } from '../query'
import { MONITOR_KIND_LABELS, monitorLabel } from '../utils'

type MonitorDetailSheetProps = {
  monitor: Api.Intel.Monitor | null
  onOpenChange: (open: boolean) => void
}

const resultColumns: ColumnDef<Api.Intel.MonitorResult>[] = [
  {
    id: 'title',
    header: '标题',
    enableSorting: false,
    cell: ({ row }) => (
      <a
        href={row.original.url}
        target='_blank'
        rel='noopener noreferrer'
        className='block max-w-72 truncate font-mono text-xs text-primary hover:underline'
        title={row.original.title}
      >
        {row.original.title || row.original.url}
      </a>
    ),
    meta: { className: 'min-w-56' },
  },
  {
    id: 'severity',
    header: '严重度',
    enableSorting: false,
    cell: ({ row }) => <SeverityBadge severity={row.original.severity ?? ''} />,
    meta: { className: 'w-24' },
  },
  {
    id: 'first_seen',
    header: '首次发现',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='text-xs whitespace-nowrap text-muted-foreground'>
        {formatDateTime(row.original.first_seen)}
      </span>
    ),
    meta: { className: 'w-32' },
  },
  {
    id: 'last_seen',
    header: '最近发现',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='text-xs whitespace-nowrap text-muted-foreground'>
        {formatDateTime(row.original.last_seen)}
      </span>
    ),
    meta: { className: 'w-32' },
  },
]

const runColumns: ColumnDef<Api.Intel.MonitorRun>[] = [
  {
    id: 'status',
    header: '状态',
    enableSorting: false,
    cell: ({ row }) => <StatusBadge status={row.original.status} />,
    meta: { className: 'w-24' },
  },
  {
    id: 'total',
    header: '总数',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='font-mono text-xs tabular-nums'>
        {row.original.total}
      </span>
    ),
    meta: { className: 'w-16' },
  },
  {
    id: 'new_count',
    header: '新增',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='font-mono text-xs tabular-nums'>
        {row.original.new_count}
      </span>
    ),
    meta: { className: 'w-16' },
  },
  {
    id: 'started_at',
    header: '开始',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='text-xs whitespace-nowrap text-muted-foreground'>
        {formatFromNow(row.original.started_at)}
      </span>
    ),
    meta: { className: 'w-28' },
  },
  {
    id: 'error',
    header: '错误',
    enableSorting: false,
    cell: ({ row }) => (
      <span
        className='block max-w-72 truncate text-xs text-destructive'
        title={row.original.error || undefined}
      >
        {row.original.error || '—'}
      </span>
    ),
    meta: { className: 'min-w-40' },
  },
]

/** 监控详情：命中结果 + 运行历史 */
export function MonitorDetailSheet({
  monitor,
  onOpenChange,
}: MonitorDetailSheetProps) {
  const resultsQuery = useIntelMonitorResults(monitor?.id)
  const view = resultsQuery.data
  const results = view?.results ?? []
  const runs = view?.runs ?? []

  return (
    <DetailSheet
      open={monitor !== null}
      onOpenChange={onOpenChange}
      title={monitor ? monitorLabel(monitor) : '监控详情'}
      description={monitor ? monitor.query : undefined}
      width='2xl'
    >
      {monitor ? (
        <div className='flex flex-col gap-5'>
          <KeyValueList
            columns={2}
            items={[
              { id: 'seq', label: '序号', value: `#${monitor.seq}` },
              {
                id: 'kind',
                label: '类型',
                value: MONITOR_KIND_LABELS[monitor.kind] ?? monitor.kind,
              },
              {
                id: 'cron',
                label: 'Cron',
                value: (
                  <span className='font-mono text-xs'>{monitor.cron}</span>
                ),
              },
              {
                id: 'enabled',
                label: '状态',
                value: (
                  <StatusBadge
                    status={monitor.enabled ? 'enabled' : 'disabled'}
                  />
                ),
              },
              {
                id: 'runs',
                label: '运行次数',
                value: monitor.run_count.toLocaleString('zh-CN'),
              },
              {
                id: 'last',
                label: '上次运行',
                value: formatFromNow(monitor.last_run_at),
              },
              {
                id: 'next',
                label: '下次运行',
                value: monitor.enabled
                  ? formatFromNow(monitor.next_run_at)
                  : '—',
              },
              {
                id: 'error',
                label: '最近错误',
                value: (
                  <span className='break-all text-destructive'>
                    {monitor.last_error || '—'}
                  </span>
                ),
              },
            ]}
          />

          <QueryState
            isLoading={resultsQuery.isLoading}
            isError={resultsQuery.isError}
            error={resultsQuery.error}
            onRetry={() => void resultsQuery.refetch()}
          >
            <section className='flex flex-col gap-2'>
              <h3 className='text-sm font-medium'>
                命中结果
                <span className='ms-1 font-mono text-xs text-muted-foreground tabular-nums'>
                  {results.length}
                </span>
              </h3>
              <ServerDataTable
                caption='监控命中结果'
                columns={resultColumns}
                data={results}
                total={results.length}
                pagination={{ pageIndex: 0, pageSize: 10 }}
                onPaginationChange={() => undefined}
                emptyMessage='暂无命中'
                getRowId={(row) => row.id}
              />
            </section>

            <section className='mt-5 flex flex-col gap-2'>
              <h3 className='text-sm font-medium'>
                运行历史
                <span className='ms-1 font-mono text-xs text-muted-foreground tabular-nums'>
                  {runs.length}
                </span>
              </h3>
              <ServerDataTable
                caption='监控运行历史'
                columns={runColumns}
                data={runs}
                total={runs.length}
                pagination={{ pageIndex: 0, pageSize: 10 }}
                onPaginationChange={() => undefined}
                emptyMessage='暂无运行记录'
                getRowId={(row) => row.id}
              />
            </section>
          </QueryState>
        </div>
      ) : null}
    </DetailSheet>
  )
}
