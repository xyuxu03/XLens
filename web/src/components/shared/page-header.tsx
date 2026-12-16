import { ChevronRightIcon } from 'lucide-react'
import { cn } from '@/lib/utils'

interface PageBreadcrumb {
  label: React.ReactNode
  href?: string
}

type PageHeaderProps = React.ComponentProps<'header'> & {
  title: React.ReactNode
  description?: React.ReactNode
  /** Breadcrumb trail; the last entry is rendered as the current page. */
  breadcrumbs?: PageBreadcrumb[]
  /** Action buttons rendered at the end of the header row. */
  actions?: React.ReactNode
}

/**
 * Page heading with an `h1`, optional description, breadcrumb trail and an
 * action row. `children` is rendered below the header row (tabs, alerts, ...).
 */
export function PageHeader({
  title,
  description,
  breadcrumbs,
  actions,
  children,
  className,
  ...props
}: PageHeaderProps) {
  return (
    <header className={cn('flex flex-col gap-4', className)} {...props}>
      <div className='flex flex-wrap items-end justify-between gap-3'>
        <div className='min-w-0 space-y-1'>
          {breadcrumbs && breadcrumbs.length > 0 && (
            <nav aria-label='Breadcrumb'>
              <ol className='flex flex-wrap items-center gap-1.5 text-sm text-muted-foreground'>
                {breadcrumbs.map((crumb, index) => {
                  const isLast = index === breadcrumbs.length - 1
                  return (
                    <li
                      key={index}
                      className='flex min-w-0 items-center gap-1.5'
                    >
                      {index > 0 && (
                        <ChevronRightIcon
                          aria-hidden='true'
                          className='size-3.5 shrink-0 opacity-70'
                        />
                      )}
                      {crumb.href && !isLast ? (
                        <a
                          href={crumb.href}
                          className='truncate transition-colors hover:text-foreground'
                        >
                          {crumb.label}
                        </a>
                      ) : (
                        <span
                          aria-current={isLast ? 'page' : undefined}
                          className={cn(
                            'truncate',
                            isLast && 'font-medium text-foreground'
                          )}
                        >
                          {crumb.label}
                        </span>
                      )}
                    </li>
                  )
                })}
              </ol>
            </nav>
          )}
          <h1 className='text-3xl font-bold tracking-tight'>{title}</h1>
          {description != null && (
            <p className='max-w-3xl text-sm text-muted-foreground'>
              {description}
            </p>
          )}
        </div>
        {actions && (
          <div className='flex shrink-0 flex-wrap items-center gap-2'>
            {actions}
          </div>
        )}
      </div>
      {children && <div>{children}</div>}
    </header>
  )
}
