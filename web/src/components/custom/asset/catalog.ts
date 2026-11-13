/**
 * Asset dimension registry shared by global, project and scan asset views.
 * Filters map directly to GET /assets attr_<field> parameters unless a kind is specified.
 */
export interface AssetFilterField {
  key: string;
  label: string;
  placeholder?: string;
  kind?: 'attr' | 'status' | 'auth';
}

export interface AssetDimension {
  key: string;
  label: string;
  icon: string;
  /** backend asset types merged into this dimension */
  types: Api.Asset.AssetType[];
  /** column preset used by the table renderer */
  preset: 'site' | 'subdomain' | 'endpoint' | 'vulnerability' | 'generic';
  searchPlaceholder?: string;
  /** show the severity multi-select (vulnerability only) */
  severity?: boolean;
  /** fixed source for specialized views such as WIH */
  source?: string;
  filters?: AssetFilterField[];
  /** low-frequency dimension: folded into the "更多" dropdown instead of a tab */
  minor?: boolean;
}

const SITE_FILTERS: AssetFilterField[] = [
  { key: 'title', label: '标题', placeholder: '站点标题' },
  { key: 'server', label: 'Server', placeholder: 'nginx / Apache' },
  { key: 'technologies', label: '指纹', placeholder: '技术 / 指纹' },
  { key: 'status_code', label: '状态码', kind: 'status' },
  { key: 'auth_required', label: '认证', kind: 'auth' }
];

export const ASSET_DIMENSIONS: AssetDimension[] = [
  {
    key: 'site',
    label: '站点',
    icon: 'mdi:web',
    types: ['webapp'],
    preset: 'site',
    searchPlaceholder: '站点 origin',
    filters: SITE_FILTERS
  },
  {
    key: 'subdomain',
    label: '子域名',
    icon: 'mdi:sitemap-outline',
    types: ['subdomain', 'domain'],
    preset: 'subdomain',
    searchPlaceholder: '域名',
    filters: [
      { key: 'ip', label: 'IP', placeholder: '解析 IP' },
      { key: 'cname', label: 'CNAME', placeholder: 'CNAME' },
      { key: 'record_type', label: '记录类型', placeholder: 'A / AAAA / CNAME' }
    ]
  },
  {
    key: 'ip',
    label: 'IP',
    icon: 'mdi:ip-outline',
    types: ['ip'],
    preset: 'generic',
    searchPlaceholder: 'IP 地址',
    filters: [{ key: 'os', label: '操作系统', placeholder: 'OS' }]
  },
  { key: 'cidr', label: 'C 段', icon: 'mdi:ip-network', types: ['cidr'], preset: 'generic', minor: true },
  {
    key: 'port',
    label: '端口',
    icon: 'mdi:ethernet-cable',
    types: ['port'],
    preset: 'generic',
    filters: [{ key: 'host', label: '主机', placeholder: 'Host / IP' }]
  },
  {
    key: 'service',
    label: '服务',
    icon: 'mdi:server-network-outline',
    types: ['service'],
    preset: 'generic',
    filters: [
      { key: 'name', label: '服务名', placeholder: '服务名称' },
      { key: 'technologies', label: '指纹', placeholder: '服务指纹' }
    ]
  },
  {
    key: 'url',
    label: 'URL',
    icon: 'mdi:link-variant',
    types: ['url'],
    preset: 'site',
    searchPlaceholder: 'URL',
    filters: SITE_FILTERS
  },
  {
    key: 'certificate',
    label: 'SSL 证书',
    icon: 'mdi:certificate-outline',
    types: ['certificate'],
    preset: 'generic',
    minor: true,
    filters: [
      { key: 'issuer', label: 'Issuer', placeholder: '签发者' },
      { key: 'subject', label: 'Subject', placeholder: '主体' },
      { key: 'san', label: 'SAN', placeholder: 'SAN 域名' },
      { key: 'sha1', label: 'SHA1', placeholder: '证书 SHA1' }
    ]
  },
  {
    key: 'technology',
    label: '指纹',
    icon: 'mdi:chip',
    types: ['technology'],
    preset: 'generic',
    minor: true,
    searchPlaceholder: '技术 / 指纹名称',
    filters: [{ key: 'name', label: '名称', placeholder: '指纹名称' }]
  },
  {
    key: 'wih',
    label: 'WIH',
    icon: 'mdi:code-json',
    types: ['subdomain', 'domain'],
    preset: 'subdomain',
    source: 'js_domain',
    minor: true,
    searchPlaceholder: 'WIH 记录内容',
    filters: [
      { key: 'record_type', label: '记录类型', placeholder: 'domain' },
      { key: 'from', label: '来源', placeholder: '来源 JS / 站点' }
    ]
  },
  {
    key: 'endpoint',
    label: '端点 / API',
    icon: 'mdi:api',
    types: ['endpoint'],
    preset: 'endpoint',
    searchPlaceholder: '路径 / 参数',
    filters: [
      { key: 'method', label: 'Method', placeholder: 'GET / POST' },
      { key: 'path', label: 'Path', placeholder: '请求路径' },
      { key: 'param', label: '参数', placeholder: '参数名' },
      { key: 'status_code', label: '状态码', kind: 'status' },
      { key: 'auth_required', label: '认证', kind: 'auth' }
    ]
  },
  {
    key: 'vulnerability',
    label: '漏洞风险',
    icon: 'mdi:shield-alert-outline',
    types: ['vulnerability'],
    preset: 'vulnerability',
    severity: true,
    searchPlaceholder: '漏洞名称',
    filters: [
      { key: 'template_id', label: '模板', placeholder: 'Template ID' },
      { key: 'cve', label: 'CVE', placeholder: 'CVE 编号' },
      { key: 'matched_url', label: 'URL', placeholder: '触发 URL' }
    ]
  },
  {
    key: 'secret',
    label: '敏感信息',
    icon: 'mdi:key-outline',
    types: ['secret'],
    preset: 'generic',
    minor: true,
    filters: [
      { key: 'kind', label: '类型', placeholder: 'Secret kind' },
      { key: 'from', label: '来源', placeholder: '来源 URL / 文件' }
    ]
  },
  {
    key: 'asn',
    label: 'ASN',
    icon: 'mdi:router-network',
    types: ['asn'],
    preset: 'generic',
    minor: true,
    filters: [{ key: 'name', label: '名称', placeholder: 'ASN 名称' }]
  },
  {
    key: 'cdn',
    label: 'CDN',
    icon: 'mdi:cloud-outline',
    types: ['cdn'],
    preset: 'generic',
    minor: true,
    filters: [{ key: 'name', label: '名称', placeholder: 'CDN 名称' }]
  },
  {
    key: 'waf',
    label: 'WAF',
    icon: 'mdi:shield-outline',
    types: ['waf'],
    preset: 'generic',
    minor: true,
    filters: [{ key: 'name', label: '名称', placeholder: 'WAF 名称' }]
  }
];

export function dimensionByKey(key: string): AssetDimension {
  return ASSET_DIMENSIONS.find(d => d.key === key) ?? ASSET_DIMENSIONS[0]!;
}

const SCANNABLE_TYPES = new Set<Api.Asset.AssetType>([
  'url',
  'webapp',
  'domain',
  'subdomain',
  'ip',
  'endpoint',
  'port',
  'service',
  'vulnerability'
]);

export function dimensionIsScannable(dimension: AssetDimension) {
  return dimension.types.length > 0 && dimension.types.every(type => SCANNABLE_TYPES.has(type));
}

export const STATUS_CODE_OPTIONS = [200, 201, 204, 301, 302, 400, 401, 403, 404, 500, 502, 503].map(value => ({
  label: String(value),
  value
}));

export const AUTH_REQUIRED_OPTIONS = [
  { label: '需要认证', value: 'true' },
  { label: '无需认证', value: 'false' }
];

export const SEVERITY_OPTIONS = [
  { label: '严重', value: 'critical' },
  { label: '高危', value: 'high' },
  { label: '中危', value: 'medium' },
  { label: '低危', value: 'low' },
  { label: '信息', value: 'info' }
];

export const SEVERITY_STYLE: Record<
  string,
  { type: 'error' | 'warning' | 'info' | 'success' | 'default'; label: string }
> = {
  critical: { type: 'error', label: '严重' },
  high: { type: 'error', label: '高危' },
  medium: { type: 'warning', label: '中危' },
  low: { type: 'info', label: '低危' },
  info: { type: 'default', label: '信息' }
};

export const SINCE_OPTIONS = [
  { label: '近 24 小时新增', value: '24h' },
  { label: '近 7 天新增', value: '7d' },
  { label: '近 30 天新增', value: '30d' }
];
