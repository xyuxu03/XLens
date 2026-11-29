import { useState } from 'react'
import { type ColumnDef } from '@tanstack/react-table'
import { formatDateTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { DetailSheet } from '@/components/shared'
import { useMonitorAssets } from '../query'
import { MONITOR_SINCE_OPTIONS } from '../utils'

const columns: ColumnDef<Api.Asset.Asset>[] = [
  {
    accessorKey: 'type',
    header: '类型',
    enableSorting: false,
    cell: ({ row }) => (
      <Badge variant='outline' className='font-mono text-xs'>
        {row.original.type}
      </Badge>
    ),
    meta: { className: 'w-24' },
  },
  {
    accessorKey: 'value',
    header: '资产',
    enableSorting: false,
    cell: ({ row }) => (
      <span
        className='block max-w-96 truncate font-mono text-xs'
        title={row.original.value}
      >
        {row.original.value}
      </span>
    ),
  },
  {
    id: 'source',
    header: '来源',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='block max-w-32 truncate text-xs text-muted-foreground'>
        {row.original.source || '—'}
      </span>
    ),
  },
  {
    accessorKey: 'last_seen',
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

type MonitorAssetsSheetProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
}

/** 近期新增资产：按 24h/7d/30d 查看全平台新增 */
export function MonitorAssetsSheet({
  open,
  onOpenChange,
}: MonitorAssetsSheetProps) {
  const [since, setSince] = useState('24h')
  const [pageIndex, setPageIndex] = useState(0)
  const pageSize = 20

  const assetsQuery = useMonitorAssets(since, pageIndex, pageSize)
  const assets = assetsQuery.data?.items ?? []
  const total = assetsQuery.data?.total ?? 0

  return (
    <DetailSheet
      open={open}
      onOpenChange={onOpenChange}
      title='近期新增资产'
      description='按首次发现时间筛选最近新增的资产'
      width='2xl'
    >
      <div className='mb-3 flex items-center gap-2'>
        <Select
          value={since}
          onValueChange={(value) => {
            setSince(value)
            setPageIndex(0)
          }}
        >
          <SelectTrigger size='sm' className='w-36' aria-label='时间范围'>
            <SelectValue placeholder='近 24 小时' />
          </SelectTrigger>
          <SelectContent>
            {MONITOR_SINCE_OPTIONS.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                {option.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <span className='text-sm text-muted-foreground'>共 {total} 条</span>
      </div>

      <ServerDataTable
        caption='近期新增资产'
        columns={columns}
        data={assets}
        total={total}
        pagination={{ pageIndex, pageSize }}
        onPaginationChange={(updater) => {
          const next =
            typeof updater === 'function'
              ? updater({ pageIndex, pageSize })
              : updater
          setPageIndex(next.pageIndex)
        }}
        pageSizes={[pageSize]}
        isLoading={assetsQuery.isLoading}
        isFetching={assetsQuery.isFetching}
        error={assetsQuery.error instanceof Error ? assetsQuery.error : null}
        onRetry={() => void assetsQuery.refetch()}
        emptyMessage='该时间范围内没有新增资产'
        getRowId={(row) => row.id}
      />
    </DetailSheet>
  )
}
