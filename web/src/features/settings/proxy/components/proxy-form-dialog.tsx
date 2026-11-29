import { useState } from 'react'
import { fetchCreateProxy, fetchUpdateProxy } from '@/api'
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
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

const PROXY_URL_PATTERN = /^(http|https|socks5):\/\/.+/i

type ProxyFormState = {
  name: string
  url: string
  note: string
  enabled: boolean
}

function initialForm(proxy: Api.Proxy.ProxyItem | null): ProxyFormState {
  return {
    name: proxy?.name ?? '',
    url: proxy?.url ?? '',
    note: proxy?.note ?? '',
    enabled: proxy?.enabled ?? true,
  }
}

type ProxyFormDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  proxy: Api.Proxy.ProxyItem | null
  onSaved: () => void | Promise<void>
}

/** 新增 / 编辑代理池条目 */
export function ProxyFormDialog({
  open,
  onOpenChange,
  proxy,
  onSaved,
}: ProxyFormDialogProps) {
  const [form, setForm] = useState<ProxyFormState>(() => initialForm(proxy))
  const [prevKey, setPrevKey] = useState(`${open}:${proxy?.id ?? 'new'}`)
  const [saving, setSaving] = useState(false)

  const key = `${open}:${proxy?.id ?? 'new'}`
  if (key !== prevKey) {
    setPrevKey(key)
    if (open) setForm(initialForm(proxy))
  }

  function patch(next: Partial<ProxyFormState>) {
    setForm((prev) => ({ ...prev, ...next }))
  }

  async function save() {
    const name = form.name.trim()
    const url = form.url.trim()
    const note = form.note.trim()

    if (!name) {
      toast.error('请输入代理名称')
      return
    }
    if (!PROXY_URL_PATTERN.test(url)) {
      toast.error('代理地址需以 http://、https:// 或 socks5:// 开头')
      return
    }

    setSaving(true)
    try {
      const payload: Api.Proxy.CreateProxy = {
        name,
        url,
        note: note || undefined,
        enabled: form.enabled,
      }
      if (proxy) await fetchUpdateProxy(proxy.id, payload)
      else await fetchCreateProxy(payload)
      toast.success(proxy ? '代理已更新' : '代理已创建')
      onOpenChange(false)
      await onSaved()
    } catch (error) {
      toast.error(getErrorMessage(error, '保存代理失败'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>{proxy ? '编辑代理' : '新增代理'}</DialogTitle>
          <DialogDescription>
            支持 http / https / socks5 出口，保存后对之后启动的扫描生效。
          </DialogDescription>
        </DialogHeader>

        <div className='flex flex-col gap-4'>
          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='proxy-name'>名称</Label>
            <Input
              id='proxy-name'
              value={form.name}
              onChange={(event) => patch({ name: event.target.value })}
              placeholder='例如：办公网出口'
              autoComplete='off'
            />
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='proxy-url'>地址</Label>
            <Input
              id='proxy-url'
              value={form.url}
              onChange={(event) => patch({ url: event.target.value })}
              placeholder='http://127.0.0.1:8080'
              className='font-mono'
              autoComplete='off'
              spellCheck={false}
            />
            <p className='text-xs text-muted-foreground'>
              必须以 http://、https:// 或 socks5:// 开头。
            </p>
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='proxy-note'>备注（可选）</Label>
            <Textarea
              id='proxy-note'
              rows={3}
              value={form.note}
              onChange={(event) => patch({ note: event.target.value })}
              placeholder='用途、负责人或带宽限制'
            />
          </div>

          <div className='flex items-center justify-between rounded-lg border p-3'>
            <div className='space-y-0.5'>
              <Label htmlFor='proxy-enabled'>启用代理</Label>
              <p className='text-xs text-muted-foreground'>
                停用后不能被设为默认，也不会出现在项目代理选项中。
              </p>
            </div>
            <Switch
              id='proxy-enabled'
              checked={form.enabled}
              onCheckedChange={(enabled) => patch({ enabled })}
              aria-label='启用代理'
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
