import { useState } from 'react'
import type { UseQueryResult } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { ExternalLinkIcon } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { QueryState } from '@/components/shared'

type GitHubTabProps = {
  configured: boolean
  canManageSystem: boolean
  input: string
  onInputChange: (value: string) => void
  onSubmit: () => void
  onQuickSearch: (value: string) => void
  query: UseQueryResult<Api.Intel.GitHubResult>
}

const EXAMPLE_QUERIES = ['example.com', 'company.com', 'aliyun']

const columns: ColumnDef<Api.Intel.GitHubItem>[] = [
  {
    id: 'repo',
    header: '仓库',
    enableSorting: false,
    cell: ({ row }) => (
      <a
        href={row.original.repo_url}
        target='_blank'
        rel='noopener noreferrer'
        className='block max-w-52 truncate font-medium text-primary hover:underline'
        title={row.original.repo}
      >
        {row.original.repo}
      </a>
    ),
    meta: { className: 'min-w-40' },
  },
  {
    id: 'path',
    header: '文件路径',
    enableSorting: false,
    cell: ({ row }) => (
      <a
        href={row.original.html_url}
        target='_blank'
        rel='noopener noreferrer'
        className='flex max-w-96 items-center gap-1 font-mono text-xs hover:underline'
        title={row.original.path}
      >
        <span className='truncate'>{row.original.path}</span>
        <ExternalLinkIcon aria-hidden='true' className='size-3 shrink-0' />
      </a>
    ),
    meta: { className: 'min-w-56' },
  },
  {
    id: 'name',
    header: '名称',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='font-mono text-xs'>{row.original.name || '—'}</span>
    ),
    meta: { className: 'w-40' },
  },
  {
    id: 'score',
    header: '匹配度',
    enableSorting: false,
    cell: ({ row }) => (
      <span className='font-mono text-xs text-muted-foreground tabular-nums'>
        {row.original.score ?? '—'}
      </span>
    ),
    meta: { className: 'hidden w-20 sm:table-cell' },
  },
  {
    id: 'private',
    header: '可见性',
    enableSorting: false,
    cell: ({ row }) =>
      row.original.private ? (
        <Badge variant='outline' className='text-warning'>
          私有
        </Badge>
      ) : (
        <Badge variant='secondary'>公开</Badge>
      ),
    meta: { className: 'w-20' },
  },
]

/** GitHub 代码泄露搜索 */
export function GitHubTab({
  configured,
  canManageSystem,
  input,
  onInputChange,
  onSubmit,
  onQuickSearch,
  query,
}: GitHubTabProps) {
  const [pagination, setPagination] = useState({
    pageIndex: 0,
    pageSize: 10,
  })

  const items = query.data?.items ?? []
  const paged = items.slice(
    pagination.pageIndex * pagination.pageSize,
    (pagination.pageIndex + 1) * pagination.pageSize
  )
  const hasSearched = Boolean(query.data || query.isError || query.isLoading)

  return (
    <div className='flex flex-col gap-4'>
      {!configured ? (
        <Alert>
          <AlertTitle>GitHub Token 未配置</AlertTitle>
          <AlertDescription className='flex flex-wrap items-center gap-2'>
            <span>
              未配置时搜索限额为 10 次/分钟，配置后提升至 30 次/分钟。
            </span>
            {canManageSystem ? (
              <a
                href='/settings/enrich'
                className={cn(
                  buttonVariants({ variant: 'outline', size: 'sm' })
                )}
              >
                去配置
              </a>
            ) : null}
          </AlertDescription>
        </Alert>
      ) : null}

      <div className='flex flex-wrap items-center gap-2'>
        <Input
          value={input}
          onChange={(event) => onInputChange(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') onSubmit()
          }}
          placeholder='域名 / 公司 / 关键字'
          aria-label='GitHub 代码搜索关键字'
          className='h-9 w-full max-w-72'
        />
        <Button
          type='button'
          size='sm'
          onClick={onSubmit}
          disabled={!input.trim() || query.isFetching}
        >
          {query.isFetching ? '搜索中…' : '搜索'}
        </Button>
        {query.data ? (
          <span className='text-xs text-muted-foreground'>
            {query.data.total.toLocaleString('zh-CN')} 条结果 · 本分钟限额剩余{' '}
            {query.data.rate_limit_remaining} 次
          </span>
        ) : null}
      </div>

      {!hasSearched ? (
        <QueryState
          isEmpty
          emptyTitle='输入关键字搜索公开代码'
          emptyDescription='支持域名、公司名或任意关键字，结果来自 GitHub 代码搜索。'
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
        <ServerDataTable
          caption='GitHub 代码泄露搜索结果'
          columns={columns}
          data={paged}
          total={items.length}
          pagination={pagination}
          onPaginationChange={(updater) => {
            const next =
              typeof updater === 'function' ? updater(pagination) : updater
            setPagination(next)
          }}
          isLoading={query.isLoading}
          isFetching={query.isFetching}
          error={query.error instanceof Error ? query.error : null}
          onRetry={() => void query.refetch()}
          emptyMessage='没有匹配的公开代码'
          getRowId={(row) => row.sha}
        />
      )}
    </div>
  )
}
