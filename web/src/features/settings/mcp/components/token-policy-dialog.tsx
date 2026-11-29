import { useState } from 'react'
import { fetchUpdateMCPTokenPolicy } from '@/api'
import { LoaderCircleIcon } from 'lucide-react'
import { toast } from 'sonner'
import { formatDateTime } from '@/lib/format'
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
import { fromDateTimeLocal, toDateTimeLocal, tokenToolsLabel } from '../utils'
import { ToolPicker } from './tool-picker'

type TokenPolicyDialogProps = {
  /** 非空即打开；父组件以 `key` 重新挂载以重置表单 */
  token: Api.MCP.TokenRow | null
  tools: Api.MCP.ToolPolicy[]
  onOpenChange: (open: boolean) => void
  /** 保存成功后通知父组件刷新列表 */
  onSaved: () => void
}

/**
 * Token 权限：到期时间、可调用工具白名单与停用开关。
 *
 * PATCH 语义：字段缺省表示「保持原值」，因此空白的到期时间不会清除已有
 * 到期设置；关闭工具限制时提交全部已启用工具名（等价于不限制）。
 */
export function TokenPolicyDialog({
  token,
  tools,
  onOpenChange,
  onSaved,
}: TokenPolicyDialogProps) {
  const [expiresLocal, setExpiresLocal] = useState(() =>
    toDateTimeLocal(token?.expires_at)
  )
  const [restricted, setRestricted] = useState(
    () => token?.allowed_tools != null
  )
  const [selectedTools, setSelectedTools] = useState<string[]>(
    () => token?.allowed_tools ?? []
  )
  const [disabled, setDisabled] = useState(() => token?.disabled ?? false)
  const [saving, setSaving] = useState(false)

  async function save() {
    if (!token) return

    const expiresAt = fromDateTimeLocal(expiresLocal)
    if (expiresLocal && !expiresAt) {
      toast.error('过期时间格式不正确')
      return
    }
    if (expiresAt && new Date(expiresAt).getTime() <= Date.now()) {
      toast.error('过期时间必须晚于当前时间')
      return
    }
    if (restricted && selectedTools.length === 0) {
      toast.error('请至少选择一个可调用工具，或关闭工具限制')
      return
    }

    setSaving(true)
    try {
      await fetchUpdateMCPTokenPolicy(token.id, {
        allowed_tools: restricted
          ? selectedTools
          : tools.map((tool) => tool.name),
        ...(expiresAt ? { expires_at: expiresAt } : {}),
        disabled,
      })
      toast.success('Token 权限已更新')
      onSaved()
      onOpenChange(false)
    } catch (error) {
      toast.error(getErrorMessage(error, '更新 Token 权限失败'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={token !== null} onOpenChange={onOpenChange}>
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>Token 权限</DialogTitle>
          <DialogDescription>
            {token
              ? `${token.name} · 创建于 ${formatDateTime(
                  token.created_at
                )} · ${tokenToolsLabel(token)}`
              : '调整 Token 的到期时间与可调用工具。'}
          </DialogDescription>
        </DialogHeader>

        <div className='flex flex-col gap-4'>
          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='mcp-policy-expires'>过期时间</Label>
            <Input
              id='mcp-policy-expires'
              type='datetime-local'
              value={expiresLocal}
              onChange={(event) => setExpiresLocal(event.target.value)}
              disabled={saving}
            />
            <p className='text-xs text-muted-foreground'>
              留空表示不修改已有到期时间；设置后必须晚于当前时间。
            </p>
          </div>

          <div className='flex items-center justify-between gap-3 rounded-lg border p-3'>
            <div className='space-y-0.5'>
              <Label htmlFor='mcp-policy-disabled'>停用此 Token</Label>
              <p className='text-xs text-muted-foreground'>
                停用后立即无法用于 MCP 认证，可随时重新启用。
              </p>
            </div>
            <Switch
              id='mcp-policy-disabled'
              checked={disabled}
              onCheckedChange={setDisabled}
              disabled={saving}
            />
          </div>

          <div className='flex items-center justify-between gap-3 rounded-lg border p-3'>
            <div className='space-y-0.5'>
              <Label htmlFor='mcp-policy-restricted'>限制可调用工具</Label>
              <p className='text-xs text-muted-foreground'>
                关闭时该 Token 可调用全部已启用工具。
              </p>
            </div>
            <Switch
              id='mcp-policy-restricted'
              checked={restricted}
              onCheckedChange={setRestricted}
              disabled={saving}
            />
          </div>

          {restricted ? (
            <ToolPicker
              id='mcp-policy-tools'
              tools={tools}
              value={selectedTools}
              onChange={setSelectedTools}
              disabled={saving}
            />
          ) : null}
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
                <LoaderCircleIcon className='animate-spin' aria-hidden='true' />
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
