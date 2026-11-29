import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { type ColumnDef } from '@tanstack/react-table'
import { fetchScanResults, queryKeys } from '@/api'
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

/** 扫描结果表：本次扫描产出的资产 + 观测，服务端按类型分页 */
export function ScanAssetsTab({
  scanId,
  assetCounts,
  active,
}: ScanAssetsTabProps) {
  const [assetType, setAssetType] = useState('')
  const [pageIndex, setPageIndex] = useState(0)
  const [selected, setSelected] = useState<Api.Asset.Asset | null>(null)

  const params = useMemo(
    () => ({
      type: assetType || undefined,
      limit: PAGE_SIZE,
      offset: pageIndex * PAGE_SIZE,
      withTotal: true,
    }),
    [assetType, pageIndex]
  )

  const resultsQuery = useQuery({
    queryKey: queryKeys.scans.results(scanId, params),
    queryFn: () => fetchScanResults(scanId, params),
    enabled: !!scanId,
    refetchInterval: active ? 5_000 : false,
  })

  const assets = resultsQuery.data?.assets ?? []
  const observations = resultsQuery.data?.observations ?? []
  const total = resultsQuery.data?.total ?? assets.length

  const typeOptions = useMemo(() => {
    const entries = Object.entries(assetCounts).filter(([, count]) => count > 0)
    return entries
  }, [assetCounts])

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
          }}
        >
          全部
          <span className='font-mono text-xs tabular-nums'>{total}</span>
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
        total={total}
        pagination={{ pageIndex, pageSize: PAGE_SIZE }}
        onPaginationChange={(updater) => {
          const next =
            typeof updater === 'function'
              ? updater({ pageIndex, pageSize: PAGE_SIZE })
              : updater
          setPageIndex(next.pageIndex)
        }}
        isLoading={resultsQuery.isLoading}
        isFetching={resultsQuery.isFetching}
        error={resultsQuery.error instanceof Error ? resultsQuery.error : null}
        onRetry={() => void resultsQuery.refetch()}
        emptyMessage='本次扫描还没有产出资产'
        getRowId={(row) => row.id}
        pageSizes={[PAGE_SIZE]}
      />

      <Collapsible>
        <CollapsibleTrigger asChild>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            className='self-start'
          >
            观测时间线（{observations.length}）
          </Button>
        </CollapsibleTrigger>
        <CollapsibleContent className='mt-2'>
          {observations.length ? (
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
