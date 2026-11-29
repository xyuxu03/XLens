import { useState } from 'react'
import { fetchCreateMCPToken } from '@/api'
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
import { fromDateTimeLocal } from '../utils'
import { ToolPicker } from './tool-picker'

type TokenIssueDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** 工具目录（来自 policy.tools） */
  tools: Api.MCP.ToolPolicy[]
  onIssued: (created: Api.MCP.TokenCreated) => void
}

type IssueForm = {
  name: string
  expiresLocal: string
  restricted: boolean
  tools: string[]
}

function emptyForm(): IssueForm {
  return { name: '', expiresLocal: '', restricted: false, tools: [] }
}

/** 签发 Token：用途名称、可选过期时间与可选工具白名单 */
export function TokenIssueDialog({
  open,
  onOpenChange,
  tools,
  onIssued,
}: TokenIssueDialogProps) {
  const [form, setForm] = useState<IssueForm>(emptyForm)
  const [submitting, setSubmitting] = useState(false)

  function handleOpenChange(next: boolean) {
    onOpenChange(next)
    if (!next) setForm(emptyForm())
  }

  async function submit() {
    const name = form.name.trim()
    if (!name) {
      toast.error('请输入 Token 用途名称')
      return
    }

    const expiresAt = fromDateTimeLocal(form.expiresLocal)
    if (form.expiresLocal && !expiresAt) {
      toast.error('过期时间格式不正确')
      return
    }
    if (expiresAt && new Date(expiresAt).getTime() <= Date.now()) {
      toast.error('过期时间必须晚于当前时间')
      return
    }
    if (form.restricted && form.tools.length === 0) {
      toast.error('请至少选择一个可调用工具，或关闭工具限制')
      return
    }

    setSubmitting(true)
    try {
      const created = await fetchCreateMCPToken(name, {
        ...(form.restricted ? { allowed_tools: form.tools } : {}),
        ...(expiresAt ? { expires_at: expiresAt } : {}),
      })
      toast.success('Token 已签发')
      onIssued(created)
      handleOpenChange(false)
    } catch (error) {
      toast.error(getErrorMessage(error, '签发 Token 失败'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>签发 MCP Token</DialogTitle>
          <DialogDescription>
            为某个 AI 客户端签发独立凭据；可选限制到期时间与可调用的工具。
          </DialogDescription>
        </DialogHeader>

        <div className='flex flex-col gap-4'>
          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='mcp-token-name'>
              用途名称 <span className='text-destructive'>*</span>
            </Label>
            <Input
              id='mcp-token-name'
              value={form.name}
              onChange={(event) =>
                setForm((prev) => ({ ...prev, name: event.target.value }))
              }
              placeholder='例如：Claude Code / 本地 opencode'
              autoComplete='off'
            />
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='mcp-token-expires'>过期时间</Label>
            <Input
              id='mcp-token-expires'
              type='datetime-local'
              value={form.expiresLocal}
              onChange={(event) =>
                setForm((prev) => ({
                  ...prev,
                  expiresLocal: event.target.value,
                }))
              }
            />
            <p className='text-xs text-muted-foreground'>留空表示长期有效。</p>
          </div>

          <div className='flex items-center justify-between gap-3 rounded-lg border p-3'>
            <div className='space-y-0.5'>
              <Label htmlFor='mcp-token-restricted'>限制可调用工具</Label>
              <p className='text-xs text-muted-foreground'>
                关闭时该 Token 可调用全部已启用工具。
              </p>
            </div>
            <Switch
              id='mcp-token-restricted'
              checked={form.restricted}
              onCheckedChange={(checked) =>
                setForm((prev) => ({ ...prev, restricted: checked }))
              }
            />
          </div>

          {form.restricted ? (
            <ToolPicker
              id='mcp-issue-tools'
              tools={tools}
              value={form.tools}
              onChange={(next) => setForm((prev) => ({ ...prev, tools: next }))}
              disabled={submitting}
            />
          ) : null}
        </div>

        <DialogFooter>
          <Button
            type='button'
            variant='outline'
            onClick={() => handleOpenChange(false)}
            disabled={submitting}
          >
            取消
          </Button>
          <Button
            type='button'
            onClick={() => void submit()}
            disabled={submitting}
          >
            {submitting ? (
              <>
                <LoaderCircleIcon className='animate-spin' aria-hidden='true' />
                签发中…
              </>
            ) : (
              '签发'
            )}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
