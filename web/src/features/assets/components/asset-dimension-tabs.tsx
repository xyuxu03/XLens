import { ChevronDownIcon } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  dimensionCount,
  MINOR_DIMENSIONS,
  PRIMARY_DIMENSIONS,
  type AssetDimension,
} from '../utils'

type AssetDimensionTabsProps = {
  active: string
  counts?: Record<string, number>
  onChange: (key: string) => void
}

function TabLabel({
  dimension,
  count,
}: {
  dimension: AssetDimension
  count: number
}) {
  const Icon = dimension.icon
  return (
    <>
      <Icon aria-hidden='true' className='size-4' />
      {dimension.label}
      <span className='font-mono text-xs text-muted-foreground tabular-nums'>
        {count.toLocaleString('zh-CN')}
      </span>
    </>
  )
}

/** 高频维度直出 Tab，低频维度收进「更多」下拉 */
export function AssetDimensionTabs({
  active,
  counts,
  onChange,
}: AssetDimensionTabsProps) {
  const activeMinor = MINOR_DIMENSIONS.find(
    (dimension) => dimension.key === active
  )
  const ActiveMinorIcon = activeMinor?.icon

  return (
    <div className='flex flex-wrap items-center gap-2'>
      <div
        role='tablist'
        aria-label='资产维度'
        className='flex flex-1 flex-wrap items-center gap-1 rounded-lg bg-muted p-1'
      >
        {PRIMARY_DIMENSIONS.map((dimension) => {
          const selected = dimension.key === active
          return (
            <button
              key={dimension.key}
              type='button'
              role='tab'
              aria-selected={selected}
              onClick={() => onChange(dimension.key)}
              className={cn(
                'inline-flex h-8 items-center gap-1.5 rounded-md border border-transparent px-2 text-sm font-medium whitespace-nowrap transition-colors',
                selected
                  ? 'bg-background text-foreground shadow-sm dark:bg-input/30'
                  : 'text-muted-foreground hover:text-foreground'
              )}
            >
              <TabLabel
                dimension={dimension}
                count={dimensionCount(counts, dimension)}
              />
            </button>
          )
        })}
      </div>

      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            type='button'
            variant={activeMinor ? 'default' : 'outline'}
            size='sm'
            className='shrink-0'
            aria-label='更多资产维度'
          >
            {ActiveMinorIcon ? <ActiveMinorIcon aria-hidden='true' /> : null}
            {activeMinor?.label ?? '更多'}
            <ChevronDownIcon />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align='end' className='w-44'>
          {MINOR_DIMENSIONS.map((dimension) => {
            const Icon = dimension.icon
            const count = dimensionCount(counts, dimension)
            return (
              <DropdownMenuItem
                key={dimension.key}
                onSelect={() => onChange(dimension.key)}
                className='gap-2'
              >
                <Icon aria-hidden='true' className='size-4' />
                <span className='flex-1'>{dimension.label}</span>
                <span className='font-mono text-xs text-muted-foreground tabular-nums'>
                  {count.toLocaleString('zh-CN')}
                </span>
              </DropdownMenuItem>
            )
          })}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}
