import { useState } from 'react'
import { fetchCreateIntelMonitor, fetchUpdateIntelMonitor } from '@/api'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { CRON_PRESETS, MONITOR_KIND_LABELS } from '../utils'

type MonitorFormDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  monitor: Api.Intel.Monitor | null
  onSaved: () => void
}

type FormState = {
  name: string
  kind: Api.Intel.MonitorKind
  query: string
  cron: string
  enabled: boolean
}

const DEFAULT_CRON = '0 3 * * *'

function initialForm(monitor: Api.Intel.Monitor | null): FormState {
  if (monitor) {
    return {
      name: monitor.name ?? '',
      kind: monitor.kind,
      query: monitor.query,
      cron: monitor.cron || DEFAULT_CRON,
      enabled: monitor.enabled,
    }
  }
  return {
    name: '',
    kind: 'github',
    query: '',
    cron: DEFAULT_CRON,
    enabled: true,
  }
}

/** 新建 / 编辑情报监控 */
export function MonitorFormDialog({
  open,
  onOpenChange,
  monitor,
  onSaved,
}: MonitorFormDialogProps) {
  const [form, setForm] = useState<FormState>(() => initialForm(monitor))
  const [prevKey, setPrevKey] = useState(`${open}:${monitor?.id ?? 'new'}`)
  const [saving, setSaving] = useState(false)

  const key = `${open}:${monitor?.id ?? 'new'}`
  if (key !== prevKey) {
    setPrevKey(key)
    if (open) setForm(initialForm(monitor))
  }

  function patch(next: Partial<FormState>) {
    setForm((prev) => ({ ...prev, ...next }))
  }

  async function save() {
    const query = form.query.trim()
    const cron = form.cron.trim()
    if (!query) {
      toast.error('请输入查询内容')
      return
    }
    if (!cron) {
      toast.error('请填写 Cron 表达式')
      return
    }

    const payload: Api.Intel.MonitorRequest = {
      name: form.name.trim() || undefined,
      kind: form.kind,
      query,
      cron,
      enabled: form.enabled,
    }

    setSaving(true)
    try {
      if (monitor) await fetchUpdateIntelMonitor(monitor.id, payload)
      else await fetchCreateIntelMonitor(payload)
      toast.success(monitor ? '监控已更新' : '监控已创建')
      onOpenChange(false)
      onSaved()
    } catch (error) {
      toast.error(getErrorMessage(error, '保存监控失败'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle>{monitor ? '编辑监控' : '新建监控'}</DialogTitle>
          <DialogDescription>
            按 Cron 周期自动检索 GitHub 代码泄露或 CVE 漏洞，并记录新增命中。
          </DialogDescription>
        </DialogHeader>

        <div className='flex flex-col gap-4'>
          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='flex flex-col gap-1.5'>
              <Label>类型</Label>
              <Select
                value={form.kind}
                onValueChange={(value) =>
                  patch({ kind: value as Api.Intel.MonitorKind })
                }
              >
                <SelectTrigger className='w-full' aria-label='监控类型'>
                  <SelectValue placeholder='选择类型' />
                </SelectTrigger>
                <SelectContent>
                  {Object.entries(MONITOR_KIND_LABELS).map(([value, label]) => (
                    <SelectItem key={value} value={value}>
                      {label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='intel-monitor-name'>名称（可选）</Label>
              <Input
                id='intel-monitor-name'
                value={form.name}
                onChange={(event) => patch({ name: event.target.value })}
                placeholder='例如：主域名泄露监控'
              />
            </div>
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='intel-monitor-query'>查询内容</Label>
            <Input
              id='intel-monitor-query'
              value={form.query}
              onChange={(event) => patch({ query: event.target.value })}
              placeholder='域名 / 公司 / 关键字'
              className='font-mono'
            />
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='intel-monitor-cron'>执行周期</Label>
            <Input
              id='intel-monitor-cron'
              value={form.cron}
              onChange={(event) => patch({ cron: event.target.value })}
              placeholder='0 3 * * *'
              className='font-mono'
              aria-label='Cron 表达式'
            />
            <div className='flex flex-wrap gap-1.5'>
              {CRON_PRESETS.map((preset) => (
                <Button
                  key={preset.value}
                  type='button'
                  variant={form.cron === preset.value ? 'secondary' : 'outline'}
                  size='sm'
                  className='h-7 text-xs'
                  onClick={() => patch({ cron: preset.value })}
                >
                  {preset.label}
                </Button>
              ))}
            </div>
          </div>

          <div className='flex items-center justify-between rounded-lg border p-3'>
            <div className='space-y-0.5'>
              <Label htmlFor='intel-monitor-enabled'>启用监控</Label>
              <p className='text-xs text-muted-foreground'>
                停用后不再自动执行，但保留配置与历史。
              </p>
            </div>
            <Switch
              id='intel-monitor-enabled'
              checked={form.enabled}
              onCheckedChange={(enabled) => patch({ enabled })}
              aria-label='启用监控'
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
