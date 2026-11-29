import { CheckIcon, CopyIcon } from 'lucide-react'
import { cn } from '@/lib/utils'
import { useCopyToClipboard } from './use-clipboard'

type CopyableTextProps = React.ComponentProps<'button'> & {
  /** The text that gets written to the clipboard. */
  value: string
  /** Display content; defaults to `value`. */
  children?: React.ReactNode
  /** Base for the accessible name (`Copy {label}`); defaults to `value`. */
  label?: string
}

/**
 * Monospace text that copies itself to the clipboard on click, with a check
 * mark + announced feedback while copied. Long values are truncated with a
 * `title` tooltip for the full text.
 */
export function CopyableText({
  value,
  children,
  label,
  type = 'button',
  className,
  onClick,
  ...props
}: CopyableTextProps) {
  const { copied, copy } = useCopyToClipboard()
  const name = label ?? value

  return (
    <span
      className={cn('inline-flex max-w-full min-w-0 items-center', className)}
    >
      <button
        type={type}
        title={value}
        aria-label={`${copied ? 'Copied' : 'Copy'} ${name}`}
        onClick={(event) => {
          void copy(value)
          onClick?.(event)
        }}
        className='inline-flex h-6 max-w-full min-w-0 items-center gap-1 rounded-sm px-1 font-mono text-xs text-foreground transition-colors outline-none hover:bg-accent hover:text-accent-foreground focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:pointer-events-none disabled:opacity-50'
        {...props}
      >
        <span className='truncate'>{children ?? value}</span>
        {copied ? (
          <CheckIcon
            aria-hidden='true'
            className='size-3.5 shrink-0 text-success'
          />
        ) : (
          <CopyIcon
            aria-hidden='true'
            className='size-3.5 shrink-0 text-muted-foreground'
          />
        )}
      </button>
      <span aria-live='polite' role='status' className='sr-only'>
        {copied ? `${name} copied to clipboard` : ''}
      </span>
    </span>
  )
}
