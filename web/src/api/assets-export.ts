import { authFetchBlob } from './auth-fetch'
import { apiUrl } from './base-url'

/**
 * 通用资产导出 (GET /assets/export)：同步、有界、流式下载。
 *
 * 安全契约：客户端**永不**发送 include_secrets —— 该参数只属于
 * system_admin 的显式明文导出路径；控制台默认导出与只读接口相同的
 * 脱敏资产，凭据线索也不会进入 URL（浏览器历史 / 代理日志）。
 */
export type AssetsExportFormat = 'csv' | 'json' | 'xlsx'

export interface AssetsExportParams {
  project_id?: string
  search?: string
  tag?: string
  scan_id?: string
  source?: string
  severity?: string
  include_suppressed?: boolean
  /** 资产类型（逗号连接为后端 type= 参数） */
  type?: string[]
  /** HTTP 状态码（逗号连接） */
  status_code?: number[]
  /** 输出字段白名单（空 = 后端默认全字段） */
  fields?: string[]
  /** 属性列白名单 */
  attr_fields?: string[]
  /** 行数预算；未填走后端默认（10000，硬顶 50000） */
  limit?: number
}

/** Serialize export params + format into query entries. Exported for tests. */
export function assetsExportQueryEntries(
  params: AssetsExportParams,
  format: AssetsExportFormat
): [string, string][] {
  const entries: [string, string][] = []
  const add = (key: string, value: string | number | boolean) => {
    if (value === '' || value === null || value === undefined) return
    entries.push([key, String(value)])
  }
  add('project_id', params.project_id ?? '')
  add('search', params.search ?? '')
  add('tag', params.tag ?? '')
  add('scan_id', params.scan_id ?? '')
  add('source', params.source ?? '')
  add('severity', params.severity ?? '')
  if (params.include_suppressed) add('include_suppressed', '1')
  if (params.type?.length) add('type', params.type.join(','))
  if (params.status_code?.length) {
    add('status_code', params.status_code.join(','))
  }
  if (params.fields?.length) add('fields', params.fields.join(','))
  if (params.attr_fields?.length) {
    add('attr_fields', params.attr_fields.join(','))
  }
  if (params.limit && params.limit > 0) add('limit', params.limit)
  add('format', format)
  return entries
}

/** Build the full download URL consumed by fetchAssetsExport. */
function assetsExportUrl(
  params: AssetsExportParams,
  format: AssetsExportFormat
): string {
  const search = new URLSearchParams(assetsExportQueryEntries(params, format))
  return `${apiUrl('/assets/export')}?${search.toString()}`
}

/** Download the current asset query (Blob) — never sends include_secrets. */
export function fetchAssetsExport(
  params: AssetsExportParams,
  format: AssetsExportFormat
): Promise<Blob> {
  return authFetchBlob(assetsExportUrl(params, format))
}
