import { type LinkProps } from '@tanstack/react-router'

export { formatDateTime, formatFromNow } from '@/lib/format'
export { csvCell, downloadCsv } from '@/lib/csv'

/** 未分组筛选的特殊值（对应 group 为空的项目） */
export const UNGROUPED_VALUE = '__ungrouped__'
export const ALL_GROUPS_VALUE = '__all_groups__'
export const PLATFORM_DEFAULT_PROXY_VALUE = '__platform_default__'

export function proxyOptionValue(proxyId?: string): string {
  return proxyId || PLATFORM_DEFAULT_PROXY_VALUE
}

export function proxyBackendValue(optionValue: string): string {
  return optionValue === PLATFORM_DEFAULT_PROXY_VALUE ? '' : optionValue
}

/**
 * 项目范围的文本解析：自由输入（每行一条 / 逗号分隔）拆成后端的
 * domain 与 CIDR 两个桶。CIDR 或裸 IPv4 归 CIDR，其余按域名处理
 * 裸 IPv4/IPv6 分别规范为 /32、/128，满足后端 CIDR 契约
 * （域名合法性由后端校验）。
 */
export function splitScopeText(text: string): {
  scope_domains: string[]
  scope_cidrs: string[]
} {
  const domains: string[] = []
  const cidrs: string[] = []
  for (const raw of text.split(/[\n,]/)) {
    const s = raw.trim()
    if (!s) continue
    if (s.includes('/')) {
      cidrs.push(s)
    } else if (/^(\d{1,3}\.){3}\d{1,3}$/.test(s)) {
      cidrs.push(`${s}/32`)
    } else if (s.includes(':') && /^[\da-fA-F:]+$/.test(s)) {
      cidrs.push(`${s}/128`)
    } else {
      domains.push(s)
    }
  }
  return { scope_domains: domains, scope_cidrs: cidrs }
}

/** 项目的全部范围条目（域名 + CIDR 合并，保持各自顺序） */
export function projectScopeList(
  project: Pick<Api.Project.Project, 'scope_domains' | 'scope_cidrs'>
): string[] {
  return [...(project.scope_domains ?? []), ...(project.scope_cidrs ?? [])]
}

/**
 * 跨模块页面的目标路由（/scans/new、/assets、/schedules、/scans/:id）尚未
 * 注册到 routeTree，先以字符串形式导航。与 layout 导航切片的 NavUrl 同一
 * 手法：并入 LinkProps['to'] 让类型检查通过，接线后由主代理统一收紧。
 * 不要扩大该类型的使用范围。
 */
export type StringRoute = LinkProps['to'] | (string & {})

/** 把字面量路由字符串标记为待接线的 StringRoute */
export function toStringRoute(path: string): StringRoute {
  return path as StringRoute
}
