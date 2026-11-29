import { useLocation } from '@tanstack/react-router'
import { ChevronRight } from 'lucide-react'
import { cn } from '@/lib/utils'
import { matchNavTrail } from './data/sidebar-data'

type PageBreadcrumbProps = {
  className?: string
}

/** 基于导航配置的当前页上下文（面包屑），无匹配时不渲染 */
export function PageBreadcrumb({ className }: PageBreadcrumbProps) {
  const pathname = useLocation({ select: (location) => location.pathname })
  const trail = matchNavTrail(pathname)

  if (!trail) return null

  const crumbs = [trail.groupTitle, ...trail.titles]

  return (
    <nav aria-label='面包屑' className={cn('min-w-0', className)}>
      <ol className='flex min-w-0 items-center gap-1.5 text-sm'>
        {crumbs.map((crumb, index) => {
          const isLast = index === crumbs.length - 1
          return (
            <li
              key={`${crumb}-${index}`}
              className='flex min-w-0 items-center gap-1.5'
            >
              {index > 0 && (
                <ChevronRight
                  aria-hidden='true'
                  className='size-4 shrink-0 text-muted-foreground'
                />
              )}
              <span
                aria-current={isLast ? 'page' : undefined}
                className={cn(
                  'truncate',
                  isLast
                    ? 'font-medium text-foreground'
                    : 'text-muted-foreground'
                )}
              >
                {crumb}
              </span>
            </li>
          )
        })}
      </ol>
    </nav>
  )
}
