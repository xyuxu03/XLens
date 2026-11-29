import {
  Bell,
  BookOpen,
  Bot,
  Braces,
  CalendarClock,
  Cloud,
  Database,
  FileCheck2,
  FolderKanban,
  Gauge,
  KeyRound,
  LayoutDashboard,
  Radar,
  ScanSearch,
  ScrollText,
  Server,
  Settings,
  UserCog,
} from 'lucide-react'
import { type NavGroup, type NavItem } from '../types'

/**
 * XLens 导航信息架构。
 *
 * 新页面路由暂未在 routeTree 中注册，URL 以字符串配置，由主代理统一接线。
 */
export const navigationGroups: NavGroup[] = [
  {
    title: '平台',
    items: [
      {
        title: '总览',
        url: '/dashboard',
        icon: LayoutDashboard,
      },
      {
        title: '项目管理',
        url: '/projects',
        icon: FolderKanban,
      },
      {
        title: '扫描任务',
        url: '/scans',
        icon: ScanSearch,
      },
      {
        title: '计划与监控',
        url: '/schedules',
        icon: CalendarClock,
      },
      {
        title: '资产中心',
        url: '/assets',
        icon: Database,
      },
      {
        title: '端点 / API',
        url: '/endpoints',
        icon: Braces,
      },
    ],
  },
  {
    title: '智能与情报',
    items: [
      {
        title: 'AI 工作台',
        url: '/ai',
        icon: Bot,
      },
      {
        title: '情报监控',
        url: '/intel',
        icon: Radar,
      },
      {
        title: 'ICP 备案',
        url: '/icp',
        icon: FileCheck2,
      },
      {
        title: '规则库',
        url: '/rules',
        icon: BookOpen,
      },
    ],
  },
  {
    title: '系统',
    items: [
      {
        title: '系统设置',
        icon: Settings,
        roles: ['admin', 'system_admin'],
        items: [
          {
            title: '通用设置',
            url: '/settings',
          },
          {
            title: '运行与安全',
            url: '/settings/runtime',
            icon: Gauge,
            roles: ['system_admin'],
          },
          {
            title: '代理池',
            url: '/settings/proxy',
            icon: Server,
            roles: ['system_admin'],
          },
          {
            title: 'CDN 规则',
            url: '/settings/cdn',
            icon: Cloud,
            roles: ['system_admin'],
          },
          {
            title: '数据富化',
            url: '/settings/enrich',
            icon: Database,
            roles: ['system_admin'],
          },
          {
            title: '通知设置',
            url: '/settings/notifications',
            icon: Bell,
          },
          {
            title: 'MCP 中心',
            url: '/settings/mcp',
            icon: KeyRound,
            roles: ['system_admin'],
          },
          {
            title: '用户与角色',
            url: '/settings/users',
            icon: UserCog,
            roles: ['system_admin'],
          },
          {
            title: '审计日志',
            url: '/settings/audit',
            icon: ScrollText,
            roles: ['system_admin'],
          },
        ],
      },
    ],
  },
]

function isVisible(
  item: { roles?: string[] },
  role: string | null | undefined
): boolean {
  if (!item.roles?.length) return true
  return !!role && item.roles.includes(role)
}

/** 按角色过滤导航项；可折叠父项的所有子项均不可见时会整体隐藏 */
export function filterNavItemsByRole(
  items: NavItem[],
  role: string | null | undefined
): NavItem[] {
  const visible: NavItem[] = []
  for (const item of items) {
    if (!isVisible(item, role)) continue
    if (item.items) {
      const children = item.items.filter((sub) => isVisible(sub, role))
      if (!children.length) continue
      visible.push({ ...item, items: children })
    } else {
      visible.push(item)
    }
  }
  return visible
}

/** 面包屑信息 */
export type NavTrail = {
  groupTitle: string
  /** 从父到子 */
  titles: string[]
}

function pathScore(path: string, url: string): number {
  const target = url.split('?')[0] ?? url
  if (path === target) return 2
  if (target !== '/' && path.startsWith(`${target}/`)) return 1
  return 0
}

/** 根据当前路径解析导航面包屑（精确匹配优先于前缀匹配） */
export function matchNavTrail(pathname: string): NavTrail | undefined {
  const path = (pathname.split('?')[0] ?? '').replace(/\/+$/, '')
  let best: { score: number; trail: NavTrail } | undefined
  for (const group of navigationGroups) {
    for (const item of group.items) {
      if (item.items) {
        for (const sub of item.items) {
          if (!sub.url) continue
          const score = pathScore(path, String(sub.url))
          if (!score) continue
          if (!best || score > best.score) {
            best = {
              score,
              trail: {
                groupTitle: group.title,
                titles: [item.title, sub.title],
              },
            }
          }
        }
      } else if (item.url) {
        const score = pathScore(path, String(item.url))
        if (!score) continue
        if (!best || score > best.score) {
          best = {
            score,
            trail: { groupTitle: group.title, titles: [item.title] },
          }
        }
      }
    }
  }
  return best?.trail
}
