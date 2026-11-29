import type { ColumnDef } from '@tanstack/react-table'
import { formatFromNow } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'

export type ProxyColumnContext = {
  defaultProxyId: string
  toggleBusyId: string | null
  defaultBusyId: string | null
  onSetDefault: (proxy: Api.Proxy.ProxyItem) => void
  onToggle: (proxy: Api.Proxy.ProxyItem, enabled: boolean) => void
  onEdit: (proxy: Api.Proxy.ProxyItem) => void
  onDelete: (proxy: Api.Proxy.ProxyItem) => void
}

export function buildProxyColumns(
  context: ProxyColumnContext
): ColumnDef<Api.Proxy.ProxyItem>[] {
  return [
    {
      id: 'default',
      header: '默认',
      enableSorting: false,
      cell: ({ row }) => {
        const proxy = row.original
        if (proxy.id === context.defaultProxyId) {
          return <Badge>默认</Badge>
        }
        return (
          <Button
            type='button'
            variant='link'
            size='sm'
            className='h-8 px-1'
            disabled={!proxy.enabled || context.defaultBusyId === proxy.id}
            onClick={() => context.onSetDefault(proxy)}
          >
            {context.defaultBusyId === proxy.id ? '设置中…' : '设为默认'}
          </Button>
        )
      },
      meta: { className: 'w-24' },
    },
    {
      id: 'name',
      header: '名称',
      enableSorting: false,
      cell: ({ row }) => (
        <span
          className='block max-w-40 truncate font-medium'
          title={row.original.name || '—'}
        >
          {row.original.name || '—'}
        </span>
      ),
      meta: { className: 'min-w-32' },
    },
    {
      id: 'url',
      header: '地址',
      enableSorting: false,
      cell: ({ row }) => (
        <span
          className='block max-w-64 truncate font-mono text-xs text-muted-foreground'
          title={row.original.url}
        >
          {row.original.url}
        </span>
      ),
      meta: { className: 'min-w-40' },
    },
    {
      id: 'scheme',
      header: '协议',
      enableSorting: false,
      cell: ({ row }) => (
        <Badge variant='outline' className='font-mono text-xs'>
          {row.original.scheme || '—'}
        </Badge>
      ),
      meta: { className: 'hidden w-20 sm:table-cell' },
    },
    {
      id: 'enabled',
      header: '启用',
      enableSorting: false,
      cell: ({ row }) => (
        <Switch
          checked={row.original.enabled}
          disabled={context.toggleBusyId === row.original.id}
          onCheckedChange={(enabled) => context.onToggle(row.original, enabled)}
          aria-label={`${row.original.enabled ? '停用' : '启用'}代理：${
            row.original.name || row.original.url
          }`}
        />
      ),
      meta: { className: 'w-20' },
    },
    {
      id: 'note',
      header: '备注',
      enableSorting: false,
      cell: ({ row }) => (
        <span
          className='block max-w-40 truncate text-xs text-muted-foreground'
          title={row.original.note || '—'}
        >
          {row.original.note || '—'}
        </span>
      ),
      meta: { className: 'hidden w-40 lg:table-cell' },
    },
    {
      id: 'created_at',
      header: '创建时间',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {formatFromNow(row.original.created_at)}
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
            variant='ghost'
            size='sm'
            className='h-8 px-1'
            onClick={() => context.onEdit(row.original)}
          >
            编辑
          </Button>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            className='h-8 px-1 text-destructive'
            onClick={() => context.onDelete(row.original)}
          >
            删除
          </Button>
        </div>
      ),
      meta: { className: 'w-28' },
    },
  ]
}
