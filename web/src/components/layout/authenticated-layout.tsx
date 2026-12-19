import { useLayoutEffect, useRef } from 'react'
import { Outlet, useRouterState } from '@tanstack/react-router'
import { getCookie } from '@/lib/cookies'
import { cn } from '@/lib/utils'
import { LayoutProvider } from '@/context/layout-provider'
import { SearchProvider } from '@/context/search-provider'
import { SidebarInset, SidebarProvider } from '@/components/ui/sidebar'
import { AppSidebar } from '@/components/layout/app-sidebar'
import { Header } from '@/components/layout/header'
import { PageBreadcrumb } from '@/components/layout/page-breadcrumb'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { SkipToMain } from '@/components/skip-to-main'
import { ThemeSwitch } from '@/components/theme-switch'

type AuthenticatedLayoutProps = {
  children?: React.ReactNode
}

export function AuthenticatedLayout({ children }: AuthenticatedLayoutProps) {
  const defaultOpen = getCookie('sidebar_state') !== 'false'
  const scrollRef = useRef<HTMLDivElement>(null)
  // Follow the committed match, not the pending URL: location.pathname changes
  // before the next route is ready, which would scroll the outgoing page.
  const committedPathname = useRouterState({
    select: (state) => state.matches[state.matches.length - 1]?.pathname,
  })

  // Reset before paint, after the new match has committed.
  useLayoutEffect(() => {
    if (!committedPathname) return
    scrollRef.current?.scrollTo(0, 0)
  }, [committedPathname])

  return (
    <SearchProvider>
      <LayoutProvider>
        <SidebarProvider defaultOpen={defaultOpen}>
          <SkipToMain />
          <AppSidebar />
          <SidebarInset
            className={cn(
              '@container/content',
              'min-h-0 min-w-0',
              // The app shell is always viewport-sized. Pages may be tall, but
              // their scroll belongs to the screen pane, never the document.
              'h-svh overflow-hidden',
              'peer-data-[variant=inset]:h-[calc(100svh-(var(--spacing)*4))]'
            )}
          >
            <div
              ref={scrollRef}
              data-slot='app-scroll'
              className='flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain [scrollbar-gutter:stable]'
            >
              <Header>
                <PageBreadcrumb className='me-auto min-w-0' />
                <div className='ms-auto flex items-center gap-2 sm:gap-4'>
                  <Search />
                  <ThemeSwitch />
                  <ProfileDropdown />
                </div>
              </Header>
              <div
                data-slot='app-content'
                className='flex min-h-[calc(100%-3.5rem)] flex-1 flex-col'
              >
                <main id='content' className='flex min-h-0 flex-1 flex-col'>
                  {children ?? <Outlet />}
                </main>
              </div>
            </div>
          </SidebarInset>
        </SidebarProvider>
      </LayoutProvider>
    </SearchProvider>
  )
}
