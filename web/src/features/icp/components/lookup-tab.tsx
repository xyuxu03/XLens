import { useState } from 'react'
import type { UseQueryResult } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { DownloadIcon, SearchIcon } from 'lucide-react'
import { downloadCsv } from '@/lib/csv'
import { formatDateTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import {
  DetailSheet,
  EvidenceViewer,
  KeyValueList,
  QueryState,
} from '@/components/shared'
import { icpRecordCsvRows } from '../utils'

type LookupTabProps = {
  input: string
  onInputChange: (value: string) => void
  onSubmit: () => void
  onQuickSearch: (value: string) => void
  query: UseQueryResult<Api.Enrich.ICPResult>
  recent: string[]
  onClearRecent: () => void
}

const EXAMPLE_QUERIES = ['example.com', 'baidu.com', '腾讯科技']

const columns: ColumnDef<Api.Enrich.ICPRecord>[] = [
  {
    id: 'domain',
    header: '域名 / 名称',
    enableSorting: false,
    cell: ({ row }) => (
      <span
        className='block max-w-48 truncate font-mono text-xs'
        title={row.original.domain}
      >
        {row.original.domain ||
          row.original.app_name ||
          row.original.service_name ||
          '—'}
      </span>
    ),
    meta: { className: 'min-w-0' },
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
    meta: { className: 'hidden min-w-40 sm:table-cell' },
  },
  {
    id: 'unit_name',
    header: '备案主体',
    enableSorting: false,
    cell: ({ row }) => (
      <span
        className='block max-w-56 truncate text-sm font-medium'
        title={row.original.unit_name}
      >
        {row.original.unit_name || '—'}
      </span>
    ),
    meta: { className: 'min-w-32' },
  },
  {
    id: 'nature_name',
    header: '主体性质',
    enableSorting: false,
    cell: ({ row }) => (
      <Badge variant='secondary' className='text-xs'>
        {row.original.nature_name || '—'}
      </Badge>
    ),
    meta: { className: 'hidden w-24 md:table-cell' },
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
    meta: { className: 'hidden w-44 lg:table-cell' },
  },
  {
    id: 'main_licence',
    header: '主备案号',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='font-mono text-xs'>
        {row.original.main_licence || '—'}
      </span>
    ),
    meta: { className: 'hidden w-40 xl:table-cell' },
  },
  {
    id: 'update_record_time',
    header: '审核时间',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='text-xs whitespace-nowrap text-muted-foreground'>
        {row.original.update_record_time || '—'}
      </span>
    ),
    meta: { className: 'hidden w-28 lg:table-cell' },
  },
]

/** 同步 ICP 备案查询 */
export function LookupTab({
  input,
  onInputChange,
  onSubmit,
  onQuickSearch,
  query,
  recent,
  onClearRecent,
}: LookupTabProps) {
  const [pagination, setPagination] = useState({
    pageIndex: 0,
    pageSize: 10,
  })
  const [detail, setDetail] = useState<Api.Enrich.ICPRecord | null>(null)

  const result = query.data
  const records = result?.records ?? []
  const paged = records.slice(
    pagination.pageIndex * pagination.pageSize,
    (pagination.pageIndex + 1) * pagination.pageSize
  )
  const unitCount = new Set(
    records.map((record) => record.unit_name).filter(Boolean)
  ).size

  function exportCsv() {
    if (!records.length) return
    downloadCsv(
      `xlens-icp-${result?.query ?? 'result'}-${Date.now()}.csv`,
      icpRecordCsvRows(records)
    )
  }

  return (
    <div className='flex flex-col gap-4'>
      <div className='flex flex-wrap items-center gap-2'>
        <div className='relative w-full max-w-md'>
          <SearchIcon
            aria-hidden='true'
            className='pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground'
          />
          <Input
            value={input}
            onChange={(event) => onInputChange(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Enter') onSubmit()
            }}
            placeholder='example.com / 网站名称 / 企业名称'
            aria-label='ICP 备案查询关键字'
            className='h-9 pl-8 font-mono'
          />
        </div>
        <Button
          type='button'
          size='sm'
          onClick={onSubmit}
          disabled={!input.trim() || query.isFetching}
        >
          {query.isFetching ? '查询中…' : '查询'}
        </Button>
        <Button
          type='button'
          variant='ghost'
          size='sm'
          onClick={() => {
            onInputChange('')
            onClearRecent()
          }}
          disabled={!input && !result}
        >
          清空
        </Button>
        <Badge variant='outline' className='text-xs'>
          实时查询
        </Badge>
      </div>

      {recent.length ? (
        <div className='flex flex-wrap items-center gap-1.5'>
          <span className='text-xs text-muted-foreground'>最近查询</span>
          {recent.map((item) => (
            <Button
              key={item}
              type='button'
              variant='secondary'
              size='sm'
              className='h-6 px-2 font-mono text-xs'
              onClick={() => onQuickSearch(item)}
            >
              {item}
            </Button>
          ))}
          <Button
            type='button'
            variant='link'
            size='sm'
            className='h-6 px-1 text-xs text-muted-foreground'
            onClick={onClearRecent}
          >
            清空
          </Button>
        </div>
      ) : null}

      {!result && !query.isLoading && !query.isError ? (
        <QueryState
          isEmpty
          emptyTitle='输入域名、网站名称或企业名称开始查询'
          emptyDescription='数据来自工信部 ICP/IP 地址/域名信息备案管理系统，首次查询可能需要几十秒。'
        >
          <div className='flex flex-wrap items-center justify-center gap-2'>
            {EXAMPLE_QUERIES.map((example) => (
              <Button
                key={example}
                type='button'
                variant='outline'
                size='sm'
                onClick={() => onQuickSearch(example)}
              >
                {example}
              </Button>
            ))}
          </div>
        </QueryState>
      ) : (
        <QueryState
          isLoading={query.isLoading}
          isError={query.isError}
          error={query.error}
          onRetry={() => void query.refetch()}
          loading={
            <div className='flex flex-col gap-2'>
              <p className='text-sm text-muted-foreground'>
                正在向工信部接口查询，首次查询可能需要几十秒…
              </p>
              <div className='h-24 animate-pulse rounded-md border bg-muted/40' />
            </div>
          }
        >
          {result ? (
            <>
              <div className='flex flex-wrap items-center gap-2'>
                <span className='text-sm font-medium'>
                  「<span className='font-mono'>{result.query}</span>」
                </span>
                <span className='text-sm text-muted-foreground'>
                  共{' '}
                  <span className='font-mono font-semibold text-foreground tabular-nums'>
                    {result.total.toLocaleString('zh-CN')}
                  </span>{' '}
                  条记录 · {unitCount} 个备案主体
                </span>
                {result.cached ? (
                  <Badge variant='outline' className='text-info'>
                    缓存结果
                  </Badge>
                ) : null}
                <span className='text-xs text-muted-foreground'>
                  更新于 {formatDateTime(result.fetched_at)}
                </span>
                <div className='ms-auto'>
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    onClick={exportCsv}
                    disabled={!records.length}
                  >
                    <DownloadIcon />
                    导出 CSV
                  </Button>
                </div>
              </div>

              <ServerDataTable
                caption='ICP 备案查询结果'
                columns={columns}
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
                emptyMessage='未查询到备案记录，请确认域名或企业名称拼写'
              />
            </>
          ) : null}
        </QueryState>
      )}

      <DetailSheet
        open={detail !== null}
        onOpenChange={(open) => {
          if (!open) setDetail(null)
        }}
        title={detail?.domain || detail?.service_name || '备案记录'}
        description={detail?.unit_name}
        width='xl'
      >
        {detail ? (
          <div className='flex flex-col gap-5'>
            <KeyValueList
              columns={2}
              items={[
                {
                  id: 'domain',
                  label: '域名 / 名称',
                  value: detail.domain || '—',
                },
                {
                  id: 'service',
                  label: '网站 / 应用名称',
                  value: detail.service_name || detail.app_name || '—',
                },
                {
                  id: 'unit',
                  label: '备案主体',
                  value: detail.unit_name || '—',
                },
                {
                  id: 'nature',
                  label: '主体性质',
                  value: detail.nature_name || '—',
                },
                {
                  id: 'main',
                  label: '主备案号',
                  value: (
                    <span className='font-mono text-xs'>
                      {detail.main_licence || '—'}
                    </span>
                  ),
                },
                {
                  id: 'service_licence',
                  label: '服务备案号',
                  value: (
                    <span className='font-mono text-xs'>
                      {detail.service_licence || '—'}
                    </span>
                  ),
                },
                {
                  id: 'package',
                  label: '包名',
                  value: (
                    <span className='font-mono text-xs break-all'>
                      {detail.package_name || '—'}
                    </span>
                  ),
                },
                { id: 'version', label: '版本', value: detail.version || '—' },
                {
                  id: 'content',
                  label: '内容类型',
                  value: detail.content_type_name || '—',
                },
                {
                  id: 'updated',
                  label: '审核时间',
                  value: detail.update_record_time || '—',
                },
                {
                  id: 'limit',
                  label: '限制访问',
                  value: detail.limit_access || '—',
                },
              ]}
            />
            <section className='flex flex-col gap-2'>
              <h3 className='text-sm font-medium'>原始记录</h3>
              <EvidenceViewer data={detail.raw ?? detail} title='ICP 记录' />
            </section>
          </div>
        ) : null}
      </DetailSheet>
    </div>
  )
}
