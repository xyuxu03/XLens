import { useEffect, useRef, useState } from 'react'
import { CheckIcon, CopyIcon, TerminalIcon } from 'lucide-react'
import { toast } from 'sonner'
import { formatDateTime } from '@/lib/format'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { useScanEventLog } from '../../use-scan-events'

type ScanLogTabProps = {
  scanId: string
  active: boolean
}

/** 执行日志：增量事件流，自动滚底，hover 暂停 */
export function ScanLogTab({ scanId, active }: ScanLogTabProps) {
  const { events, reload } = useScanEventLog(scanId, active)
  const [autoScroll, setAutoScroll] = useState(true)
  const [copied, setCopied] = useState(false)
  const logRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!autoScroll) return
    const el = logRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [events, autoScroll])

  async function copyLog() {
    const text = events
      .map(
        (event) =>
          `${formatDateTime(event.created_at)} ${event.type}${
            event.payload ? ` ${JSON.stringify(event.payload)}` : ''
          }`
      )
      .join('\n')
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      toast.success('日志已复制')
      setTimeout(() => setCopied(false), 1500)
    } catch {
      toast.error('复制失败，请检查浏览器权限')
    }
  }

  return (
    <Card className='flex min-h-0 flex-1 flex-col'>
      <CardHeader>
        <div className='flex flex-wrap items-start justify-between gap-3'>
          <div>
            <CardTitle>执行日志</CardTitle>
            <CardDescription>
              按游标增量拉取，最多保留最近 1000 条
            </CardDescription>
          </div>
          <div className='flex items-center gap-3'>
            <Label
              htmlFor='scan-log-auto-scroll'
              className='flex items-center gap-2 text-xs font-normal text-muted-foreground'
            >
              <Switch
                id='scan-log-auto-scroll'
                checked={autoScroll}
                onCheckedChange={setAutoScroll}
                aria-label='自动滚动'
              />
              自动滚动
            </Label>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => void reload()}
            >
              刷新
            </Button>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => void copyLog()}
              disabled={!events.length}
            >
              {copied ? <CheckIcon /> : <CopyIcon />}
              复制
            </Button>
          </div>
        </div>
      </CardHeader>
      <CardContent className='min-h-0 flex-1'>
        <div
          ref={logRef}
          className='h-[28rem] overflow-y-auto rounded-lg border bg-muted/30 p-3 font-mono text-xs leading-relaxed'
          onMouseEnter={() => setAutoScroll(false)}
          onMouseLeave={() => setAutoScroll(true)}
        >
          {events.length ? (
            events.map((event) => (
              <div key={event.seq} className='flex gap-2 py-0.5'>
                <span className='shrink-0 text-muted-foreground/70'>
                  {formatDateTime(event.created_at)}
                </span>
                <span className='shrink-0 text-info'>{event.type}</span>
                {event.payload ? (
                  <span className='min-w-0 break-all text-muted-foreground'>
                    {JSON.stringify(event.payload)}
                  </span>
                ) : null}
              </div>
            ))
          ) : (
            <div className='flex h-full flex-col items-center justify-center gap-2 text-muted-foreground'>
              <TerminalIcon className='size-7' />
              <span>任务开始执行后，事件会实时输出到这里</span>
            </div>
          )}
        </div>
      </CardContent>
    </Card>
  )
}
