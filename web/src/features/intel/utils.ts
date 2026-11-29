export const INTEL_TABS = ['github', 'cve', 'monitor'] as const
export type IntelTab = (typeof INTEL_TABS)[number]

export type IntelSearch = {
  tab: IntelTab
}

export const MONITOR_KIND_LABELS: Record<Api.Intel.MonitorKind, string> = {
  github: 'GitHub 泄露',
  cve: 'CVE 漏洞',
}

export const CRON_PRESETS = [
  { value: '0 3 * * *', label: '每天 03:00' },
  { value: '0 */6 * * *', label: '每 6 小时' },
  { value: '0 */12 * * *', label: '每 12 小时' },
  { value: '0 3 * * 1', label: '每周一 03:00' },
]

/** 监控的展示名：优先名称，其次查询内容，最后回退序号 */
export function monitorLabel(monitor: Api.Intel.Monitor): string {
  return monitor.name?.trim() || monitor.query || `监控 #${monitor.seq}`
}
