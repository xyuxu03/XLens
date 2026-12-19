import { Link, useRouterState } from '@tanstack/react-router'
import {
  BellIcon,
  CloudIcon,
  DatabaseIcon,
  GaugeIcon,
  KeyRoundIcon,
  ScrollTextIcon,
  ServerIcon,
  UsersIcon,
} from 'lucide-react'
import { cn } from '@/lib/utils'

type SettingsNavProps = {
  canManageSystem: boolean
}

const items = [
  {
    title: '运行与安全',
    to: '/settings/runtime',
    icon: GaugeIcon,
    system: true,
  },
  {
    title: '代理池',
    to: '/settings/proxy',
    icon: ServerIcon,
    system: true,
  },
  {
    title: 'CDN 规则',
    to: '/settings/cdn',
    icon: CloudIcon,
    system: true,
  },
  {
    title: '数据富化',
    to: '/settings/enrich',
    icon: DatabaseIcon,
    system: true,
  },
  {
    title: '通知渠道',
    to: '/settings/notifications',
    icon: BellIcon,
    system: false,
  },
  {
    title: 'MCP 中心',
    to: '/settings/mcp',
    icon: KeyRoundIcon,
    system: true,
  },
  {
    title: '用户与角色',
    to: '/settings/users',
    icon: UsersIcon,
    system: true,
  },
  {
    title: '审计日志',
    to: '/settings/audit',
    icon: ScrollTextIcon,
    system: true,
  },
] as const

/** 设置子导航：按角色过滤，移动端横向滚动 */
export function SettingsNav({ canManageSystem }: SettingsNavProps) {
  const pathname = useRouterState({
    select: (state) => state.location.pathname,
  })
  const visible = items.filter((item) => !item.system || canManageSystem)

  return (
    <nav
      aria-label='系统设置导航'
      className='flex gap-1 overflow-x-auto pb-1 lg:flex-col lg:overflow-visible lg:pb-0'
    >
      {visible.map((item) => {
        const Icon = item.icon
        const active =
          pathname === item.to || pathname.startsWith(`${item.to}/`)
        return (
          <Link
            key={item.to}
            to={item.to}
            viewTransition
            className={cn(
              'flex h-9 shrink-0 items-center gap-2 rounded-md px-3 text-sm transition-colors',
              active
                ? 'bg-muted font-medium text-foreground'
                : 'text-muted-foreground hover:bg-accent hover:text-accent-foreground'
            )}
            aria-current={active ? 'page' : undefined}
          >
            <Icon aria-hidden='true' className='size-4 shrink-0' />
            <span className='whitespace-nowrap'>{item.title}</span>
          </Link>
        )
      })}
    </nav>
  )
}
