import { CheckIcon, CopyIcon, TriangleAlertIcon } from 'lucide-react'
import { toast } from 'sonner'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { useCopyToClipboard } from '@/components/shared/use-clipboard'
import { CodeBlock } from './code-block'

type TokenCreatedDialogProps = {
  /** 非空即打开；明文 Token 与 opencode 配置只在此处展示一次 */
  created: Api.MCP.TokenCreated | null
  onOpenChange: (open: boolean) => void
}

/** 签发成功：展示 Bearer Token、接入地址与 opencode 配置（仅此一次） */
export function TokenCreatedDialog({
  created,
  onOpenChange,
}: TokenCreatedDialogProps) {
  const { copied, copy } = useCopyToClipboard()

  async function copyOpencodeConfig() {
    if (!created) return
    const ok = await copy(created.opencode_config)
    if (ok) toast.success('opencode 配置已复制')
    else toast.error('复制失败，请手动选择文本')
  }

  return (
    <Dialog open={created !== null} onOpenChange={onOpenChange}>
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle>Token 签发成功</DialogTitle>
          <DialogDescription>
            {created
              ? `「${created.name}」已签发，请立即保存以下凭据。`
              : '请立即保存以下凭据。'}
          </DialogDescription>
        </DialogHeader>

        {created ? (
          <div className='flex flex-col gap-4'>
            <Alert>
              <TriangleAlertIcon />
              <AlertTitle>仅显示一次</AlertTitle>
              <AlertDescription>
                {created.hint ??
                  'Token 明文与客户端配置关闭后无法再次查看，只能重新签发。'}
              </AlertDescription>
            </Alert>

            <div className='flex flex-col gap-1.5'>
              <p className='text-sm font-medium'>Bearer Token</p>
              <CodeBlock
                value={created.token}
                label='Token 明文'
                copyToast='Token 已复制'
              />
            </div>

            <div className='flex flex-col gap-1.5'>
              <p className='text-sm font-medium'>接入地址</p>
              <CodeBlock
                value={created.url}
                label='MCP 接入地址'
                copyToast='接入地址已复制'
              />
            </div>

            <div className='flex flex-col gap-1.5'>
              <div className='flex items-center justify-between gap-2'>
                <Label htmlFor='mcp-created-opencode'>opencode 配置</Label>
                <Button
                  type='button'
                  variant='ghost'
                  size='sm'
                  className='h-7 px-1.5 text-xs'
                  onClick={() => void copyOpencodeConfig()}
                >
                  {copied ? (
                    <CheckIcon className='text-success' aria-hidden='true' />
                  ) : (
                    <CopyIcon aria-hidden='true' />
                  )}
                  复制
                </Button>
              </div>
              <Textarea
                id='mcp-created-opencode'
                readOnly
                rows={9}
                value={created.opencode_config}
                aria-label='opencode 配置内容'
                className='font-mono text-xs'
              />
            </div>
          </div>
        ) : null}

        <DialogFooter>
          <Button type='button' onClick={() => onOpenChange(false)}>
            我已保存
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
