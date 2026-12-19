import { RefreshCwIcon, XIcon } from 'lucide-react'
import { useDebouncedSearch } from '@/hooks/use-debounced-search'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { FilterBar } from '@/components/shared'

const ALL_VALUE = '__all__'

type ScansFilterValues = {
  projectId: string
  strategy: string
  q: string
  batchId: string
  /** Optional extra status filter beyond the four primary tabs. */
  status?: string
}

const MORE_STATUS_OPTIONS = [
  { value: 'pausing', label: '暂停中' },
  { value: 'paused', label: '已暂停' },
  { value: 'cancelling', label: '终止中' },
  { value: 'cancelled', label: '已取消' },
] as const

type ScansFiltersProps = {
  projects: Api.Project.Project[]
  strategies: Api.Meta.StrategyInfo[]
  values: ScansFilterValues
  autoRefresh: boolean
  isFetching?: boolean
  onChange: (patch: Partial<ScansFilterValues>) => void
  onAutoRefreshChange: (enabled: boolean) => void
  onReset: () => void
  onRefresh: () => void
}

/** 扫描任务筛选：项目、策略、搜索（防抖）、批次 chip 与自动刷新 */
export function ScansFilters({
  projects,
  strategies,
  values,
  autoRefresh,
  isFetching,
  onChange,
  onAutoRefreshChange,
  onReset,
  onRefresh,
}: ScansFiltersProps) {
  // 300ms 防抖提交；Enter 立即提交、清空立即生效、IME 组合期间不搜索
  const search = useDebouncedSearch(values.q, (q) => onChange({ q }))

  const moreStatus = MORE_STATUS_OPTIONS.some(
    (option) => option.value === values.status
  )
    ? values.status!
    : ALL_VALUE

  const hasFilters = Boolean(
    values.projectId ||
    values.strategy ||
    values.q ||
    values.batchId ||
    (values.status &&
      !['running', 'pending', 'completed', 'failed'].includes(values.status))
  )

  return (
    <FilterBar
      filters={
        values.batchId
          ? [
              {
                id: 'batch',
                label: (
                  <span className='flex items-center gap-1'>
                    批次
                    <span className='font-mono text-xs'>
                      {values.batchId.slice(0, 12)}
                    </span>
                  </span>
                ),
                onRemove: () => onChange({ batchId: '' }),
              },
            ]
          : undefined
      }
      onClearAll={() => onChange({ batchId: '' })}
      clearAllLabel='清除批次筛选'
    >
      <Select
        value={values.projectId || ALL_VALUE}
        onValueChange={(value) =>
          onChange({ projectId: value === ALL_VALUE ? '' : value })
        }
      >
        <SelectTrigger size='sm' className='w-44' aria-label='按项目筛选'>
          <SelectValue placeholder='全部项目' />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL_VALUE}>全部项目</SelectItem>
          {projects.map((project) => (
            <SelectItem key={project.id} value={project.id}>
              {project.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>

      <Select
        value={values.strategy || ALL_VALUE}
        onValueChange={(value) =>
          onChange({ strategy: value === ALL_VALUE ? '' : value })
        }
      >
        <SelectTrigger size='sm' className='w-40' aria-label='按策略筛选'>
          <SelectValue placeholder='全部策略' />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL_VALUE}>全部策略</SelectItem>
          {strategies.map((strategy) => (
            <SelectItem key={strategy.name} value={strategy.name}>
              {strategy.title}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>

      <Select
        value={moreStatus}
        onValueChange={(value) =>
          onChange({ status: value === ALL_VALUE ? '' : value })
        }
      >
        <SelectTrigger size='sm' className='w-36' aria-label='更多状态'>
          <SelectValue placeholder='更多状态' />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL_VALUE}>更多状态</SelectItem>
          {MORE_STATUS_OPTIONS.map((option) => (
            <SelectItem key={option.value} value={option.value}>
              {option.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>

      <Input
        {...search.inputProps}
        placeholder='搜索任务名 / 目标 / Pipeline'
        aria-label='搜索扫描任务'
        className='h-9 w-full max-w-72'
      />

      {hasFilters ? (
        <Button
          type='button'
          variant='ghost'
          size='sm'
          onClick={() => {
            search.reset()
            onReset()
          }}
        >
          <XIcon aria-hidden='true' />
          重置
        </Button>
      ) : null}

      <div className='ms-auto flex items-center gap-2'>
        <Label
          htmlFor='scans-auto-refresh'
          className='flex items-center gap-2 text-xs font-normal text-muted-foreground'
        >
          <Switch
            id='scans-auto-refresh'
            checked={autoRefresh}
            onCheckedChange={onAutoRefreshChange}
            aria-label='自动刷新'
          />
          自动刷新
        </Label>
        <Button
          type='button'
          variant='outline'
          size='sm'
          onClick={onRefresh}
          disabled={isFetching}
        >
          <RefreshCwIcon className={isFetching ? 'animate-spin' : ''} />
          刷新
        </Button>
      </div>
    </FilterBar>
  )
}
