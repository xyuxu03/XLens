import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { type ColumnDef } from '@tanstack/react-table'
import { fetchScanDiffPaged, queryKeys } from '@/api'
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

type ScanDiffTabProps = {
  scanId: string
  status: string
  active: boolean
}

const EMPTY_DESCRIPTION: Record<string, string> = {
  pending: '任务尚未开始执行，新增资产会在扫描过程中陆续出现。',
  running: '扫描正在执行，发现新增资产后会实时出现在这里。',
  pausing: '暂停请求已受理，新增资产会随任务进度更新。',
  paused: '任务已暂停，恢复后新增资产会继续出现在这里。',
  cancelling: '终止请求已受理，请等待任务结束。',
  failed: '任务执行失败，没有产出可对比的新增资产。',
  cancelled: '任务已取消，未完成资产对比。',
}

/** 新增资产：本次扫描相比历史任务首次发现的资产（服务端分页） */
const PAGE_SIZE = 20

export function ScanDiffTab({ scanId, status, active }: ScanDiffTabProps) {
  const [pageIndex, setPageIndex] = useState(0)
  const [assetType, setAssetType] = useState('')

  useEffect(() => {
    /* eslint-disable react-hooks/set-state-in-effect */
    setPageIndex(0)
    setAssetType('')
    /* eslint-enable react-hooks/set-state-in-effect */
  }, [scanId])

  const params = useMemo(
    () => ({
      limit: PAGE_SIZE,
      offset: pageIndex * PAGE_SIZE,
      type: assetType || undefined,
    }),
    [pageIndex, assetType]
  )

  const diffQuery = useQuery({
    queryKey: [...queryKeys.scans.diff(scanId), params] as const,
    queryFn: ({ signal }) => fetchScanDiffPaged(scanId, params, { signal }),
    enabled: !!scanId,
    refetchInterval: active ? 5_000 : false,
    refetchIntervalInBackground: false,
    placeholderData: (previousData, previousQuery) => {
      if (!previousData) return undefined
      const prevParams = previousQuery?.queryKey?.[3] as
        | { type?: string; offset?: number; limit?: number }
        | undefined
      // Keep the previous page only while paging within the same type filter
      if ((prevParams?.type ?? '') !== assetType) return undefined
      if (previousData.scan_id !== scanId) return undefined
      return previousData
    },
  })

  const diff = diffQuery.data
  const assets = useMemo(() => diff?.assets ?? [], [diff])
  const byTypeEntries = useMemo(
    () =>
      Object.entries(diff?.by_type ?? {}).filter(
        ([, count]) => typeof count === 'number' && count > 0
      ),
    [diff]
  )
  const scopeTotal = diff?.scope_total ?? diff?.total ?? 0
  const currentTotal = diff?.total ?? 0
  const startIndex = diff ? diff.offset + 1 : 0
  const endIndex = diff ? diff.offset + (diff.included ?? assets.length) : 0
  const hasTruncationNote =
    !!diff &&
    currentTotal > 0 &&
    (diff.truncated ||
      diff.has_more ||
      (diff.included ?? assets.length) < diff.total)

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
              {diff ? (
                <>
                  {assetType
                    ? `${assetType} 新增 ${currentTotal.toLocaleString('zh-CN')} 条`
                    : `共 ${scopeTotal.toLocaleString('zh-CN')} 条`}
                  {' · '}
                  始于 {formatDateTime(diff.since)}
                </>
              ) : (
                '相比历史任务首次发现的资产'
              )}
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
        {diff && (byTypeEntries.length > 0 || scopeTotal > 0) ? (
          <div className='flex flex-wrap items-center gap-2'>
            <Button
              type='button'
              size='sm'
              variant={assetType ? 'outline' : 'default'}
              onClick={() => {
                setAssetType('')
                setPageIndex(0)
              }}
            >
              全部
              <span className='font-mono text-xs tabular-nums'>
                {scopeTotal.toLocaleString('zh-CN')}
              </span>
            </Button>
            {byTypeEntries.map(([type, count]) => (
              <Button
                key={type}
                type='button'
                size='sm'
                variant={assetType === type ? 'default' : 'outline'}
                onClick={() => {
                  setAssetType(type)
                  setPageIndex(0)
                }}
              >
                <span className='font-mono text-xs'>{type}</span>
                <span className='font-mono text-xs tabular-nums'>
                  {count.toLocaleString('zh-CN')}
                </span>
              </Button>
            ))}
          </div>
        ) : null}

        {hasTruncationNote && diff ? (
          <p className='text-xs text-muted-foreground' role='note'>
            仅展示第 {startIndex}–{endIndex} 条 / 共{' '}
            {currentTotal.toLocaleString('zh-CN')}{' '}
            条；分类计数为全部结果的聚合值， 其余明细请翻页查看。
          </p>
        ) : null}

        <ServerDataTable
          caption='本次扫描新增资产'
          columns={columns}
          data={assets}
          total={currentTotal}
          pagination={{ pageIndex, pageSize: PAGE_SIZE }}
          onPaginationChange={(updater) => {
            const next =
              typeof updater === 'function'
                ? updater({ pageIndex, pageSize: PAGE_SIZE })
                : updater
            setPageIndex(next.pageIndex)
          }}
          isLoading={!diff && !diffQuery.error && diffQuery.isFetching}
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
