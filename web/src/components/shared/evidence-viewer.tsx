import { useState } from 'react'
import { CheckIcon, ChevronDownIcon, CopyIcon } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { useCopyToClipboard } from './use-clipboard'

function toText(data: unknown): string {
  if (typeof data === 'string') return data
  if (data === undefined) return ''
  try {
    return JSON.stringify(data, null, 2) ?? String(data)
  } catch {
    // Circular references and other unserializable values.
    return String(data)
  }
}

type EvidenceViewerProps = {
  /** Evidence payload; objects are pretty-printed as JSON, strings shown as-is. */
  data: unknown
  /** Header label; defaults to `Evidence`. */
  title?: string
  collapsible?: boolean
  defaultCollapsed?: boolean
  /** Max height of the scrollable evidence block, in pixels. */
  maxHeight?: number
  className?: string
}

/**
 * Safe viewer for evidence payloads (raw text or JSON). Content is rendered
 * as plain text nodes only — HTML is never injected — with copy and collapse
 * controls.
 */
export function EvidenceViewer({
  data,
  title = 'Evidence',
  collapsible = true,
  defaultCollapsed = false,
  maxHeight = 320,
  className,
}: EvidenceViewerProps) {
  const [open, setOpen] = useState(!defaultCollapsed)
  const { copied, copy } = useCopyToClipboard()
  const text = toText(data)

  return (
    <Collapsible
      open={open}
      onOpenChange={setOpen}
      data-slot='evidence-viewer'
      className={cn('overflow-hidden rounded-lg border bg-muted/30', className)}
    >
      <div className='flex items-center justify-between gap-2 border-b bg-muted/40 px-2 py-1'>
        <span className='truncate text-xs font-medium text-muted-foreground'>
          {title}
        </span>
        <div className='flex shrink-0 items-center gap-0.5'>
          <Button
            variant='ghost'
            size='icon'
            className='size-7'
            aria-label={copied ? 'Copied evidence' : 'Copy evidence'}
            onClick={() => void copy(text)}
          >
            {copied ? <CheckIcon className='text-success' /> : <CopyIcon />}
          </Button>
          {collapsible && (
            <CollapsibleTrigger asChild>
              <Button
                variant='ghost'
                size='icon'
                className='size-7'
                aria-label={open ? 'Hide evidence' : 'Show evidence'}
              >
                <ChevronDownIcon
                  className={cn('transition-transform', !open && '-rotate-90')}
                />
              </Button>
            </CollapsibleTrigger>
          )}
        </div>
      </div>
      <CollapsibleContent>
        <pre
          className='overflow-auto p-3 font-mono text-xs leading-relaxed'
          style={{ maxHeight }}
        >
          <code>{text}</code>
        </pre>
      </CollapsibleContent>
    </Collapsible>
  )
}
