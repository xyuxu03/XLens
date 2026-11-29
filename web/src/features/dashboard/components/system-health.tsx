import { cn } from '@/lib/utils'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { formatBytes, formatUptime } from '../utils'

type SystemHealthProps = {
  health?: Api.System.Health
  isLoading?: boolean
}

type HealthItem = {
  label: string
  value: string
  tone?: 'success' | 'warning' | 'destructive' | 'muted'
}

const TONE_CLASS: Record<string, string> = {
  success: 'text-success',
  warning: 'text-warning',
  destructive: 'text-destructive',
  muted: 'text-muted-foreground',
}

/** 系统健康条：数据库、队列、内存、磁盘、运行时长 */
export function SystemHealth({ health, isLoading }: SystemHealthProps) {
  const items: HealthItem[] = health
    ? [
        {
          label: '数据库',
          value: health.db.ok
            ? `正常 · ${health.db.latency_ms.toFixed(1)} ms`
            : '不可用',
          tone: health.db.ok ? 'success' : 'destructive',
        },
        {
          label: '任务队列',
          value: `排队 ${health.jobs.queued} · 执行 ${health.jobs.running} · 失败 ${health.jobs.failed}`,
          tone: health.jobs.failed ? 'warning' : 'muted',
        },
        {
          label: '活跃扫描',
          value: String(health.scans.active),
          tone: health.scans.active ? 'success' : 'muted',
        },
        {
          label: 'Go 堆',
          value: formatBytes(health.memory.alloc_bytes),
          tone: 'muted',
        },
        {
          label: '数据盘可用',
          value: formatBytes(health.disk?.available_bytes),
          tone: 'muted',
        },
        {
          label: 'Goroutines',
          value: String(health.goroutines),
          tone: 'muted',
        },
        {
          label: '运行时长',
          value: formatUptime(health.uptime_seconds),
          tone: 'muted',
        },
        {
          label: '漏洞引擎',
          value: health.vuln_configured ? '已配置' : '未配置',
          tone: health.vuln_configured ? 'success' : 'warning',
        },
      ]
    : []

  return (
    <Card>
      <CardHeader>
        <CardTitle>系统状态</CardTitle>
        <CardDescription>数据库、队列与运行时健康</CardDescription>
      </CardHeader>
      <CardContent>
        {isLoading && !health ? (
          <p className='text-sm text-muted-foreground'>正在加载系统状态…</p>
        ) : (
          <dl className='grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-4'>
            {items.map((item) => (
              <div key={item.label} className='min-w-0'>
                <dt className='text-xs text-muted-foreground'>{item.label}</dt>
                <dd
                  className={cn(
                    'truncate text-xs font-medium tabular-nums',
                    TONE_CLASS[item.tone ?? 'muted']
                  )}
                  title={item.value}
                >
                  {item.value}
                </dd>
              </div>
            ))}
          </dl>
        )}
      </CardContent>
    </Card>
  )
}
