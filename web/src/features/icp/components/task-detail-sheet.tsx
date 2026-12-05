import { useState } from 'react'
import type { ColumnDef } from '@tanstack/react-table'
import { fetchExportICPTask } from '@/api'
import { DownloadIcon } from 'lucide-react'
import { toast } from 'sonner'
import { downloadBlob } from '@/lib/download'
import { formatDateTime, formatDuration } from '@/lib/format'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import {
  DetailSheet,
  EvidenceViewer,
  KeyValueList,
  QueryState,
  StatusBadge,
} from '@/components/shared'
import { useICPTask } from '../query'
import { ICP_QUERY_TYPE_LABELS, ICP_STATUS_LABELS } from '../utils'

type TaskDetailSheetProps = {
  task: Api.Enrich.Task | null
  onOpenChange: (open: boolean) => void
}

const recordColumns: ColumnDef<Api.Enrich.ICPRecord>[] = [
  {
    id: 'domain',
    header: '域名 / 名称',
    enableSorting: false,
    cell: ({ row }) => (
      <span
        className='block max-w-56 truncate font-mono text-xs'
        title={row.original.domain}
      >
        {row.original.domain ||
          row.original.app_name ||
          row.original.service_name ||
          '—'}
      </span>
    ),
    meta: { className: 'min-w-32' },
  },
  {
    id: 'service_name',
    header: '网站 / 应用名称',
    enableSorting: false,
    cell: ({ row }) => (
      <span
        className='block max-w-48 truncate text-sm'
        title={row.original.service_name || row.original.app_name}
      >
        {row.original.service_name || row.original.app_name || '—'}
      </span>
    ),
    meta: { className: 'hidden min-w-40 lg:table-cell' },
  },
  {
    id: 'unit_name',
    header: '备案主体',
    enableSorting: false,
    cell: ({ row }) => (
      <span
        className='block max-w-56 truncate text-sm'
        title={row.original.unit_name}
      >
        {row.original.unit_name || '—'}
      </span>
    ),
    meta: { className: 'min-w-32' },
  },
  {
    id: 'service_licence',
    header: '服务备案号',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='font-mono text-xs'>
        {row.original.service_licence || '—'}
      </span>
    ),
    meta: { className: 'w-36' },
  },
]

/** ICP 异步任务详情：元数据 + 记录 + 原始数据 */
export function TaskDetailSheet({ task, onOpenChange }: TaskDetailSheetProps) {
  const detailQuery = useICPTask(task?.id)
  const detail = detailQuery.data ?? task
  const records = detail?.records ?? []
  const [pagination, setPagination] = useState({
    pageIndex: 0,
    pageSize: 10,
  })
  const [exporting, setExporting] = useState<'csv' | 'json' | null>(null)

  const paged = records.slice(
    pagination.pageIndex * pagination.pageSize,
    (pagination.pageIndex + 1) * pagination.pageSize
  )

  async function exportTask(format: 'csv' | 'json') {
    if (!detail) return
    setExporting(format)
    try {
      const blob = await fetchExportICPTask(detail.id, format)
      downloadBlob(blob, `icp-${detail.seq}.${format}`)
      toast.success(`已导出 ${format.toUpperCase()}`)
    } catch (error) {
      toast.error(getErrorMessage(error, '导出失败'))
    } finally {
      setExporting(null)
    }
  }

  return (
    <DetailSheet
      open={task !== null}
      onOpenChange={onOpenChange}
      title={detail?.query || 'ICP 任务详情'}
      description={
        detail
          ? `#${detail.seq} · ${ICP_QUERY_TYPE_LABELS[detail.query_type]} · ${ICP_STATUS_LABELS[detail.status]}`
          : undefined
      }
      width='2xl'
      footer={
        detail ? (
          <div className='flex flex-wrap justify-end gap-2'>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => void exportTask('csv')}
              disabled={exporting !== null}
            >
              <DownloadIcon />
              导出 CSV
            </Button>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => void exportTask('json')}
              disabled={exporting !== null}
            >
              <DownloadIcon />
              导出 JSON
            </Button>
            <Button type='button' size='sm' onClick={() => onOpenChange(false)}>
              关闭
            </Button>
          </div>
        ) : null
      }
    >
      {detail ? (
        <div className='flex flex-col gap-5'>
          <KeyValueList
            columns={2}
            items={[
              { id: 'query', label: '查询内容', value: detail.query },
              {
                id: 'type',
                label: '类型',
                value: ICP_QUERY_TYPE_LABELS[detail.query_type],
              },
              {
                id: 'status',
                label: '状态',
                value: <StatusBadge status={detail.status} />,
              },
              {
                id: 'project',
                label: '项目',
                value:
                  detail.project_id != null && detail.project_id !== '' ? (
                    <span className='font-mono text-xs'>
                      {detail.project_id}
                    </span>
                  ) : (
                    '—'
                  ),
              },
              {
                id: 'records',
                label: '记录数',
                value: `${detail.record_count.toLocaleString('zh-CN')} / ${detail.total.toLocaleString('zh-CN')}`,
              },
              {
                id: 'pages',
                label: '页数',
                value: `${detail.pages} / ${detail.max_pages ?? '—'}`,
              },
              {
                id: 'created',
                label: '创建时间',
                value: formatDateTime(detail.created_at),
              },
              {
                id: 'duration',
                label: '耗时',
                value: formatDuration(detail.started_at, detail.finished_at),
              },
              {
                id: 'error',
                label: '错误',
                value: (
                  <span className='break-all text-destructive'>
                    {detail.error || '—'}
                  </span>
                ),
              },
            ]}
          />

          <QueryState
            isLoading={detailQuery.isLoading}
            isError={detailQuery.isError}
            error={detailQuery.error}
            onRetry={() => void detailQuery.refetch()}
          >
            <section className='flex flex-col gap-2'>
              <h3 className='text-sm font-medium'>
                备案记录
                <span className='ms-1 font-mono text-xs text-muted-foreground tabular-nums'>
                  {records.length}
                </span>
              </h3>
              <ServerDataTable
                caption='ICP 任务备案记录'
                columns={recordColumns}
                data={paged}
                total={records.length}
                pagination={pagination}
                onPaginationChange={(updater) => {
                  const next =
                    typeof updater === 'function'
                      ? updater(pagination)
                      : updater
                  setPagination(next)
                }}
                emptyMessage='该任务暂无备案记录'
              />
            </section>

            <section className='mt-5 flex flex-col gap-2'>
              <h3 className='text-sm font-medium'>原始记录</h3>
              <EvidenceViewer data={records} title='ICP 任务记录' />
            </section>
          </QueryState>
        </div>
      ) : null}
    </DetailSheet>
  )
}
