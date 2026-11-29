import {
  BadgeCheck,
  Boxes,
  Braces,
  Cable,
  Cloud,
  Cpu,
  FileJson,
  GitFork,
  Globe,
  KeyRound,
  Link2,
  Network,
  Router,
  Server,
  Shield,
  ShieldAlert,
  type LucideIcon,
} from 'lucide-react'
import { downloadCsv } from '@/lib/csv'

/** 维度筛选字段：attr → `attr_<key>`，status → `status_code`，auth → `auth_required` */
export type AssetFilterField = {
  key: string
  label: string
  placeholder?: string
  kind?: 'attr' | 'status' | 'auth'
}

export type AssetPreset =
  | 'site'
  | 'subdomain'
  | 'endpoint'
  | 'vulnerability'
  | 'generic'

export type AssetDimension = {
  key: string
  label: string
  icon: LucideIcon
  /** 合并到该维度的后端资产类型 */
  types: Api.Asset.AssetType[]
  /** 表格列预设 */
  preset: AssetPreset
  searchPlaceholder?: string
  /** 是否展示严重度多选（仅漏洞） */
  severity?: boolean
  /** 固定来源（例如 WIH 只取 js_domain） */
  source?: string
  filters?: AssetFilterField[]
  /** 低频维度收进「更多」下拉 */
  minor?: boolean
}

const SITE_FILTERS: AssetFilterField[] = [
  { key: 'title', label: '标题', placeholder: '站点标题' },
  { key: 'server', label: 'Server', placeholder: 'nginx / Apache' },
  { key: 'technologies', label: '指纹', placeholder: '技术 / 指纹' },
  { key: 'status_code', label: '状态码', kind: 'status' },
  { key: 'auth_required', label: '认证', kind: 'auth' },
]

export const ASSET_DIMENSIONS: AssetDimension[] = [
  {
    key: 'site',
    label: '站点',
    icon: Globe,
    types: ['webapp'],
    preset: 'site',
    searchPlaceholder: '站点 origin',
    filters: SITE_FILTERS,
  },
  {
    key: 'subdomain',
    label: '子域名',
    icon: GitFork,
    types: ['subdomain', 'domain'],
    preset: 'subdomain',
    searchPlaceholder: '域名',
    filters: [
      { key: 'ip', label: 'IP', placeholder: '解析 IP' },
      { key: 'cname', label: 'CNAME', placeholder: 'CNAME' },
      {
        key: 'record_type',
        label: '记录类型',
        placeholder: 'A / AAAA / CNAME',
      },
    ],
  },
  {
    key: 'ip',
    label: 'IP',
    icon: Network,
    types: ['ip'],
    preset: 'generic',
    searchPlaceholder: 'IP 地址',
    filters: [{ key: 'os', label: '操作系统', placeholder: 'OS' }],
  },
  {
    key: 'port',
    label: '端口',
    icon: Cable,
    types: ['port'],
    preset: 'generic',
    filters: [{ key: 'host', label: '主机', placeholder: 'Host / IP' }],
  },
  {
    key: 'service',
    label: '服务',
    icon: Server,
    types: ['service'],
    preset: 'generic',
    filters: [
      { key: 'name', label: '服务名', placeholder: '服务名称' },
      { key: 'technologies', label: '指纹', placeholder: '服务指纹' },
    ],
  },
  {
    key: 'url',
    label: 'URL',
    icon: Link2,
    types: ['url'],
    preset: 'site',
    searchPlaceholder: 'URL',
    filters: SITE_FILTERS,
  },
  {
    key: 'endpoint',
    label: '端点 / API',
    icon: Braces,
    types: ['endpoint'],
    preset: 'endpoint',
    searchPlaceholder: '路径 / 参数',
    filters: [
      { key: 'method', label: 'Method', placeholder: 'GET / POST' },
      { key: 'path', label: 'Path', placeholder: '请求路径' },
      { key: 'param', label: '参数', placeholder: '参数名' },
      { key: 'status_code', label: '状态码', kind: 'status' },
      { key: 'auth_required', label: '认证', kind: 'auth' },
    ],
  },
  {
    key: 'vulnerability',
    label: '漏洞风险',
    icon: ShieldAlert,
    types: ['vulnerability'],
    preset: 'vulnerability',
    severity: true,
    searchPlaceholder: '漏洞名称',
    filters: [
      { key: 'template_id', label: '模板', placeholder: 'Template ID' },
      { key: 'cve', label: 'CVE', placeholder: 'CVE 编号' },
      { key: 'matched_url', label: 'URL', placeholder: '触发 URL' },
    ],
  },
  {
    key: 'cidr',
    label: 'C 段',
    icon: Boxes,
    types: ['cidr'],
    preset: 'generic',
    minor: true,
  },
  {
    key: 'certificate',
    label: 'SSL 证书',
    icon: BadgeCheck,
    types: ['certificate'],
    preset: 'generic',
    minor: true,
    filters: [
      { key: 'issuer', label: 'Issuer', placeholder: '签发者' },
      { key: 'subject', label: 'Subject', placeholder: '主体' },
      { key: 'san', label: 'SAN', placeholder: 'SAN 域名' },
      { key: 'sha1', label: 'SHA1', placeholder: '证书 SHA1' },
    ],
  },
  {
    key: 'technology',
    label: '指纹',
    icon: Cpu,
    types: ['technology'],
    preset: 'generic',
    minor: true,
    searchPlaceholder: '技术 / 指纹名称',
    filters: [{ key: 'name', label: '名称', placeholder: '指纹名称' }],
  },
  {
    key: 'wih',
    label: 'WIH',
    icon: FileJson,
    types: ['subdomain', 'domain'],
    preset: 'subdomain',
    source: 'js_domain',
    minor: true,
    searchPlaceholder: 'WIH 记录内容',
    filters: [
      { key: 'record_type', label: '记录类型', placeholder: 'domain' },
      { key: 'from', label: '来源', placeholder: '来源 JS / 站点' },
    ],
  },
  {
    key: 'secret',
    label: '敏感信息',
    icon: KeyRound,
    types: ['secret'],
    preset: 'generic',
    minor: true,
    filters: [
      { key: 'kind', label: '类型', placeholder: 'Secret kind' },
      { key: 'from', label: '来源', placeholder: '来源 URL / 文件' },
    ],
  },
  {
    key: 'asn',
    label: 'ASN',
    icon: Router,
    types: ['asn'],
    preset: 'generic',
    minor: true,
    filters: [{ key: 'name', label: '名称', placeholder: 'ASN 名称' }],
  },
  {
    key: 'cdn',
    label: 'CDN',
    icon: Cloud,
    types: ['cdn'],
    preset: 'generic',
    minor: true,
    filters: [{ key: 'name', label: '名称', placeholder: 'CDN 名称' }],
  },
  {
    key: 'waf',
    label: 'WAF',
    icon: Shield,
    types: ['waf'],
    preset: 'generic',
    minor: true,
    filters: [{ key: 'name', label: '名称', placeholder: 'WAF 名称' }],
  },
]

export const ASSET_DIMENSION_KEYS = ASSET_DIMENSIONS.map(
  (dimension) => dimension.key
) as [string, ...string[]]

export const PRIMARY_DIMENSIONS = ASSET_DIMENSIONS.filter(
  (dimension) => !dimension.minor
)
export const MINOR_DIMENSIONS = ASSET_DIMENSIONS.filter(
  (dimension) => dimension.minor
)

export function dimensionByKey(key?: string | null): AssetDimension {
  return (
    ASSET_DIMENSIONS.find((dimension) => dimension.key === key) ??
    ASSET_DIMENSIONS[0]!
  )
}

/**
 * 维度计数 = 合并到该维度的所有后端类型计数之和。
 * 固定来源维度使用 `dimension:<key>` 的独立计数，避免与类型计数不一致。
 */
export function dimensionCount(
  counts: Record<string, number> | undefined,
  dimension: AssetDimension
): number {
  if (!counts) return 0
  if (dimension.source) return counts[`dimension:${dimension.key}`] ?? 0
  return dimension.types.reduce((sum, type) => sum + (counts[type] ?? 0), 0)
}

export const SEVERITY_OPTIONS = [
  { label: '严重', value: 'critical' },
  { label: '高危', value: 'high' },
  { label: '中危', value: 'medium' },
  { label: '低危', value: 'low' },
  { label: '信息', value: 'info' },
]

export const SINCE_OPTIONS = [
  { label: '不限时间', value: '' },
  { label: '近 24 小时新增', value: '24h' },
  { label: '近 7 天新增', value: '7d' },
  { label: '近 30 天新增', value: '30d' },
]

export const AUTH_OPTIONS = [
  { label: '全部', value: '' },
  { label: '需要认证', value: 'true' },
  { label: '无需认证', value: 'false' },
]

export type AssetFilterValues = Record<string, string>

/** 资产中心 URL search（与路由 zod schema 保持一致） */
export type AssetsSearch = {
  tab: string
  project_id: string
  q: string
  severity: string
  since: string
  include_suppressed: boolean
  page: number
  pageSize: number
  /** JSON 编码的维度筛选条件 */
  f: string
}

export type BuildAssetQueryOptions = {
  dimension: AssetDimension
  projectId?: string
  search?: string
  /** csv: critical,high */
  severity?: string
  since?: string
  includeSuppressed?: boolean
  filters?: AssetFilterValues
  limit: number
  offset: number
}

/**
 * 维度 + URL 状态 → 后端查询参数。
 *
 * `type` 用逗号合并；维度筛选字段按 `attr_<key>` 映射，
 * 状态码/认证走专用参数；`severity` 仅漏洞维度生效。
 */
export function buildAssetQuery({
  dimension,
  projectId,
  search,
  severity,
  since,
  includeSuppressed,
  filters = {},
  limit,
  offset,
}: BuildAssetQueryOptions): Api.Asset.AssetQuery {
  const query: Api.Asset.AssetQuery = {
    project_id: projectId || undefined,
    type: dimension.types.join(','),
    search: search?.trim() || undefined,
    limit,
    offset,
  }

  if (dimension.source) query.source = dimension.source
  if (dimension.severity && severity) query.severity = severity
  if (since) query.since = since
  if (dimension.key === 'vulnerability' && includeSuppressed)
    query.include_suppressed = '1'

  for (const field of dimension.filters ?? []) {
    const value = filters[field.key]?.trim()
    if (!value) continue
    if (field.kind === 'status') query.status_code = value
    else if (field.kind === 'auth')
      query.auth_required = value === 'true' ? 'true' : 'false'
    else query[`attr_${field.key}`] = value
  }

  return query
}

/**
 * 维度 + 筛选 → 扫描的资产选择查询（风险巡航使用）。
 *
 * 与列表查询不同，`asset_query` 用 `types` 数组和强类型字段，
 * 状态码/认证需要转换类型。
 */
export function buildAssetSelectionQuery(options: {
  dimension: AssetDimension
  search?: string
  severity?: string
  since?: string
  filters?: AssetFilterValues
}): Api.Scan.AssetSelectionQuery {
  const { dimension, search, severity, since, filters = {} } = options
  const attrs: Record<string, string> = {}
  let statusCodes: number[] | undefined
  let authRequired: boolean | undefined

  for (const field of dimension.filters ?? []) {
    const value = filters[field.key]?.trim()
    if (!value) continue
    if (field.kind === 'status') {
      statusCodes = value
        .split(',')
        .map((item) => Number(item.trim()))
        .filter((item) => Number.isFinite(item))
    } else if (field.kind === 'auth') {
      authRequired = value === 'true'
    } else {
      attrs[field.key] = value
    }
  }

  return {
    types: dimension.types,
    search: search?.trim() || undefined,
    source: dimension.source,
    severity: dimension.severity ? severity || undefined : undefined,
    attrs: Object.keys(attrs).length ? attrs : undefined,
    status_codes: statusCodes,
    auth_required: authRequired,
    since: since || undefined,
  }
}

/** 资产类型 → 画像查询 kind（详情/画像切片使用） */
export function profileKindForAssetType(
  type: Api.Asset.AssetType
): Api.Meta.ProfileKind {
  switch (type) {
    case 'ip':
    case 'asn':
      return 'ip'
    case 'cidr':
      return 'cidr'
    case 'url':
    case 'webapp':
      return 'webapp'
    case 'service':
    case 'port':
      return 'service'
    default:
      return 'domain'
  }
}

/** 可发起扫描的资产类型（风险巡航） */
const SCANNABLE_TYPES = new Set<Api.Asset.AssetType>([
  'url',
  'webapp',
  'domain',
  'subdomain',
  'ip',
  'endpoint',
  'port',
  'service',
  'vulnerability',
])

export function dimensionIsScannable(dimension: AssetDimension): boolean {
  return (
    dimension.types.length > 0 &&
    dimension.types.every((type) => SCANNABLE_TYPES.has(type))
  )
}

/** 导出当前维度资产为 CSV（含公式中和） */
export function exportAssetsCsv(
  assets: Api.Asset.Asset[],
  dimension: AssetDimension
) {
  const rows = assets.map((asset) => [
    asset.type,
    asset.value,
    asset.source ?? '',
    JSON.stringify(asset.attrs ?? {}),
    asset.tags?.join(' ') ?? '',
    asset.first_seen,
    asset.last_seen,
  ])
  downloadCsv(`xlens-assets-${dimension.key}-${Date.now()}.csv`, [
    ['type', 'value', 'source', 'attrs', 'tags', 'first_seen', 'last_seen'],
    ...rows,
  ])
}
