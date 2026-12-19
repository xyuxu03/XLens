import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { type ScanStatusCounts } from '../query'
import { SCAN_STATUS_TABS, type ScanStatusTab } from '../utils'

type ScansStatusTabsProps = {
  value: ScanStatusTab
  counts: ScanStatusCounts
  isLoading?: boolean
  isError?: boolean
  onChange: (value: ScanStatusTab) => void
}

/** 状态 Tab：每个状态附带全局计数，计数与当前分页/搜索无关 */
export function ScansStatusTabs({
  value,
  counts,
  isLoading,
  isError = false,
  onChange,
}: ScansStatusTabsProps) {
  return (
    <Tabs
      value={value || 'all'}
      onValueChange={(next) =>
        onChange((next === 'all' ? '' : next) as ScanStatusTab)
      }
    >
      <TabsList className='h-auto w-full flex-wrap justify-start gap-1 p-1'>
        {SCAN_STATUS_TABS.map((tab) => {
          const key = tab.value === '' ? 'all' : tab.value
          const count = counts[key]
          return (
            <TabsTrigger
              key={tab.value || 'all'}
              value={tab.value || 'all'}
              className='h-8 flex-none gap-2'
            >
              {tab.label}
              {isLoading ? (
                <Skeleton className='h-4 w-6 rounded-sm' />
              ) : isError || count === undefined ? (
                <span
                  className='rounded-sm bg-muted px-1.5 font-mono text-xs text-muted-foreground'
                  title='状态统计暂不可用'
                >
                  —
                </span>
              ) : (
                <span className='rounded-sm bg-muted px-1.5 font-mono text-xs text-muted-foreground tabular-nums'>
                  {count.toLocaleString('zh-CN')}
                </span>
              )}
            </TabsTrigger>
          )
        })}
      </TabsList>
    </Tabs>
  )
}
