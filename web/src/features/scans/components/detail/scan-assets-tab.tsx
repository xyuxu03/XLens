import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { type ColumnDef } from '@tanstack/react-table'
import { fetchScanObservations, fetchScanResults, queryKeys } from '@/api'
import { formatDateTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import {
  CopyableText,
  DetailSheet,
  EvidenceViewer,
  KeyValueList,
} from '@/components/shared'

type ScanAssetsTabProps = {
  scanId: string
  assetCounts: Record<string, number>
  active: boolean
}

const PAGE_SIZE = 20
const OBSERVATION_PAGE_SIZE = 50

/** 扫描结果表：本次扫描产出的资产 + 独立观测时间线，服务端按类型分页 */
export function ScanAssetsTab({
  scanId,
  assetCounts,
  active,
}: ScanAssetsTabProps) {
  const [assetType, setAssetType] = useState('')
  const [pageIndex, setPageIndex] = useState(0)
  const [selected, setSelected] = useState<Api.Asset.Asset | null>(null)
  const [observationsOpen, setObservationsOpen] = useState(false)
  const [observationPage, setObservationPage] = useState(0)

  // 切换任务时立即清空本任务的类型/页码/选中项与折叠状态
  useEffect(() => {
    /* eslint-disable react-hooks/set-state-in-effect */
    setAssetType('')
    setPageIndex(0)
    setSelected(null)
    setObservationsOpen(false)
    setObservationPage(0)
    /* eslint-enable react-hooks/set-state-in-effect */
  }, [scanId])

  const params = useMemo(
    () => ({
      type: assetType || undefined,
      limit: PAGE_SIZE,
      offset: pageIndex * PAGE_SIZE,
      withTotal: true,
      includeObservations: false,
    }),
    [assetType, pageIndex]
  )

  const resultsQuery = useQuery({
    queryKey: queryKeys.scans.results(scanId, params),
    queryFn: ({ signal }) => fetchScanResults(scanId, params, { signal }),
    enabled: !!scanId,
    refetchInterval: active ? 5_000 : false,
    refetchIntervalInBackground: false,
    // Keep the previous page only while paging within the same scan + type
    // filter; never show another task's or another type's rows.
    placeholderData: (previousData, previousQuery) => {
      if (!previousData || previousData.scan_id !== scanId) return undefined
      const prevParams = previousQuery?.queryKey?.[3] as
        | { type?: string }
        | undefined
      if ((prevParams?.type ?? '') !== assetType) return undefined
      return previousData
    },
  })

  const compatibleData =
    resultsQuery.data &&
    resultsQuery.data.scan_id === scanId &&
    (resultsQuery.data.asset_type ?? '') === assetType
      ? resultsQuery.data
      : undefined
  const assets = compatibleData?.assets ?? []

  const countValues = Object.values(assetCounts)
  const summedCounts =
    countValues.length > 0
      ? countValues.reduce((sum, value) => sum + value, 0)
      : undefined
  const allCount =
    !assetType && compatibleData?.total !== undefined
      ? compatibleData.total
      : summedCounts
  // 分页器使用当前筛选（类型）的权威总数，不用当前页长度充当总数
  const paginationTotal =
    compatibleData?.total ??
    (assetType ? assetCounts[assetType] : allCount) ??
    0
  const isLoading =
    !compatibleData &&
    !resultsQuery.isError &&
    (resultsQuery.isLoading ||
      resultsQuery.isPending ||
      resultsQuery.isFetching)

  const typeOptions = useMemo(() => {
    const entries = Object.entries(assetCounts).filter(([, count]) => count > 0)
    return entries
  }, [assetCounts])

  const observationParams = useMemo(
    () => ({
      type: assetType || undefined,
      limit: OBSERVATION_PAGE_SIZE,
      offset: observationPage * OBSERVATION_PAGE_SIZE,
      withTotal: true,
    }),
    [assetType, observationPage]
  )

  const observationsQuery = useQuery({
    queryKey: [
      ...queryKeys.scans.all,
      'observations',
      scanId,
      observationParams,
    ] as const,
    queryFn: ({ signal }) =>
      fetchScanObservations(scanId, observationParams, { signal }),
    enabled: !!scanId && observationsOpen,
    placeholderData: (previousData, previousQuery) => {
      if (!previousData) return undefined
      const prevParams = previousQuery?.queryKey?.[3] as
        | { type?: string }
        | undefined
      if ((prevParams?.type ?? '') !== assetType) return undefined
      return previousData
    },
    refetchInterval: active && observationsOpen ? 5_000 : false,
    refetchIntervalInBackground: false,
  })
  const observations = observationsQuery.data?.items ?? []
  const observationsTotal = observationsQuery.data?.total
  const observationPageCount =
    typeof observationsTotal === 'number'
      ? Math.max(1, Math.ceil(observationsTotal / OBSERVATION_PAGE_SIZE))
      : undefined
  const canNextObservationPage =
    observationPageCount !== undefined
      ? observationPage + 1 < observationPageCount
      : observations.length === OBSERVATION_PAGE_SIZE

  const columns = useMemo<ColumnDef<Api.Asset.Asset>[]>(
    () => [
      {
        accessorKey: 'value',
        header: '资产',
        enableSorting: false,
        cell: ({ row }) => (
          <button
            type='button'
            onClick={() => setSelected(row.original)}
            className='block max-w-80 truncate text-start font-mono text-xs text-primary hover:underline'
            title={row.original.value}
          >
            {row.original.value}
          </button>
        ),
      },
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
    <div className='flex flex-col gap-4'>
      <div className='flex flex-wrap items-center gap-2'>
        <Button
          type='button'
          size='sm'
          variant={assetType ? 'outline' : 'default'}
          onClick={() => {
            setAssetType('')
            setPageIndex(0)
            setObservationPage(0)
          }}
        >
          全部
          <span className='font-mono text-xs tabular-nums'>
            {allCount !== undefined ? allCount.toLocaleString('zh-CN') : '—'}
          </span>
        </Button>
        {typeOptions.map(([type, count]) => (
          <Button
            key={type}
            type='button'
            size='sm'
            variant={assetType === type ? 'default' : 'outline'}
            onClick={() => {
              setAssetType(type)
              setPageIndex(0)
              setObservationPage(0)
            }}
          >
            <span className='font-mono text-xs'>{type}</span>
            <span className='font-mono text-xs tabular-nums'>{count}</span>
          </Button>
        ))}
      </div>

      <ServerDataTable
        caption='本次扫描产出的资产'
        columns={columns}
        data={assets}
        total={paginationTotal}
        pagination={{ pageIndex, pageSize: PAGE_SIZE }}
        onPaginationChange={(updater) => {
          const next =
            typeof updater === 'function'
              ? updater({ pageIndex, pageSize: PAGE_SIZE })
              : updater
          setPageIndex(next.pageIndex)
        }}
        isLoading={isLoading}
        isFetching={resultsQuery.isFetching}
        error={resultsQuery.error instanceof Error ? resultsQuery.error : null}
        onRetry={() => void resultsQuery.refetch()}
        emptyMessage='本次扫描还没有产出资产'
        getRowId={(row) => row.id}
        pageSizes={[PAGE_SIZE]}
      />

      <Collapsible open={observationsOpen} onOpenChange={setObservationsOpen}>
        <CollapsibleTrigger asChild>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            className='self-start'
          >
            {assetType ? `观测时间线 · ${assetType}` : '观测时间线'}
            {observationsOpen
              ? observationsQuery.isFetching && !observationsQuery.data
                ? '（加载中…）'
                : typeof observationsTotal === 'number'
                  ? `（共 ${observationsTotal.toLocaleString('zh-CN')} 条）`
                  : observations.length
                    ? `（已加载 ${observations.length}${canNextObservationPage ? '+' : ''} 条）`
                    : ''
              : ''}
          </Button>
        </CollapsibleTrigger>
        <CollapsibleContent className='mt-2'>
          {observationsQuery.isError ? (
            <div className='flex flex-wrap items-center gap-2 rounded-md border p-3 text-sm text-destructive'>
              <span>观测时间线暂不可用。</span>
              <Button
                type='button'
                size='sm'
                variant='outline'
                onClick={() => void observationsQuery.refetch()}
              >
                重试
              </Button>
            </div>
          ) : !observationsQuery.data && observationsQuery.isFetching ? (
            <p className='text-sm text-muted-foreground'>正在加载观测时间线…</p>
          ) : observations.length ? (
            <>
              <ol className='divide-y rounded-md border'>
                {observations.map((item) => (
                  <li
                    key={item.id}
                    className='flex flex-wrap items-center gap-2 px-3 py-2 text-sm'
                  >
                    <span className='font-mono text-xs text-muted-foreground'>
                      {formatDateTime(item.observed_at)}
                    </span>
                    <Badge variant='secondary' className='font-mono text-xs'>
                      {item.capability}
                    </Badge>
                    <span className='font-mono text-xs break-all text-muted-foreground'>
                      {item.subject_value}
                    </span>
                    <Badge variant='outline' className='ms-auto text-xs'>
                      {item.state}
                    </Badge>
                  </li>
                ))}
              </ol>
              {observationPage > 0 || canNextObservationPage ? (
                <div className='mt-2 flex items-center justify-end gap-2 text-xs text-muted-foreground'>
                  <span className='tabular-nums'>
                    {observationPageCount
                      ? `第 ${observationPage + 1} / ${observationPageCount} 页`
                      : `已加载 ${observations.length} 条`}
                  </span>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={
                      observationPage === 0 || observationsQuery.isFetching
                    }
                    onClick={() =>
                      setObservationPage((page) => Math.max(0, page - 1))
                    }
                  >
                    上一页
                  </Button>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={
                      !canNextObservationPage || observationsQuery.isFetching
                    }
                    onClick={() => setObservationPage((page) => page + 1)}
                  >
                    下一页
                  </Button>
                </div>
              ) : null}
            </>
          ) : (
            <p className='text-sm text-muted-foreground'>暂无观测记录</p>
          )}
        </CollapsibleContent>
      </Collapsible>

      <DetailSheet
        open={selected !== null}
        onOpenChange={(open) => {
          if (!open) setSelected(null)
        }}
        title={selected?.value ?? '资产详情'}
        description={selected ? `${selected.type} · ${selected.id}` : undefined}
        width='xl'
      >
        {selected ? (
          <div className='flex flex-col gap-4'>
            <KeyValueList
              columns={2}
              items={[
                {
                  id: 'id',
                  label: '资产 ID',
                  value: (
                    <CopyableText
                      value={selected.id}
                      label='资产 ID'
                      className='font-mono text-xs'
                    />
                  ),
                },
                { id: 'type', label: '类型', value: selected.type },
                {
                  id: 'source',
                  label: '来源',
                  value: selected.source || '—',
                },
                {
                  id: 'project',
                  label: '所属项目',
                  value: selected.project_id,
                },
                {
                  id: 'first',
                  label: '首次发现',
                  value: formatDateTime(selected.first_seen),
                },
                {
                  id: 'last',
                  label: '最近发现',
                  value: formatDateTime(selected.last_seen),
                },
                {
                  id: 'tags',
                  label: '标签',
                  value: selected.tags?.length ? selected.tags.join('、') : '—',
                },
              ]}
            />
            <div>
              <h3 className='mb-2 text-sm font-medium'>属性</h3>
              <EvidenceViewer
                data={selected.attrs ?? {}}
                title='资产属性'
                maxHeight={420}
              />
            </div>
          </div>
        ) : null}
      </DetailSheet>
    </div>
  )
}
