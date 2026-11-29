import type { ColumnDef } from '@tanstack/react-table'
import { formatFromNow } from '@/lib/format'
import { Button } from '@/components/ui/button'
import {
  ChannelCallbackCell,
  ChannelEventsCell,
  ChannelNameCell,
} from './channel-cells'

type ChannelColumnContext = {
  testingId: string | null
  onTest: (channel: Api.Notify.Channel) => void
  onEdit: (channel: Api.Notify.Channel) => void
  onDelete: (channel: Api.Notify.Channel) => void
}

export function buildChannelColumns(
  context: ChannelColumnContext
): ColumnDef<Api.Notify.Channel>[] {
  return [
    {
      id: 'name',
      header: '渠道',
      enableSorting: false,
      cell: ({ row }) => <ChannelNameCell channel={row.original} />,
      meta: { className: 'min-w-40' },
    },
    {
      id: 'events',
      header: '订阅事件',
      enableSorting: false,
      cell: ({ row }) => <ChannelEventsCell events={row.original.events} />,
      meta: { className: 'min-w-48' },
    },
    {
      id: 'callback',
      header: '回调地址',
      enableSorting: false,
      cell: ({ row }) => <ChannelCallbackCell channel={row.original} />,
      meta: { className: 'hidden min-w-64 xl:table-cell' },
    },
    {
      id: 'updated_at',
      header: '更新于',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {formatFromNow(row.original.updated_at)}
        </span>
      ),
      meta: { className: 'hidden w-28 lg:table-cell' },
    },
    {
      id: 'actions',
      header: () => <span className='sr-only'>操作</span>,
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) => {
        const channel = row.original
        const testing = context.testingId === channel.id
        return (
          <div className='flex items-center justify-end gap-1'>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              className='h-8 px-1'
              disabled={testing}
              onClick={() => context.onTest(channel)}
            >
              {testing ? '发送中…' : '测试'}
            </Button>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              className='h-8 px-1'
              onClick={() => context.onEdit(channel)}
            >
              编辑
            </Button>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              className='h-8 px-1 text-destructive'
              onClick={() => context.onDelete(channel)}
            >
              删除
            </Button>
          </div>
        )
      },
      meta: { className: 'w-32' },
    },
  ]
}
