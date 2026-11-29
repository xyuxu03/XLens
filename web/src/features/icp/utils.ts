export const ICP_TABS = ['lookup', 'tasks'] as const
export type IcpTab = (typeof ICP_TABS)[number]

export type IcpSearch = {
  tab: IcpTab
  project_id: string
  status: string
  q: string
  page: number
  pageSize: number
}

export const ICP_QUERY_TYPES: Api.Enrich.ICPQueryType[] = [
  'web',
  'app',
  'mapp',
  'kapp',
]

export const ICP_QUERY_TYPE_LABELS: Record<Api.Enrich.ICPQueryType, string> = {
  web: '网站',
  app: 'APP',
  mapp: '小程序',
  kapp: '快应用',
}

export const ICP_STATUS_LABELS: Record<Api.Enrich.TaskStatus, string> = {
  pending: '等待中',
  running: '运行中',
  completed: '已完成',
  failed: '失败',
  stopped: '已停止',
}

const RECENT_KEY = 'xlens:icp-recent'

export function loadRecentQueries(): string[] {
  try {
    const parsed: unknown = JSON.parse(localStorage.getItem(RECENT_KEY) || '[]')
    return Array.isArray(parsed)
      ? parsed.filter((item): item is string => typeof item === 'string')
      : []
  } catch {
    return []
  }
}

/** 记录一次查询并返回新的最近查询（最多 8 条，去重） */
export function rememberRecentQuery(query: string): string[] {
  const next = [
    query,
    ...loadRecentQueries().filter((item) => item !== query),
  ].slice(0, 8)
  localStorage.setItem(RECENT_KEY, JSON.stringify(next))
  return next
}

export function clearRecentQueries(): void {
  localStorage.removeItem(RECENT_KEY)
}

/** 触发浏览器下载一个 Blob */
export function downloadBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  anchor.click()
  URL.revokeObjectURL(url)
}

/** 备案记录 → CSV 行（单元格由 csvCell 统一中和） */
export function icpRecordCsvRows(records: Api.Enrich.ICPRecord[]): unknown[][] {
  return [
    [
      'domain',
      'service_name',
      'unit_name',
      'nature_name',
      'service_licence',
      'main_licence',
      'update_record_time',
    ],
    ...records.map((record) => [
      record.domain ?? '',
      record.service_name || record.app_name || '',
      record.unit_name ?? '',
      record.nature_name ?? '',
      record.service_licence ?? '',
      record.main_licence ?? '',
      record.update_record_time ?? '',
    ]),
  ]
}
