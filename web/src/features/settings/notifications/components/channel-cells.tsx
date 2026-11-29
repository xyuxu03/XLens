import { CopyIcon } from 'lucide-react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useCopyToClipboard } from '@/components/shared/use-clipboard'
import { EVENT_LABELS, KIND_LABELS, wpsCallbackUrl } from '../utils'

/** 渠道名称 + `#seq · 类型`，停用时附加徽标 */
export function ChannelNameCell({ channel }: { channel: Api.Notify.Channel }) {
  return (
    <div className='flex min-w-0 flex-col gap-0.5'>
      <div className='flex items-center gap-1.5'>
        <span className='max-w-48 truncate font-medium' title={channel.name}>
          {channel.name}
        </span>
        {channel.enabled ? null : (
          <Badge variant='outline' className='text-xs'>
            停用
          </Badge>
        )}
      </div>
      <span className='text-xs text-muted-foreground'>
        #{channel.seq} · {KIND_LABELS[channel.kind] ?? channel.kind}
      </span>
    </div>
  )
}

/** 订阅事件徽标列表 */
export function ChannelEventsCell({ events }: { events: string[] }) {
  if (!events.length) {
    return <span className='text-xs text-muted-foreground'>—</span>
  }
  return (
    <div className='flex flex-wrap gap-1'>
      {events.map((event) => (
        <Badge key={event} variant='secondary' className='text-xs'>
          {EVENT_LABELS[event] ?? event}
        </Badge>
      ))}
    </div>
  )
}

/** WPS 渠道回调地址 + 复制按钮 */
export function ChannelCallbackCell({
  channel,
}: {
  channel: Api.Notify.Channel
}) {
  const { copy } = useCopyToClipboard()

  if (channel.kind !== 'wps') {
    return <span className='text-xs text-muted-foreground'>—</span>
  }

  const url = wpsCallbackUrl(channel.id)

  return (
    <div className='flex min-w-0 items-center gap-1'>
      <span
        className='max-w-52 truncate font-mono text-xs text-muted-foreground'
        title={url}
      >
        {url}
      </span>
      <Button
        type='button'
        variant='ghost'
        size='icon'
        className='size-7 shrink-0'
        aria-label='复制 WPS 回调地址'
        onClick={() => {
          void copy(url).then((ok) => {
            if (ok) toast.success('回调地址已复制')
            else toast.error('复制失败，请手动选择')
          })
        }}
      >
        <CopyIcon className='size-3.5' />
      </Button>
    </div>
  )
}
