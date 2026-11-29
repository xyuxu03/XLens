import { type LucideIcon } from 'lucide-react'
import { Card, CardContent } from '@/components/ui/card'

export type DashboardStat = {
  key: string
  label: string
  value: number
  icon: LucideIcon
  className: string
  hint?: string
  onClick: () => void
}

/** 顶部四个可点击指标卡 */
export function StatCards({ stats }: { stats: DashboardStat[] }) {
  return (
    <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
      {stats.map((stat) => {
        const Icon = stat.icon
        return (
          <button
            key={stat.key}
            type='button'
            onClick={stat.onClick}
            className='rounded-xl text-start transition-transform focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none active:scale-[0.99]'
            aria-label={`${stat.label}：${stat.value}`}
          >
            <Card className='h-full transition-colors hover:border-primary/40 hover:bg-muted/30'>
              <CardContent className='flex items-center gap-3'>
                <span className='flex size-10 shrink-0 items-center justify-center rounded-lg bg-muted'>
                  <Icon
                    aria-hidden='true'
                    className={`size-5 ${stat.className}`}
                  />
                </span>
                <div className='min-w-0'>
                  <div className='text-2xl leading-tight font-semibold tabular-nums'>
                    {stat.value.toLocaleString('zh-CN')}
                  </div>
                  <div className='truncate text-xs text-muted-foreground'>
                    {stat.label}
                    {stat.hint ? ` · ${stat.hint}` : ''}
                  </div>
                </div>
              </CardContent>
            </Card>
          </button>
        )
      })}
    </div>
  )
}
