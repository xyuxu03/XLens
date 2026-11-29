import { type ColumnDef } from '@tanstack/react-table'
import { CopyIcon, MoreHorizontalIcon } from 'lucide-react'
import { formatFromNow } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { paramPreview } from '../utils'
import { ConfidenceBadge, MethodBadge } from './endpoint-badges'

export type EndpointColumnContext = {
  onDetail: (endpoint: Api.Endpoint.Endpoint) => void
  onCopyCurl: (endpoint: Api.Endpoint.Endpoint) => void
}

export function buildEndpointColumns(
  context: EndpointColumnContext
): ColumnDef<Api.Endpoint.Endpoint>[] {
  return [
    {
      accessorKey: 'method',
      header: '方法',
      enableSorting: false,
      cell: ({ row }) => <MethodBadge method={row.original.method} />,
      meta: { className: 'w-20' },
    },
    {
      accessorKey: 'url',
      header: 'URL',
      enableSorting: false,
      cell: ({ row }) => (
        <button
          type='button'
          onClick={() => context.onDetail(row.original)}
          className='block max-w-96 truncate text-start font-mono text-xs text-primary hover:underline'
          title={row.original.url}
        >
          {row.original.url}
        </button>
      ),
    },
    {
      id: 'params',
      header: '参数',
      enableSorting: false,
      cell: ({ row }) => {
        const params = paramPreview(row.original.params, 3)
        if (!params.length)
          return <span className='text-muted-foreground'>—</span>
        return (
          <div
            className='flex flex-nowrap gap-1 overflow-hidden'
            title={params.join(', ')}
          >
            {params.map((param) => (
              <Badge
                key={param}
                variant='secondary'
                className='font-mono text-xs font-normal'
              >
                {param}
              </Badge>
            ))}
          </div>
        )
      },
    },
    {
      id: 'source',
      header: '来源',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='font-mono text-xs text-muted-foreground'>
          {row.original.source}
        </span>
      ),
      meta: { className: 'w-24' },
    },
    {
      accessorKey: 'confidence',
      header: '置信度',
      enableSorting: false,
      cell: ({ row }) => (
        <ConfidenceBadge confidence={row.original.confidence} />
      ),
      meta: { className: 'w-20' },
    },
    {
      id: 'status',
      header: '状态',
      enableSorting: false,
      cell: ({ row }) =>
        row.original.status_code ? (
          <span className='font-mono text-xs tabular-nums'>
            {row.original.status_code}
          </span>
        ) : (
          <span className='text-muted-foreground'>—</span>
        ),
      meta: { className: 'w-16' },
    },
    {
      id: 'auth',
      header: '认证',
      enableSorting: false,
      cell: ({ row }) =>
        row.original.auth_required ? (
          <Badge variant='outline' className='text-xs text-destructive'>
            需认证
          </Badge>
        ) : (
          <span className='text-xs text-muted-foreground'>公开</span>
        ),
      meta: { className: 'w-20' },
    },
    {
      accessorKey: 'last_seen',
      header: '最近发现',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {formatFromNow(row.original.last_seen)}
        </span>
      ),
      meta: { className: 'hidden w-28 lg:table-cell' },
    },
    {
      id: 'actions',
      header: () => <span className='sr-only'>操作</span>,
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) => (
        <div className='flex items-center justify-end gap-1'>
          <Button
            type='button'
            variant='link'
            size='sm'
            className='h-8 px-1'
            onClick={() => context.onDetail(row.original)}
          >
            详情
          </Button>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                type='button'
                variant='ghost'
                size='icon'
                className='size-8'
                aria-label={`更多端点操作：${row.original.url}`}
              >
                <MoreHorizontalIcon />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align='end' className='w-36'>
              <DropdownMenuItem onSelect={() => context.onDetail(row.original)}>
                查看详情
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => context.onCopyCurl(row.original)}
              >
                <CopyIcon />
                复制 cURL
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      ),
      meta: { className: 'w-28' },
    },
  ]
}
