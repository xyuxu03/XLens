import { type ReactNode, useState } from 'react'
import { Link, useLocation } from '@tanstack/react-router'
import { ChevronRight } from 'lucide-react'
import { useAuthUserView } from '@/hooks/use-capabilities'
import { usePrefetchOnHover } from '@/hooks/use-prefetch-on-hover'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  SidebarGroup,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
  useSidebar,
} from '@/components/ui/sidebar'
import { Badge } from '../ui/badge'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '../ui/dropdown-menu'
import { filterNavItemsByRole } from './data/sidebar-data'
import {
  type NavCollapsible,
  type NavItem,
  type NavLink,
  type NavGroup as NavGroupProps,
} from './types'

export function NavGroup({ title, items }: NavGroupProps) {
  // Subscribe to the sidebar context once for the whole group; children receive
  // the few values they need as props instead of each running useSidebar().
  const { state, isMobile, setOpenMobile } = useSidebar()
  const user = useAuthUserView()
  const pathname = useLocation({ select: (location) => location.pathname })
  const visibleItems = filterNavItemsByRole(items, user?.role)
  const closeMobileSidebar = () => setOpenMobile(false)

  if (!visibleItems.length) return null

  return (
    <SidebarGroup>
      <SidebarGroupLabel>{title}</SidebarGroupLabel>
      <SidebarMenu>
        {visibleItems.map((item) => {
          const key = `${item.title}-${item.url}`

          if (!item.items)
            return (
              <SidebarMenuLink
                key={key}
                item={item}
                href={pathname}
                onNavigate={closeMobileSidebar}
              />
            )

          if (state === 'collapsed' && !isMobile)
            return (
              <SidebarMenuCollapsedDropdown
                key={key}
                item={item}
                href={pathname}
              />
            )

          return (
            <SidebarMenuCollapsible
              key={key}
              item={item}
              href={pathname}
              pathname={pathname}
              onNavigate={closeMobileSidebar}
            />
          )
        })}
      </SidebarMenu>
    </SidebarGroup>
  )
}

function NavBadge({ children }: { children: ReactNode }) {
  return <Badge className='rounded-full px-1 py-0 text-xs'>{children}</Badge>
}

function SidebarMenuLink({
  item,
  href,
  onNavigate,
}: {
  item: NavLink
  href: string
  onNavigate: () => void
}) {
  const prefetch = usePrefetchOnHover(String(item.url))
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        asChild
        isActive={checkIsActive(href, item)}
        tooltip={item.title}
      >
        <Link {...prefetch} to={item.url} viewTransition onClick={onNavigate}>
          {item.icon && <item.icon />}
          <span>{item.title}</span>
          {item.badge && <NavBadge>{item.badge}</NavBadge>}
        </Link>
      </SidebarMenuButton>
    </SidebarMenuItem>
  )
}

function SidebarSubMenuLink({
  item,
  href,
  onNavigate,
}: {
  item: NavCollapsible['items'][number]
  href: string
  onNavigate: () => void
}) {
  const prefetch = usePrefetchOnHover(String(item.url))
  return (
    <SidebarMenuSubButton asChild isActive={checkIsActive(href, item)}>
      <Link {...prefetch} to={item.url} viewTransition onClick={onNavigate}>
        {item.icon && <item.icon />}
        <span>{item.title}</span>
        {item.badge && <NavBadge>{item.badge}</NavBadge>}
      </Link>
    </SidebarMenuSubButton>
  )
}

function SidebarDropdownLink({
  item,
  href,
}: {
  item: NavCollapsible['items'][number]
  href: string
}) {
  const prefetch = usePrefetchOnHover(String(item.url))
  return (
    <DropdownMenuItem asChild>
      <Link
        {...prefetch}
        to={item.url}
        viewTransition
        className={`${checkIsActive(href, item) ? 'bg-secondary' : ''}`}
      >
        {item.icon && <item.icon />}
        <span className='max-w-52 text-wrap'>{item.title}</span>
        {item.badge && <span className='ms-auto text-xs'>{item.badge}</span>}
      </Link>
    </DropdownMenuItem>
  )
}

function SidebarMenuCollapsible({
  item,
  href,
  pathname,
  onNavigate,
}: {
  item: NavCollapsible
  href: string
  pathname: string
  onNavigate: () => void
}) {
  const active = checkIsActive(href, item, true)
  // Default the group to its active state, but remember a manual toggle for the
  // current pathname. Deriving the value (instead of syncing in an effect)
  // keeps the active item visible without an extra render.
  const [manual, setManual] = useState<{
    pathname: string
    open: boolean
  } | null>(null)
  const open = manual?.pathname === pathname ? manual.open : active

  return (
    <Collapsible
      asChild
      open={open}
      onOpenChange={(next) => setManual({ pathname, open: next })}
      className='group/collapsible'
    >
      <SidebarMenuItem>
        <CollapsibleTrigger asChild>
          <SidebarMenuButton tooltip={item.title}>
            {item.icon && <item.icon />}
            <span>{item.title}</span>
            {item.badge && <NavBadge>{item.badge}</NavBadge>}
            <ChevronRight className='ms-auto transition-transform duration-[var(--motion-medium)] group-data-[state=open]/collapsible:rotate-90 rtl:rotate-180' />
          </SidebarMenuButton>
        </CollapsibleTrigger>
        <CollapsibleContent className='CollapsibleContent'>
          <SidebarMenuSub>
            {item.items.map((subItem) => (
              <SidebarMenuSubItem key={subItem.title}>
                <SidebarSubMenuLink
                  item={subItem}
                  href={href}
                  onNavigate={onNavigate}
                />
              </SidebarMenuSubItem>
            ))}
          </SidebarMenuSub>
        </CollapsibleContent>
      </SidebarMenuItem>
    </Collapsible>
  )
}

function SidebarMenuCollapsedDropdown({
  item,
  href,
}: {
  item: NavCollapsible
  href: string
}) {
  return (
    <SidebarMenuItem>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <SidebarMenuButton
            tooltip={item.title}
            isActive={checkIsActive(href, item)}
          >
            {item.icon && <item.icon />}
            <span>{item.title}</span>
            {item.badge && <NavBadge>{item.badge}</NavBadge>}
            <ChevronRight className='ms-auto transition-transform duration-[var(--motion-medium)] group-data-[state=open]/collapsible:rotate-90' />
          </SidebarMenuButton>
        </DropdownMenuTrigger>
        <DropdownMenuContent side='right' align='start' sideOffset={4}>
          <DropdownMenuLabel>
            {item.title} {item.badge ? `(${item.badge})` : ''}
          </DropdownMenuLabel>
          <DropdownMenuSeparator />
          {item.items.map((sub) => (
            <SidebarDropdownLink
              key={`${sub.title}-${sub.url}`}
              item={sub}
              href={href}
            />
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    </SidebarMenuItem>
  )
}

function checkIsActive(href: string, item: NavItem, mainNav = false) {
  return (
    href === item.url || // /endpint?search=param
    href.split('?')[0] === item.url || // endpoint
    !!item?.items?.filter((i) => i.url === href).length || // if child nav is active
    (mainNav &&
      href.split('/')[1] !== '' &&
      href.split('/')[1] === item?.url?.split('/')[1])
  )
}
