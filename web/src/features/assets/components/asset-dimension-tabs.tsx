import { ChevronDownIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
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
      <Icon aria-hidden='true' />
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
      <Tabs value={active} onValueChange={onChange} className='flex-1 gap-0'>
        <TabsList
          aria-label='资产维度'
          className='h-auto w-full flex-wrap justify-start gap-1 p-1'
        >
          {PRIMARY_DIMENSIONS.map((dimension) => (
            <TabsTrigger
              key={dimension.key}
              value={dimension.key}
              className='h-8 flex-none gap-1.5'
            >
              <TabLabel
                dimension={dimension}
                count={dimensionCount(counts, dimension)}
              />
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>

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
          <DropdownMenuGroup>
            {MINOR_DIMENSIONS.map((dimension) => {
              const Icon = dimension.icon
              const count = dimensionCount(counts, dimension)
              return (
                <DropdownMenuItem
                  key={dimension.key}
                  onSelect={() => onChange(dimension.key)}
                  className='gap-2'
                >
                  <Icon aria-hidden='true' />
                  <span className='flex-1'>{dimension.label}</span>
                  <span className='font-mono text-xs text-muted-foreground tabular-nums'>
                    {count.toLocaleString('zh-CN')}
                  </span>
                </DropdownMenuItem>
              )
            })}
          </DropdownMenuGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}
