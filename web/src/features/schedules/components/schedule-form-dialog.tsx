import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { fetchCreateSchedule, fetchUpdateSchedule, queryKeys } from '@/api'
import { LoaderCircleIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { fromDateTimeLocal, parseTargetsText, toDateTimeLocal } from '../utils'

type ScheduleFormDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  schedule: Api.Schedule.Schedule | null
  defaultKind: Api.Schedule.Schedule['kind']
  projects: Api.Project.Project[]
  strategies: Api.Meta.StrategyInfo[]
  presets: string[]
}

type FormState = {
  name: string
  projectId: string
  strategy: string
  preset: string
  targetsText: string
  kind: Api.Schedule.Schedule['kind']
  cron: string
  runAt: string
  enabled: boolean
}

const DEFAULT_CRON = '0 3 * * *'

function initialForm(
  schedule: Api.Schedule.Schedule | null,
  defaultKind: Api.Schedule.Schedule['kind'],
  projects: Api.Project.Project[],
  strategies: Api.Meta.StrategyInfo[],
  presets: string[]
): FormState {
  if (schedule) {
    return {
      name: schedule.name,
      projectId: schedule.project_id,
      strategy:
        schedule.strategy ?? schedule.pipeline ?? strategies[0]?.name ?? 'web',
      preset: schedule.preset,
      targetsText: schedule.targets.join('\n'),
      kind: schedule.kind,
      cron: schedule.cron || DEFAULT_CRON,
      runAt: toDateTimeLocal(schedule.run_at),
      enabled: schedule.enabled,
    }
  }
  return {
    name: '',
    projectId: projects[0]?.id ?? '',
    strategy: strategies[0]?.name ?? 'web',
    preset: presets.includes('normal') ? 'normal' : (presets[0] ?? 'normal'),
    targetsText: '',
    kind: defaultKind,
    cron: DEFAULT_CRON,
    runAt: '',
    enabled: true,
  }
}

/** 新建 / 编辑调度：cron、单次运行时间或资产监控 */
export function ScheduleFormDialog({
  open,
  onOpenChange,
  schedule,
  defaultKind,
  projects,
  strategies,
  presets,
}: ScheduleFormDialogProps) {
  const queryClient = useQueryClient()
  const [form, setForm] = useState<FormState>(() =>
    initialForm(schedule, defaultKind, projects, strategies, presets)
  )
  const [prevKey, setPrevKey] = useState(`${open}:${schedule?.id ?? 'new'}`)
  const [saving, setSaving] = useState(false)

  const key = `${open}:${schedule?.id ?? 'new'}`
  if (key !== prevKey) {
    setPrevKey(key)
    if (open)
      setForm(initialForm(schedule, defaultKind, projects, strategies, presets))
  }

  function patch(next: Partial<FormState>) {
    setForm((prev) => ({ ...prev, ...next }))
  }

  async function save() {
    const targets = parseTargetsText(form.targetsText)
    if (!form.projectId) {
      toast.error('请选择项目')
      return
    }
    if (!targets.length) {
      toast.error('请输入至少一个扫描目标')
      return
    }
    if (form.kind !== 'once' && !form.cron.trim()) {
      toast.error('请填写 cron 表达式')
      return
    }
    if (form.kind === 'once' && !form.runAt) {
      toast.error('请选择运行时间')
      return
    }

    const payload: Api.Schedule.Request = {
      name: form.name.trim() || undefined,
      project_id: form.projectId,
      strategy: form.strategy || undefined,
      preset: form.preset as Api.Policy.PolicyPreset,
      targets,
      kind: form.kind,
      cron: form.kind === 'once' ? undefined : form.cron.trim(),
      run_at: form.kind === 'once' ? fromDateTimeLocal(form.runAt) : undefined,
      enabled: form.enabled,
    }

    setSaving(true)
    try {
      if (schedule) await fetchUpdateSchedule(schedule.id, payload)
      else await fetchCreateSchedule(payload)
      toast.success(schedule ? '调度已更新' : '调度已创建')
      onOpenChange(false)
      await queryClient.invalidateQueries({ queryKey: queryKeys.schedules.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '保存调度失败'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle>{schedule ? '编辑调度' : '新建调度'}</DialogTitle>
          <DialogDescription>
            按 cron 周期或指定时间自动执行扫描，持续跟踪资产变化。
          </DialogDescription>
        </DialogHeader>

        <div className='flex flex-col gap-4'>
          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='schedule-name'>任务名称（可选）</Label>
              <Input
                id='schedule-name'
                value={form.name}
                onChange={(event) => patch({ name: event.target.value })}
                placeholder='例如：每日 03:00 全量侦察'
              />
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label>项目</Label>
              <Select
                value={form.projectId}
                onValueChange={(value) => patch({ projectId: value })}
              >
                <SelectTrigger className='w-full' aria-label='项目'>
                  <SelectValue placeholder='选择项目' />
                </SelectTrigger>
                <SelectContent>
                  {projects.map((project) => (
                    <SelectItem key={project.id} value={project.id}>
                      {project.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='flex flex-col gap-1.5'>
              <Label>扫描策略</Label>
              <Select
                value={form.strategy}
                onValueChange={(value) => patch({ strategy: value })}
              >
                <SelectTrigger className='w-full' aria-label='扫描策略'>
                  <SelectValue placeholder='选择策略' />
                </SelectTrigger>
                <SelectContent>
                  {strategies.map((strategy) => (
                    <SelectItem key={strategy.name} value={strategy.name}>
                      {strategy.title}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label>规则预设</Label>
              <Select
                value={form.preset}
                onValueChange={(value) => patch({ preset: value })}
              >
                <SelectTrigger className='w-full' aria-label='规则预设'>
                  <SelectValue placeholder='normal' />
                </SelectTrigger>
                <SelectContent>
                  {presets.map((preset) => (
                    <SelectItem key={preset} value={preset}>
                      {preset}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='schedule-targets'>扫描目标</Label>
            <Textarea
              id='schedule-targets'
              rows={4}
              value={form.targetsText}
              onChange={(event) => patch({ targetsText: event.target.value })}
              placeholder={'example.com\napi.example.com\n1.2.3.0/24'}
              className='font-mono text-sm'
            />
            <p className='text-xs text-muted-foreground'>
              每行一个目标，支持域名 / IP / CIDR。
            </p>
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label>计划类型</Label>
            <RadioGroup
              value={form.kind}
              onValueChange={(value) =>
                patch({ kind: value as Api.Schedule.Schedule['kind'] })
              }
              className='grid gap-2 sm:grid-cols-3'
            >
              {[
                { value: 'cron', label: '周期任务', desc: '按 cron 重复执行' },
                { value: 'once', label: '单次任务', desc: '指定时间执行一次' },
                {
                  value: 'monitor',
                  label: '资产监控',
                  desc: '增量对比资产变化',
                },
              ].map((option) => (
                <Label
                  key={option.value}
                  htmlFor={`schedule-kind-${option.value}`}
                  className='flex cursor-pointer items-start gap-2 rounded-lg border p-2.5 hover:bg-muted/50'
                >
                  <RadioGroupItem
                    id={`schedule-kind-${option.value}`}
                    value={option.value}
                    className='mt-0.5'
                  />
                  <span>
                    <span className='text-sm font-medium'>{option.label}</span>
                    <span className='mt-0.5 block text-xs text-muted-foreground'>
                      {option.desc}
                    </span>
                  </span>
                </Label>
              ))}
            </RadioGroup>
          </div>

          {form.kind === 'once' ? (
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='schedule-run-at'>运行时间</Label>
              <Input
                id='schedule-run-at'
                type='datetime-local'
                value={form.runAt}
                onChange={(event) => patch({ runAt: event.target.value })}
                aria-label='运行时间'
              />
            </div>
          ) : (
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='schedule-cron'>Cron 表达式</Label>
              <Input
                id='schedule-cron'
                value={form.cron}
                onChange={(event) => patch({ cron: event.target.value })}
                placeholder='0 3 * * *'
                className='font-mono'
                aria-label='Cron 表达式'
              />
            </div>
          )}

          <div className='flex items-center justify-between rounded-lg border p-3'>
            <div className='space-y-0.5'>
              <Label htmlFor='schedule-enabled'>启用调度</Label>
              <p className='text-xs text-muted-foreground'>
                停用后不再自动执行，但保留配置。
              </p>
            </div>
            <Switch
              id='schedule-enabled'
              checked={form.enabled}
              onCheckedChange={(enabled) => patch({ enabled })}
              aria-label='启用调度'
            />
          </div>
        </div>

        <DialogFooter>
          <Button
            type='button'
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={saving}
          >
            取消
          </Button>
          <Button type='button' onClick={() => void save()} disabled={saving}>
            {saving ? (
              <>
                <LoaderCircleIcon className='animate-spin' />
                保存中…
              </>
            ) : (
              '保存'
            )}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
