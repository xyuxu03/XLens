import { useState } from 'react'
import { fetchCreateChannel, fetchUpdateChannel } from '@/api'
import { LoaderCircleIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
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
import {
  EVENT_LABELS,
  KIND_CONFIG_FIELDS,
  KIND_DESCRIPTIONS,
  KIND_LABELS,
  toConfigStrings,
} from '../utils'

type FormState = {
  name: string
  kind: string
  config: Record<string, string>
  events: string[]
  enabled: boolean
}

type ChannelFormDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  channel: Api.Notify.Channel | null
  kindOptions: string[]
  eventOptions: string[]
  onSaved: () => void
}

function initialForm(
  channel: Api.Notify.Channel | null,
  kindOptions: string[]
): FormState {
  if (channel) {
    return {
      name: channel.name,
      kind: channel.kind,
      config: toConfigStrings(channel.config),
      events: [...channel.events],
      enabled: channel.enabled,
    }
  }
  return {
    name: '',
    kind: kindOptions[0] ?? 'webhook',
    config: {},
    events: [],
    enabled: true,
  }
}

/** 新建 / 编辑通知渠道：按类型渲染不同配置字段 */
export function ChannelFormDialog({
  open,
  onOpenChange,
  channel,
  kindOptions,
  eventOptions,
  onSaved,
}: ChannelFormDialogProps) {
  const [form, setForm] = useState<FormState>(() =>
    initialForm(channel, kindOptions)
  )
  const [prevKey, setPrevKey] = useState(`${open}:${channel?.id ?? 'new'}`)
  const [saving, setSaving] = useState(false)

  const key = `${open}:${channel?.id ?? 'new'}`
  if (key !== prevKey) {
    setPrevKey(key)
    if (open) setForm(initialForm(channel, kindOptions))
  }

  function patch(next: Partial<FormState>) {
    setForm((prev) => ({ ...prev, ...next }))
  }

  function patchConfig(field: string, value: string) {
    setForm((prev) => ({
      ...prev,
      config: { ...prev.config, [field]: value },
    }))
  }

  function toggleEvent(event: string, checked: boolean) {
    setForm((prev) => ({
      ...prev,
      events: checked
        ? Array.from(new Set([...prev.events, event]))
        : prev.events.filter((item) => item !== event),
    }))
  }

  async function save() {
    const name = form.name.trim()
    if (!name) {
      toast.error('请输入渠道名称')
      return
    }

    const fields = KIND_CONFIG_FIELDS[form.kind] ?? []
    const config: Record<string, unknown> = {}
    for (const field of fields) {
      const value = (form.config[field.key] ?? '').trim()
      if (field.required && !value) {
        toast.error(`请填写${field.label}`)
        return
      }
      if (value) config[field.key] = value
    }

    if (!form.events.length) {
      toast.error('请至少选择一个订阅事件')
      return
    }

    const payload: Api.Notify.Request = {
      name,
      kind: form.kind,
      config,
      events: form.events,
      enabled: form.enabled,
    }

    setSaving(true)
    try {
      if (channel) await fetchUpdateChannel(channel.id, payload)
      else await fetchCreateChannel(payload)
      toast.success(channel ? '渠道已更新' : '渠道已创建')
      onOpenChange(false)
      onSaved()
    } catch (error) {
      toast.error(getErrorMessage(error, '保存通知渠道失败'))
    } finally {
      setSaving(false)
    }
  }

  const fields = KIND_CONFIG_FIELDS[form.kind] ?? []

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-2xl'>
        <DialogHeader>
          <DialogTitle>{channel ? '编辑通知渠道' : '新建通知渠道'}</DialogTitle>
          <DialogDescription>
            扫描完成、新增资产、漏洞与情报事件会按订阅推送到对应渠道。
          </DialogDescription>
        </DialogHeader>

        <div className='flex max-h-[65vh] flex-col gap-4 overflow-y-auto pe-1'>
          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='channel-name'>
                渠道名称
                <span className='text-destructive'>*</span>
              </Label>
              <Input
                id='channel-name'
                value={form.name}
                onChange={(event) => patch({ name: event.target.value })}
                placeholder='例如：安全部飞书群'
                autoComplete='off'
              />
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label>渠道类型</Label>
              <Select
                value={form.kind}
                onValueChange={(value) => patch({ kind: value, config: {} })}
              >
                <SelectTrigger className='w-full' aria-label='渠道类型'>
                  <SelectValue placeholder='选择渠道类型' />
                </SelectTrigger>
                <SelectContent>
                  {kindOptions.map((kind) => (
                    <SelectItem key={kind} value={kind}>
                      {KIND_LABELS[kind] ?? kind}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          {KIND_DESCRIPTIONS[form.kind] ? (
            <p className='text-xs text-muted-foreground'>
              {KIND_DESCRIPTIONS[form.kind]}
            </p>
          ) : null}

          {fields.length ? (
            <div className='grid gap-4 sm:grid-cols-2'>
              {fields.map((field) => (
                <div key={field.key} className='flex flex-col gap-1.5'>
                  <Label htmlFor={`channel-config-${field.key}`}>
                    {field.label}
                    {field.required ? (
                      <span className='text-destructive'>*</span>
                    ) : null}
                  </Label>
                  <Input
                    id={`channel-config-${field.key}`}
                    type={field.secret ? 'password' : 'text'}
                    value={form.config[field.key] ?? ''}
                    onChange={(event) =>
                      patchConfig(field.key, event.target.value)
                    }
                    placeholder={field.placeholder}
                    autoComplete='off'
                  />
                  {field.help ? (
                    <p className='text-xs text-muted-foreground'>
                      {field.help}
                    </p>
                  ) : null}
                </div>
              ))}
            </div>
          ) : null}

          <div className='flex flex-col gap-1.5'>
            <Label>
              订阅事件
              <span className='text-destructive'>*</span>
            </Label>
            <div className='grid gap-2 sm:grid-cols-2'>
              {eventOptions.map((event) => (
                <Label
                  key={event}
                  htmlFor={`channel-event-${event}`}
                  className='flex cursor-pointer items-center gap-2 rounded-md border p-2.5 font-normal transition-colors hover:bg-muted/50'
                >
                  <Checkbox
                    id={`channel-event-${event}`}
                    checked={form.events.includes(event)}
                    onCheckedChange={(checked) =>
                      toggleEvent(event, checked === true)
                    }
                  />
                  <span className='text-sm'>
                    {EVENT_LABELS[event] ?? event}
                  </span>
                </Label>
              ))}
            </div>
          </div>

          <div className='flex items-center justify-between rounded-lg border p-3'>
            <div className='space-y-0.5'>
              <Label htmlFor='channel-enabled'>启用渠道</Label>
              <p className='text-xs text-muted-foreground'>
                停用后不再推送新事件，但保留配置。
              </p>
            </div>
            <Switch
              id='channel-enabled'
              checked={form.enabled}
              onCheckedChange={(enabled) => patch({ enabled })}
              aria-label='启用渠道'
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
