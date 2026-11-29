import { cn } from '@/lib/utils'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'

const WIDTH_CLASSES = {
  sm: 'sm:max-w-sm',
  md: 'sm:max-w-md',
  lg: 'sm:max-w-lg',
  xl: 'sm:max-w-xl',
  '2xl': 'sm:max-w-2xl',
} as const

type DetailSheetProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: React.ReactNode
  description?: React.ReactNode
  /** Sheet width on `sm+` screens; defaults to `md`. */
  width?: keyof typeof WIDTH_CLASSES
  /** Sticky footer content (action buttons). */
  footer?: React.ReactNode
  children?: React.ReactNode
  /** Extra classes for the sheet content panel. */
  className?: string
  /** Extra classes for the scrollable body region. */
  bodyClassName?: string
}

/**
 * Side sheet for entity details, on top of the default shadcn Sheet. The body
 * is the scrollable region; the header stays fixed above it.
 */
export function DetailSheet({
  open,
  onOpenChange,
  title,
  description,
  width = 'md',
  footer,
  children,
  className,
  bodyClassName,
}: DetailSheetProps) {
  const hasDescription = description !== undefined && description !== null

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        side='right'
        {...(!hasDescription && { 'aria-describedby': undefined })}
        className={cn(WIDTH_CLASSES[width], className)}
      >
        <SheetHeader>
          <SheetTitle>{title}</SheetTitle>
          {hasDescription && <SheetDescription>{description}</SheetDescription>}
        </SheetHeader>
        <div
          data-slot='detail-sheet-body'
          className={cn(
            'min-h-0 flex-1 overflow-y-auto px-4 pb-4',
            bodyClassName
          )}
        >
          {children}
        </div>
        {footer != null && (
          <SheetFooter className='border-t'>{footer}</SheetFooter>
        )}
      </SheetContent>
    </Sheet>
  )
}
