import { useState } from 'react'
import { cn } from '@/lib/utils'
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
import { DetailSheet } from '@/components/shared'
import {
  AUTH_OPTIONS,
  SEVERITY_OPTIONS,
  SINCE_OPTIONS,
  type AssetDimension,
  type AssetFilterValues,
} from '../utils'

export type AdvancedFilterDraft = {
  filters: AssetFilterValues
  severity: string
  since: string
  includeSuppressed: boolean
}

type AssetAdvancedFiltersProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  dimension: AssetDimension
  value: AdvancedFilterDraft
  onApply: (draft: AdvancedFilterDraft) => void
}

function toggleSeverity(current: string, value: string): string {
  const set = new Set(current.split(',').filter(Boolean))
  if (set.has(value)) set.delete(value)
  else set.add(value)
  return [...set].join(',')
}

/** 高级筛选侧滑：维度属性 + 严重度 + 发现时间 + 包含已抑制 */
export function AssetAdvancedFilters({
  open,
  onOpenChange,
  dimension,
  value,
  onApply,
}: AssetAdvancedFiltersProps) {
  const [draft, setDraft] = useState<AdvancedFilterDraft>(value)
  const [prevOpen, setPrevOpen] = useState(open)

  // 每次打开时重置草稿（避免 effect 级联渲染）
  if (open !== prevOpen) {
    setPrevOpen(open)
    if (open) setDraft(value)
  }

  function setFilter(key: string, next: string) {
    setDraft((prev) => ({
      ...prev,
      filters: { ...prev.filters, [key]: next },
    }))
  }

  const severities = draft.severity.split(',').filter(Boolean)

  return (
    <DetailSheet
      open={open}
      onOpenChange={onOpenChange}
      title={`高级筛选 · ${dimension.label}`}
      description='条件会写入 URL，可刷新或分享保持。'
      width='md'
      footer={
        <div className='flex items-center justify-between gap-2'>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            onClick={() =>
              setDraft({
                filters: {},
                severity: '',
                since: '',
                includeSuppressed: false,
              })
            }
          >
            清空条件
          </Button>
          <div className='flex gap-2'>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => onOpenChange(false)}
            >
              取消
            </Button>
            <Button
              type='button'
              size='sm'
              onClick={() => {
                onApply(draft)
                onOpenChange(false)
              }}
            >
              应用筛选
            </Button>
          </div>
        </div>
      }
    >
      <div className='flex flex-col gap-4'>
        {(dimension.filters ?? []).map((field) => (
          <div key={field.key} className='flex flex-col gap-1.5'>
            <Label htmlFor={`asset-filter-${field.key}`}>{field.label}</Label>
            {field.kind === 'auth' ? (
              <Select
                value={draft.filters[field.key] ?? ''}
                onValueChange={(next) => setFilter(field.key, next)}
              >
                <SelectTrigger
                  id={`asset-filter-${field.key}`}
                  className='w-full'
                  aria-label={field.label}
                >
                  <SelectValue placeholder='全部' />
                </SelectTrigger>
                <SelectContent>
                  {AUTH_OPTIONS.map((option) => (
                    <SelectItem key={option.value} value={option.value}>
                      {option.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : (
              <Input
                id={`asset-filter-${field.key}`}
                value={draft.filters[field.key] ?? ''}
                onChange={(event) => setFilter(field.key, event.target.value)}
                placeholder={
                  field.kind === 'status'
                    ? '200, 302, 403'
                    : (field.placeholder ?? field.label)
                }
                aria-label={field.label}
              />
            )}
          </div>
        ))}

        {dimension.severity ? (
          <div className='flex flex-col gap-1.5'>
            <Label>风险等级</Label>
            <div className='flex flex-wrap gap-1.5'>
              {SEVERITY_OPTIONS.map((option) => {
                const active = severities.includes(option.value)
                return (
                  <Button
                    key={option.value}
                    type='button'
                    size='sm'
                    variant={active ? 'default' : 'outline'}
                    className={cn('h-8', active && 'shadow-sm')}
                    aria-pressed={active}
                    onClick={() =>
                      setDraft((prev) => ({
                        ...prev,
                        severity: toggleSeverity(prev.severity, option.value),
                      }))
                    }
                  >
                    {option.label}
                  </Button>
                )
              })}
            </div>
          </div>
        ) : null}

        <div className='flex flex-col gap-1.5'>
          <Label htmlFor='asset-filter-since'>发现时间</Label>
          <Select
            value={draft.since || 'all'}
            onValueChange={(next) =>
              setDraft((prev) => ({
                ...prev,
                since: next === 'all' ? '' : next,
              }))
            }
          >
            <SelectTrigger
              id='asset-filter-since'
              className='w-full'
              aria-label='发现时间'
            >
              <SelectValue placeholder='不限时间' />
            </SelectTrigger>
            <SelectContent>
              {SINCE_OPTIONS.map((option) => (
                <SelectItem
                  key={option.value || 'all'}
                  value={option.value || 'all'}
                >
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        {dimension.key === 'vulnerability' ? (
          <div className='flex items-center justify-between rounded-lg border p-3'>
            <div className='space-y-0.5'>
              <Label htmlFor='asset-include-suppressed'>包含已抑制</Label>
              <p className='text-xs text-muted-foreground'>
                包含已加入误报黑名单的漏洞。
              </p>
            </div>
            <Switch
              id='asset-include-suppressed'
              checked={draft.includeSuppressed}
              onCheckedChange={(next) =>
                setDraft((prev) => ({ ...prev, includeSuppressed: next }))
              }
              aria-label='包含已抑制'
            />
          </div>
        ) : null}
      </div>
    </DetailSheet>
  )
}
