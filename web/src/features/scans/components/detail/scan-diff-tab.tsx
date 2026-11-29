import { useMemo, useState } from 'react'
import { type ColumnDef } from '@tanstack/react-table'
import { RefreshCwIcon } from 'lucide-react'
import { formatDateTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { useScanDiff } from '../../query'

type ScanDiffTabProps = {
  scanId: string
  status: string
  active: boolean
}

const EMPTY_DESCRIPTION: Record<string, string> = {
  pending: '任务尚未开始执行，新增资产会在扫描过程中陆续出现。',
  running: '扫描正在执行，发现新增资产后会实时出现在这里。',
  pausing: '扫描正在执行，发现新增资产后会实时出现在这里。',
  failed: '任务执行失败，没有产出可对比的新增资产。',
  cancelled: '任务已取消，未完成资产对比。',
}

/** 新增资产：本次扫描相比历史任务首次发现的资产 */
const PAGE_SIZE = 20

export function ScanDiffTab({ scanId, status, active }: ScanDiffTabProps) {
  const diffQuery = useScanDiff(scanId, active)
  const diff = diffQuery.data
  const assets = useMemo(() => diff?.assets ?? [], [diff])
  const [pageIndex, setPageIndex] = useState(0)
  const paged = useMemo(
    () => assets.slice(pageIndex * PAGE_SIZE, (pageIndex + 1) * PAGE_SIZE),
    [assets, pageIndex]
  )

  const columns = useMemo<ColumnDef<Api.Asset.Asset>[]>(
    () => [
      {
        accessorKey: 'type',
        header: '类型',
        enableSorting: false,
        cell: ({ row }) => (
          <Badge variant='outline' className='font-mono text-xs'>
            {row.original.type}
          </Badge>
        ),
        meta: { className: 'w-28' },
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
          <span
            className='block max-w-40 truncate text-sm text-muted-foreground'
            title={row.original.source}
          >
            {row.original.source || '—'}
          </span>
        ),
      },
      {
        accessorKey: 'first_seen',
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
    ],
    []
  )

  return (
    <Card>
      <CardHeader>
        <div className='flex items-start justify-between gap-3'>
          <div>
            <CardTitle>新增资产</CardTitle>
            <CardDescription>
              {diff
                ? `共 ${diff.total} 条 · 始于 ${formatDateTime(diff.since)}`
                : '相比历史任务首次发现的资产'}
            </CardDescription>
          </div>
          <Button
            type='button'
            variant='outline'
            size='icon'
            className='size-8'
            aria-label='刷新新增资产'
            onClick={() => void diffQuery.refetch()}
            disabled={diffQuery.isFetching}
          >
            <RefreshCwIcon
              className={diffQuery.isFetching ? 'animate-spin' : ''}
            />
          </Button>
        </div>
      </CardHeader>
      <CardContent className='flex flex-col gap-3'>
        {diff && Object.keys(diff.by_type ?? {}).length ? (
          <div className='flex flex-wrap gap-2'>
            {Object.entries(diff.by_type).map(([type, count]) => (
              <Badge key={type} variant='secondary' className='gap-1.5'>
                <span className='font-mono text-xs'>{type}</span>
                <span className='tabular-nums'>{count}</span>
              </Badge>
            ))}
          </div>
        ) : null}

        <ServerDataTable
          caption='本次扫描新增资产'
          columns={columns}
          data={paged}
          total={assets.length}
          pagination={{ pageIndex, pageSize: PAGE_SIZE }}
          onPaginationChange={(updater) => {
            const next =
              typeof updater === 'function'
                ? updater({ pageIndex, pageSize: PAGE_SIZE })
                : updater
            setPageIndex(next.pageIndex)
          }}
          isLoading={diffQuery.isLoading}
          isFetching={diffQuery.isFetching}
          error={diffQuery.error instanceof Error ? diffQuery.error : null}
          onRetry={() => void diffQuery.refetch()}
          emptyMessage={
            EMPTY_DESCRIPTION[status] ??
            '本次扫描相比历史任务没有发现新增资产。'
          }
          getRowId={(row) => row.id}
        />
      </CardContent>
    </Card>
  )
}
