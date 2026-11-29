import { cn } from '@/lib/utils'

export interface KeyValueItem {
  /** Stable key for React reconciliation; falls back to the item index. */
  id?: string
  label: React.ReactNode
  value: React.ReactNode
}

type KeyValueListProps = React.ComponentProps<'dl'> & {
  items: KeyValueItem[]
  /** Column count on `sm+` screens; defaults to a single column. */
  columns?: 1 | 2
  /** Rendered instead of the list when `items` is empty; defaults to nothing. */
  empty?: React.ReactNode
}

/** Definition list for detail views (label above value, optional two columns). */
export function KeyValueList({
  items,
  columns = 1,
  empty = null,
  className,
  ...props
}: KeyValueListProps) {
  if (items.length === 0) return <>{empty}</>

  return (
    <dl
      className={cn(
        'grid gap-x-8 gap-y-3',
        columns === 2 && 'sm:grid-cols-2',
        className
      )}
      {...props}
    >
      {items.map((item, index) => (
        <div key={item.id ?? index} className='min-w-0'>
          <dt className='text-sm text-muted-foreground'>{item.label}</dt>
          <dd className='mt-0.5 text-sm font-medium break-words'>
            {item.value}
          </dd>
        </div>
      ))}
    </dl>
  )
}
