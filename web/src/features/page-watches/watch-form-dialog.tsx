import { useState } from 'react'
import { LoaderCircleIcon } from 'lucide-react'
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
import {
  watchToFormValues,
  validateWatchForm,
  WATCH_INTERVAL_BOUNDS,
  type WatchFormIssues,
  type WatchFormValues,
} from './utils'

type WatchFormDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** 编辑中的监控；null = 新建。创建时使用 projectId。 */
  watch: Api.PageWatch.Watch | null
  projectId: string
  onSubmit: (
    payload:
      | { mode: 'create'; data: Api.PageWatch.CreateWatchRequest }
      | { mode: 'update'; data: Api.PageWatch.UpdateWatchRequest }
  ) => void
  saving: boolean
}

function emptyValues(): WatchFormValues {
  return {
    url: '',
    kind: 'page',
    enabled: true,
    intervalSeconds: '3600',
    cron: '',
  }
}

/**
 * 新建 / 编辑页面监控。抓取本身由固定管线（executor + 扫描调度）执行：
 * 表单只决定目标（URL/kind）和节奏（间隔或 cron，二选一），没有
 * “立即抓取”入口 —— 后端刻意不提供第二条扫描链路。
 */
export function WatchFormDialog({
  open,
  onOpenChange,
  watch,
  projectId,
  onSubmit,
  saving,
}: WatchFormDialogProps) {
  const [form, setForm] = useState<WatchFormValues>(() => emptyValues())
  const [shownIssues, setShownIssues] = useState<WatchFormIssues>({})
  const [prevKey, setPrevKey] = useState('')
  const key = `${open}:${watch?.id ?? 'new'}`
  if (key !== prevKey) {
    setPrevKey(key)
    if (open) {
      setForm(watch ? watchToFormValues(watch) : emptyValues())
      setShownIssues({})
    }
  }

  function patch(next: Partial<WatchFormValues>) {
    setForm((prev) => ({ ...prev, ...next }))
  }

  function save() {
    const issues = validateWatchForm(form)
    setShownIssues(issues)
    if (issues.url || issues.schedule || issues.intervalSeconds) return
    if (watch) {
      const data: Api.PageWatch.UpdateWatchRequest = {
        url: form.url.trim(),
        kind: form.kind,
        enabled: form.enabled,
      }
      if (form.cron.trim()) data.cron = form.cron.trim()
      else data.interval_seconds = Number(form.intervalSeconds.trim() || 0)
      onSubmit({ mode: 'update', data })
      return
    }
    const data: Api.PageWatch.CreateWatchRequest = {
      project_id: projectId,
      url: form.url.trim(),
      kind: form.kind,
      enabled: form.enabled,
    }
    if (form.cron.trim()) data.cron = form.cron.trim()
    else data.interval_seconds = Number(form.intervalSeconds.trim() || 0)
    onSubmit({ mode: 'create', data })
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle>{watch ? '编辑监控' : '新建监控'}</DialogTitle>
          <DialogDescription>
            监控由固定管线周期抓取：这里只配置目标与节奏，不会立即发起 请求。URL
            将被归一化（小写主机、去默认端口、去锚点），且 不允许携带凭据。
          </DialogDescription>
        </DialogHeader>

        <div className='flex flex-col gap-4'>
          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='watch-url'>监控 URL</Label>
            <Input
              id='watch-url'
              className='font-mono text-xs'
              value={form.url}
              onChange={(event) => patch({ url: event.target.value })}
              aria-invalid={Boolean(shownIssues.url)}
              placeholder='https://example.com/login'
            />
            {shownIssues.url ? (
              <p className='text-xs text-destructive' role='alert'>
                {shownIssues.url}
              </p>
            ) : null}
          </div>

          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='watch-kind'>类型</Label>
              <Select
                value={form.kind}
                onValueChange={(value) =>
                  patch({ kind: value as Api.PageWatch.WatchKind })
                }
              >
                <SelectTrigger id='watch-kind' className='w-full'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value='page'>页面</SelectItem>
                  <SelectItem value='js'>JS 资产</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className='flex items-end'>
              <div className='flex w-full items-center justify-between rounded-lg border p-3'>
                <div className='space-y-0.5'>
                  <Label htmlFor='watch-enabled'>启用监控</Label>
                </div>
                <Switch
                  id='watch-enabled'
                  checked={form.enabled}
                  onCheckedChange={(enabled) => patch({ enabled })}
                />
              </div>
            </div>
          </div>

          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='watch-interval'>抓取间隔（秒）</Label>
              <Input
                id='watch-interval'
                type='number'
                min={WATCH_INTERVAL_BOUNDS.min}
                max={WATCH_INTERVAL_BOUNDS.max}
                step={1}
                value={form.intervalSeconds}
                onChange={(event) =>
                  patch({ intervalSeconds: event.target.value })
                }
                aria-invalid={Boolean(shownIssues.intervalSeconds)}
                placeholder={`${WATCH_INTERVAL_BOUNDS.min} – ${WATCH_INTERVAL_BOUNDS.max}`}
              />
              {shownIssues.intervalSeconds ? (
                <p className='text-xs text-destructive' role='alert'>
                  {shownIssues.intervalSeconds}
                </p>
              ) : null}
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='watch-cron'>或 cron 表达式</Label>
              <Input
                id='watch-cron'
                className='font-mono text-xs'
                value={form.cron}
                onChange={(event) => patch({ cron: event.target.value })}
                aria-invalid={Boolean(shownIssues.schedule)}
                placeholder='0 */6 * * *'
              />
              {shownIssues.schedule ? (
                <p className='text-xs text-destructive' role='alert'>
                  {shownIssues.schedule}
                </p>
              ) : (
                <p className='text-xs text-muted-foreground'>
                  间隔与 cron 二选一
                </p>
              )}
            </div>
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
          <Button type='button' onClick={save} disabled={saving}>
            {saving ? (
              <LoaderCircleIcon className='animate-spin' aria-hidden='true' />
            ) : null}
            {watch ? '保存修改' : '创建监控'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
