import { CheckIcon, CopyIcon } from 'lucide-react'
import { toast } from 'sonner'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { useCopyToClipboard } from '@/components/shared/use-clipboard'

type CodeBlockProps = {
  /** 复制到剪贴板的原始文本 */
  value: string
  /** 代码块上方的说明文字 */
  label?: string
  /** 复制成功后的 toast 文案 */
  copyToast?: string
  /** 代码区最大高度，超出滚动 */
  maxHeight?: number
  className?: string
}

/**
 * 只读代码块：等宽字体、可横向/纵向滚动，右上角提供复制按钮。
 * 用于接入地址、Bearer Token 等一次性凭据的展示。
 */
export function CodeBlock({
  value,
  label,
  copyToast = '已复制',
  maxHeight = 160,
  className,
}: CodeBlockProps) {
  const { copied, copy } = useCopyToClipboard()

  async function handleCopy() {
    const ok = await copy(value)
    if (ok) toast.success(copyToast)
    else toast.error('复制失败，请手动选择文本')
  }

  return (
    <div
      data-slot='code-block'
      className={cn('overflow-hidden rounded-md border bg-muted/30', className)}
    >
      <div className='flex items-center justify-between gap-2 border-b bg-muted/40 px-2 py-1'>
        <span className='truncate text-xs text-muted-foreground'>
          {label ?? '内容'}
        </span>
        <Button
          type='button'
          variant='ghost'
          size='sm'
          className='h-7 shrink-0 px-1.5 text-xs'
          onClick={() => void handleCopy()}
        >
          {copied ? (
            <CheckIcon className='text-success' aria-hidden='true' />
          ) : (
            <CopyIcon aria-hidden='true' />
          )}
          复制
        </Button>
      </div>
      <pre
        className='overflow-auto p-3 font-mono text-xs leading-relaxed'
        style={{ maxHeight }}
      >
        <code className='break-all whitespace-pre-wrap'>{value || '—'}</code>
      </pre>
    </div>
  )
}
