import { type LinkProps } from '@tanstack/react-router'

type BaseNavItem = {
  title: string
  badge?: string
  icon?: React.ElementType
  /**
   * 限定可见的角色列表（如 ['admin', 'system_admin']）。
   * 缺省表示对所有已登录角色可见。
   */
  roles?: string[]
}

// 新页面路由可能尚未注册到 routeTree，先用字符串配置（由 navigation
// 配置统一收敛，主代理完成路由接线后可收紧为 LinkProps['to']）。
type NavUrl = LinkProps['to'] | (string & {})

/** 应用首页（导航「总览」）的目标路由 */
export const HOME_URL: NavUrl = '/dashboard'

type NavLink = BaseNavItem & {
  url: NavUrl
  items?: never
}

type NavCollapsible = BaseNavItem & {
  items: (BaseNavItem & { url: NavUrl })[]
  url?: never
}

type NavItem = NavCollapsible | NavLink

type NavGroup = {
  title: string
  items: NavItem[]
}

export type { NavGroup, NavItem, NavCollapsible, NavLink, NavUrl }
