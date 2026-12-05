import { type ColumnDef } from '@tanstack/react-table'
import { formatDateTime, formatFromNow } from '@/lib/format'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { StatusBadge } from '@/components/shared'
import { WATCH_KIND_LABELS, watchIntervalLabel } from './utils'

export type WatchRowContext = {
  canWrite: boolean
  busyId?: string | null
  onToggle: (watch: Api.PageWatch.Watch, enabled: boolean) => void
  onEdit: (watch: Api.PageWatch.Watch) => void
  onDelete: (watch: Api.PageWatch.Watch) => void
}

export function buildWatchColumns(
  context: WatchRowContext
): ColumnDef<Api.PageWatch.Watch>[] {
  return [
    {
      id: 'url',
      header: '目标',
      enableSorting: false,
      cell: ({ row }) => (
        <div className='flex max-w-72 min-w-0 flex-col gap-0.5'>
          <span className='truncate font-mono text-xs' title={row.original.url}>
            {row.original.url}
          </span>
          <span className='text-xs text-muted-foreground'>
            {WATCH_KIND_LABELS[row.original.kind] ?? row.original.kind} ·{' '}
            {watchIntervalLabel(row.original)}
          </span>
        </div>
      ),
    },
    {
      id: 'last_fetch',
      header: '上次抓取',
      enableSorting: false,
      cell: ({ row }) => (
        <div className='flex min-w-28 flex-col'>
          {row.original.last_fetched_at ? (
            <>
              <span className='text-xs whitespace-nowrap'>
                {formatFromNow(row.original.last_fetched_at)}
              </span>
              <span className='truncate font-mono text-[10px] text-muted-foreground'>
                HTTP {row.original.last_status ?? '—'}
              </span>
            </>
          ) : (
            <span className='text-xs text-muted-foreground'>尚未抓取</span>
          )}
        </div>
      ),
      meta: { className: 'hidden sm:table-cell' },
    },
    {
      id: 'last_changed',
      header: '上次变化',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {row.original.last_changed_at
            ? formatDateTime(row.original.last_changed_at)
            : '—'}
        </span>
      ),
      meta: { className: 'hidden lg:table-cell' },
    },
    {
      id: 'enabled',
      header: '状态',
      enableSorting: false,
      cell: ({ row }) =>
        context.canWrite ? (
          <Switch
            checked={row.original.enabled}
            disabled={context.busyId === row.original.id}
            onCheckedChange={(enabled) =>
              context.onToggle(row.original, enabled)
            }
            aria-label={`${row.original.enabled ? '停用' : '启用'}监控 ${row.original.url}`}
          />
        ) : (
          <StatusBadge status={row.original.enabled ? 'enabled' : 'disabled'} />
        ),
      meta: { className: 'w-20' },
    },
    {
      id: 'actions',
      header: () => <span className='sr-only'>操作</span>,
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) => {
        if (!context.canWrite) {
          return <span className='sr-only'>只读</span>
        }
        return (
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
              className='h-8 px-1 text-destructive hover:text-destructive'
              onClick={() => context.onDelete(row.original)}
            >
              删除
            </Button>
          </div>
        )
      },
      meta: { className: 'w-28 text-right' },
    },
  ]
}
