import { downloadCsv } from '@/lib/csv'

export const ENDPOINT_TABS = ['endpoints', 'apis', 'candidates'] as const
export type EndpointTab = (typeof ENDPOINT_TABS)[number]

/** 端点页 URL search（与路由 zod schema 保持一致） */
export type EndpointsSearch = {
  tab: EndpointTab
  project_id: string
  q: string
  method: string
  source: string
  status: string
  /** '' | 'true' | 'false' */
  auth: string
  page: number
  pageSize: number
}

/** 端点方法 → Badge 语义色 */
export function methodTone(
  method: string
): 'success' | 'warning' | 'info' | 'neutral' {
  switch (method.toUpperCase()) {
    case 'GET':
      return 'success'
    case 'POST':
      return 'warning'
    case 'PUT':
    case 'PATCH':
      return 'info'
    default:
      return 'neutral'
  }
}

export const METHOD_OPTIONS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'] as const

export const SOURCE_OPTIONS: Array<{
  value: Api.Endpoint.EndpointSource
  label: string
}> = [
  { value: 'openapi', label: 'OpenAPI' },
  { value: 'graphql', label: 'GraphQL' },
  { value: 'katana', label: 'Katana 爬取' },
  { value: 'js', label: 'JS 提取' },
  { value: 'form', label: '表单' },
  { value: 'response', label: '响应' },
  { value: 'manual', label: '手动' },
]

export const CONFIDENCE_META: Record<
  string,
  { label: string; tone: 'success' | 'warning' | 'neutral' }
> = {
  authoritative: { label: '权威', tone: 'success' },
  candidate: { label: '候选', tone: 'warning' },
  weak: { label: '弱', tone: 'neutral' },
}

/** 参数预览：`in:name[:type]`，最多 N 个 */
export function paramPreview(
  params: Array<{ name: string; in?: string; type?: string }> | undefined,
  max = 3
): string[] {
  return (params ?? [])
    .slice(0, max)
    .map(
      (param) =>
        `${param.in ?? 'query'}:${param.name}${param.type ? `:${param.type}` : ''}`
    )
}

/** 生成可复现的 cURL 命令（candidate 的 URL 可能是相对路径） */
export function buildEndpointCurl(
  endpoint: Pick<
    Api.Endpoint.Endpoint | Api.AI.EndpointCandidate,
    'method' | 'url' | 'params' | 'auth_required'
  >
): string {
  const params = endpoint.params ?? []
  const query = params.filter((param) => param.in === 'query')
  const body = params.filter((param) => param.in === 'body')
  let url = endpoint.url
  if (query.length) {
    url += `${url.includes('?') ? '&' : '?'}${query
      .map((param) => `${param.name}=`)
      .join('&')}`
  }
  let curl = `curl -X ${endpoint.method.toUpperCase()} '${url}'`
  if (endpoint.auth_required) {
    curl += ` \\\n  -H 'Authorization: Bearer <token>'`
  }
  if (
    body.length &&
    ['POST', 'PUT', 'PATCH'].includes(endpoint.method.toUpperCase())
  ) {
    curl += ` \\\n  -H 'Content-Type: application/json' \\\n  -d '{ ${body
      .map((param) => `"${param.name}": null`)
      .join(', ')} }'`
  }
  return curl
}

export function exportEndpointsCsv(
  endpoints: Api.Endpoint.Endpoint[],
  filename = 'xlens-endpoints'
) {
  downloadCsv(`${filename}-${Date.now()}.csv`, [
    [
      'method',
      'url',
      'source',
      'confidence',
      'status_code',
      'auth_required',
      'content_type',
      'from',
      'first_seen',
      'last_seen',
    ],
    ...endpoints.map((endpoint) => [
      endpoint.method,
      endpoint.url,
      endpoint.source,
      endpoint.confidence,
      endpoint.status_code ?? '',
      endpoint.auth_required ?? '',
      endpoint.content_type ?? '',
      endpoint.from ?? '',
      endpoint.first_seen,
      endpoint.last_seen,
    ]),
  ])
}
