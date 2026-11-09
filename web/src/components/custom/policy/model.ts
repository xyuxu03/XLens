export interface ExecutionFormState {
  concurrency: number | null;
  qps: number | null;
  pps: number | null;
  retry: number | null;
  /** Friendly unit for the visual editor; ScanPolicy stores nanoseconds. */
  timeoutMs: number | null;
}

export type EditableExecutionCapability =
  | 'subdomain'
  | 'generate'
  | 'resolve'
  | 'port_scan'
  | 'http_probe'
  | 'tls_inspect'
  | 'crawl'
  | 'vuln_scan';

export interface PolicyFormState {
  name: string;
  preset: Api.Policy.BasePolicyPreset;
  auth: {
    headers: string;
    cookies: string;
  };
  execution: Record<EditableExecutionCapability, ExecutionFormState>;
  capability: {
    subdomain: {
      sources: string;
      exclude_sources: string;
      recursive: boolean;
    };
    dns: {
      resolvers: string;
      types: string;
      drop_wildcard: boolean;
      cdn_check: boolean;
    };
    bruteforce: {
      wordlist: string;
      wordlist_file: string;
      use_massdns: boolean;
    };
    port: {
      ports: string;
      top_ports: string;
      mode: string;
      exclude_hosts: string;
    };
    http: {
      tech_detect: boolean;
      follow_redirects: boolean;
      headers: string;
      proxy: string;
      cdn_detect: boolean;
    };
    tls: {
      mode: string;
      sni: string;
    };
    crawl: {
      depth: number | null;
      rate_limit: number | null;
      out_of_scope: string;
      js_extract: boolean;
      headless: boolean;
    };
    vuln: {
      tags: string;
      severities: string[];
      template_dirs: string;
    };
    capture: {
      enabled: boolean;
    };
  };
  target: {
    scope_enforcement: '' | 'strict' | 'detect';
    max_targets: number | null;
    max_expanded_targets: number | null;
    max_addresses: number | null;
    max_prefixes: number | null;
    include: string;
    exclude: string;
  };
  pipeline: {
    feedback_max_rounds: number | null;
    feedback_budget: number | null;
    pause_mode: '' | 'drain' | 'graceful';
  };
}

export interface PolicySummaryItem {
  path: string;
  label: string;
  value: string;
}

export interface PolicySummaryGroup {
  key: 'domain' | 'port' | 'site' | 'vuln' | 'global';
  title: string;
  items: PolicySummaryItem[];
}

const EXECUTION_CAPABILITIES: EditableExecutionCapability[] = [
  'subdomain',
  'generate',
  'resolve',
  'port_scan',
  'http_probe',
  'tls_inspect',
  'crawl',
  'vuln_scan'
];

const PATH_LABELS: Record<string, string> = {
  auth: '认证',
  headers: '请求头',
  cookies: 'Cookie',
  execution: '执行',
  capability: '能力',
  target: '目标',
  pipeline: 'Pipeline',
  subdomain: '子域名',
  generate: '字典生成',
  resolve: 'DNS 解析',
  port_scan: '端口扫描',
  http_probe: 'HTTP 探测',
  tls_inspect: 'TLS 检查',
  crawl: '爬虫',
  vuln_scan: '漏洞扫描',
  dns: 'DNS',
  port: '端口',
  http: 'HTTP',
  tls: 'TLS',
  vuln: '漏洞',
  bruteforce: '子域爆破',
  capture: '流量捕获',
  extract: '信息提取',
  fuzz: '目录模糊测试',
  expansion_budget: '展开预算',
  proxy_url: '出口代理',
  enforcement: '平台约束'
};

function executionForm(policy?: Api.Policy.ExecutionPolicy): ExecutionFormState {
  return {
    concurrency: policy?.concurrency ?? null,
    qps: policy?.qps ?? null,
    pps: policy?.pps ?? null,
    retry: policy?.retry ?? null,
    timeoutMs: policy?.timeout == null ? null : policy.timeout / 1_000_000
  };
}

function joinLines(value?: Record<string, string>): string {
  return Object.entries(value ?? {})
    .map(([key, item]) => `${key}: ${item}`)
    .join('\n');
}

export function createPolicyForm(spec: Api.Policy.ScanPolicy = {}): PolicyFormState {
  const capability = spec.capability;
  const target = spec.target;
  const pipeline = spec.pipeline;
  const execution = Object.fromEntries(
    EXECUTION_CAPABILITIES.map(name => [name, executionForm(spec.execution?.[name])])
  ) as PolicyFormState['execution'];

  return {
    name: spec.name ?? '',
    preset: 'normal',
    auth: {
      headers: joinLines(spec.auth?.headers),
      cookies: spec.auth?.cookies ?? ''
    },
    execution,
    capability: {
      subdomain: {
        sources: capability?.subdomain?.sources?.join(', ') ?? '',
        exclude_sources: capability?.subdomain?.exclude_sources?.join(', ') ?? '',
        recursive: capability?.subdomain?.recursive ?? false
      },
      dns: {
        resolvers: capability?.dns?.resolvers?.join(', ') ?? '',
        types: capability?.dns?.types?.join(', ') ?? '',
        drop_wildcard: capability?.dns?.drop_wildcard ?? false,
        cdn_check: capability?.dns?.cdn_check ?? false
      },
      bruteforce: {
        wordlist: capability?.bruteforce?.wordlist ?? '',
        wordlist_file: capability?.bruteforce?.wordlist_file ?? '',
        use_massdns: capability?.bruteforce?.use_massdns ?? false
      },
      port: {
        ports: capability?.port?.ports ?? '',
        top_ports: capability?.port?.top_ports ?? '',
        mode: capability?.port?.mode ?? '',
        exclude_hosts: capability?.port?.exclude_hosts?.join(', ') ?? ''
      },
      http: {
        tech_detect: capability?.http?.tech_detect ?? false,
        follow_redirects: capability?.http?.follow_redirects ?? false,
        headers: joinLines(capability?.http?.headers),
        proxy: capability?.http?.proxy ?? '',
        cdn_detect: capability?.http?.cdn_detect ?? false
      },
      tls: {
        mode: capability?.tls?.mode ?? '',
        sni: capability?.tls?.sni ?? ''
      },
      crawl: {
        depth: capability?.crawl?.depth ?? null,
        rate_limit: capability?.crawl?.rate_limit ?? null,
        out_of_scope: capability?.crawl?.out_of_scope?.join(', ') ?? '',
        js_extract: capability?.crawl?.js_extract ?? false,
        headless: capability?.crawl?.headless ?? false
      },
      vuln: {
        tags: capability?.vuln?.tags?.join(', ') ?? '',
        severities: [...(capability?.vuln?.severities ?? [])],
        template_dirs: capability?.vuln?.template_dirs?.join('\n') ?? ''
      },
      capture: { enabled: capability?.capture?.enabled ?? false }
    },
    target: {
      scope_enforcement: target?.scope_enforcement ?? '',
      max_targets: target?.max_targets ?? null,
      max_expanded_targets: target?.expansion_budget?.max_targets ?? null,
      max_addresses: target?.expansion_budget?.max_addresses ?? null,
      max_prefixes: target?.expansion_budget?.max_prefixes ?? null,
      include: target?.include?.join('\n') ?? '',
      exclude: target?.exclude?.join('\n') ?? ''
    },
    pipeline: {
      feedback_max_rounds: pipeline?.feedback_max_rounds ?? null,
      feedback_budget: pipeline?.feedback_budget ?? null,
      pause_mode: pipeline?.pause_mode ?? ''
    }
  };
}

function cloneSpec(spec: Api.Policy.ScanPolicy): Api.Policy.ScanPolicy {
  return JSON.parse(JSON.stringify(spec)) as Api.Policy.ScanPolicy;
}

function text(value: string): string | undefined {
  const trimmed = value.trim();
  return trimmed || undefined;
}

export function splitPolicyValues(value: string): string[] {
  return [
    ...new Set(
      value
        .split(/[,，\s]+/)
        .map(item => item.trim())
        .filter(Boolean)
    )
  ];
}

function list(value: string): string[] | undefined {
  const values = splitPolicyValues(value);
  return values.length ? values : undefined;
}

function number(value: number | null): number | undefined {
  return value != null && Number.isFinite(value) && value >= 0 ? value : undefined;
}

function enabled(value: boolean): true | undefined {
  return value ? true : undefined;
}

export function parseHeaderLines(value: string): Record<string, string> | undefined {
  const headers: Record<string, string> = {};
  for (const line of value.split('\n')) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    const separator = trimmed.indexOf(':');
    if (separator <= 0) throw new Error('请求头应使用“Key: Value”格式，每行一条');
    const key = trimmed.slice(0, separator).trim();
    const item = trimmed.slice(separator + 1).trim();
    if (!key) throw new Error('请求头名称不能为空');
    headers[key] = item;
  }
  return Object.keys(headers).length ? headers : undefined;
}

/**
 * Replace only visual-editor-controlled keys. Advanced ScanPolicy fields such as
 * execution.delay, crawl.known_files, extract and fuzz survive a form round trip.
 */
function mergeSection<T extends Record<string, unknown>>(
  base: Record<string, unknown> | undefined,
  controlledKeys: string[],
  values: T
): Record<string, unknown> {
  const result: Record<string, unknown> = { ...base };
  controlledKeys.forEach(key => delete result[key]);
  Object.entries(values).forEach(([key, value]) => {
    if (value !== undefined) result[key] = value;
  });
  return result;
}

function setSection(parent: Record<string, unknown>, key: string, value: Record<string, unknown>) {
  if (Object.keys(value).length) parent[key] = value;
  else delete parent[key];
}

const EXECUTION_KEYS = ['concurrency', 'qps', 'pps', 'retry', 'timeout'];
const CAPABILITY_KEYS = {
  subdomain: ['sources', 'exclude_sources', 'recursive'],
  dns: ['resolvers', 'types', 'drop_wildcard', 'cdn_check'],
  bruteforce: ['wordlist', 'wordlist_file', 'use_massdns'],
  port: ['ports', 'top_ports', 'mode', 'exclude_hosts'],
  http: ['tech_detect', 'follow_redirects', 'headers', 'proxy', 'cdn_detect'],
  tls: ['mode', 'sni'],
  crawl: ['depth', 'rate_limit', 'out_of_scope', 'js_extract', 'headless'],
  vuln: ['tags', 'severities', 'template_dirs'],
  capture: ['enabled']
};

export function buildScanPolicy(form: PolicyFormState, base: Api.Policy.ScanPolicy = {}): Api.Policy.ScanPolicy {
  const spec = cloneSpec(base) as Record<string, unknown>;
  const name = form.name.trim();
  if (name) spec.name = name;
  else delete spec.name;

  const execution = { ...(spec.execution as Record<string, Record<string, unknown>> | undefined) };
  for (const capability of EXECUTION_CAPABILITIES) {
    const item = form.execution[capability];
    const timeoutMs = number(item.timeoutMs);
    const section = mergeSection(execution[capability], EXECUTION_KEYS, {
      concurrency: number(item.concurrency),
      qps: number(item.qps),
      pps: number(item.pps),
      retry: number(item.retry),
      timeout: timeoutMs == null ? undefined : Math.round(timeoutMs * 1_000_000)
    });
    setSection(execution, capability, section);
  }
  setSection(spec, 'execution', execution);

  const originalCapability = (spec.capability ?? {}) as Record<string, Record<string, unknown>>;
  const capability = { ...originalCapability };
  setSection(
    capability,
    'subdomain',
    mergeSection(originalCapability.subdomain, CAPABILITY_KEYS.subdomain, {
      sources: list(form.capability.subdomain.sources),
      exclude_sources: list(form.capability.subdomain.exclude_sources),
      recursive: enabled(form.capability.subdomain.recursive)
    })
  );
  setSection(
    capability,
    'dns',
    mergeSection(originalCapability.dns, CAPABILITY_KEYS.dns, {
      resolvers: list(form.capability.dns.resolvers),
      types: list(form.capability.dns.types),
      drop_wildcard: enabled(form.capability.dns.drop_wildcard),
      cdn_check: enabled(form.capability.dns.cdn_check)
    })
  );
  setSection(
    capability,
    'bruteforce',
    mergeSection(originalCapability.bruteforce, CAPABILITY_KEYS.bruteforce, {
      wordlist: text(form.capability.bruteforce.wordlist),
      wordlist_file: text(form.capability.bruteforce.wordlist_file),
      use_massdns: enabled(form.capability.bruteforce.use_massdns)
    })
  );
  setSection(
    capability,
    'port',
    mergeSection(originalCapability.port, CAPABILITY_KEYS.port, {
      ports: text(form.capability.port.ports),
      top_ports: text(form.capability.port.top_ports),
      mode: text(form.capability.port.mode),
      exclude_hosts: list(form.capability.port.exclude_hosts)
    })
  );
  setSection(
    capability,
    'http',
    mergeSection(originalCapability.http, CAPABILITY_KEYS.http, {
      tech_detect: enabled(form.capability.http.tech_detect),
      follow_redirects: enabled(form.capability.http.follow_redirects),
      headers: parseHeaderLines(form.capability.http.headers),
      proxy: text(form.capability.http.proxy),
      cdn_detect: enabled(form.capability.http.cdn_detect)
    })
  );
  setSection(
    capability,
    'tls',
    mergeSection(originalCapability.tls, CAPABILITY_KEYS.tls, {
      mode: text(form.capability.tls.mode),
      sni: text(form.capability.tls.sni)
    })
  );
  setSection(
    capability,
    'crawl',
    mergeSection(originalCapability.crawl, CAPABILITY_KEYS.crawl, {
      depth: number(form.capability.crawl.depth),
      rate_limit: number(form.capability.crawl.rate_limit),
      out_of_scope: list(form.capability.crawl.out_of_scope),
      js_extract: enabled(form.capability.crawl.js_extract),
      headless: enabled(form.capability.crawl.headless)
    })
  );
  setSection(
    capability,
    'vuln',
    mergeSection(originalCapability.vuln, CAPABILITY_KEYS.vuln, {
      tags: list(form.capability.vuln.tags),
      severities: form.capability.vuln.severities.length ? [...form.capability.vuln.severities] : undefined,
      template_dirs: list(form.capability.vuln.template_dirs)
    })
  );
  setSection(
    capability,
    'capture',
    mergeSection(originalCapability.capture, CAPABILITY_KEYS.capture, {
      enabled: enabled(form.capability.capture.enabled)
    })
  );
  setSection(spec, 'capability', capability);

  const authHeaders = parseHeaderLines(form.auth.headers);
  const authCookies = text(form.auth.cookies);
  setSection(spec, 'auth', {
    ...(authHeaders ? { headers: authHeaders } : {}),
    ...(authCookies ? { cookies: authCookies } : {})
  });

  const expansionBudget: Record<string, unknown> = {
    ...(number(form.target.max_expanded_targets) != null
      ? { max_targets: number(form.target.max_expanded_targets) }
      : {}),
    ...(number(form.target.max_addresses) != null ? { max_addresses: number(form.target.max_addresses) } : {}),
    ...(number(form.target.max_prefixes) != null ? { max_prefixes: number(form.target.max_prefixes) } : {})
  };
  setSection(spec, 'target', {
    ...(text(form.target.scope_enforcement) ? { scope_enforcement: form.target.scope_enforcement } : {}),
    ...(number(form.target.max_targets) != null ? { max_targets: number(form.target.max_targets) } : {}),
    ...(Object.keys(expansionBudget).length ? { expansion_budget: expansionBudget } : {}),
    ...(list(form.target.include) ? { include: list(form.target.include) } : {}),
    ...(list(form.target.exclude) ? { exclude: list(form.target.exclude) } : {})
  });

  setSection(spec, 'pipeline', {
    ...(number(form.pipeline.feedback_max_rounds) != null
      ? { feedback_max_rounds: number(form.pipeline.feedback_max_rounds) }
      : {}),
    ...(number(form.pipeline.feedback_budget) != null
      ? { feedback_budget: number(form.pipeline.feedback_budget) }
      : {}),
    ...(form.pipeline.pause_mode ? { pause_mode: form.pipeline.pause_mode } : {})
  });

  return spec as Api.Policy.ScanPolicy;
}

export function parseScanPolicy(value: string): Api.Policy.ScanPolicy {
  let parsed: unknown;
  try {
    parsed = JSON.parse(value);
  } catch (error) {
    throw new Error(`JSON 解析失败：${(error as Error).message}`, { cause: error });
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new Error('ScanPolicy 必须是 JSON 对象');
  }
  return parsed as Api.Policy.ScanPolicy;
}

export function customPolicyPreset(ref: string): Api.Policy.PolicyPreset {
  return `custom:${ref.trim()}`;
}

export function customPolicyRef(preset: string): string {
  return preset.startsWith('custom:') ? preset.slice('custom:'.length).trim() : '';
}

export function findCustomPolicy(policies: Api.Policy.CustomPolicy[], preset: string) {
  const ref = customPolicyRef(preset);
  return ref ? policies.find(policy => policy.id === ref || policy.name === ref) : undefined;
}

function flatten(value: unknown, path: string[], output: PolicySummaryItem[]) {
  if (value == null || value === '' || (Array.isArray(value) && !value.length)) return;
  if (typeof value === 'object' && !Array.isArray(value)) {
    Object.entries(value as Record<string, unknown>).forEach(([key, item]) => flatten(item, [...path, key], output));
    return;
  }
  if (!path.length || (path.length === 1 && path[0] === 'name')) return;
  const rendered = Array.isArray(value)
    ? value.join(', ')
    : typeof value === 'boolean'
      ? value
        ? '开启'
        : '关闭'
      : String(value);
  output.push({
    path: path.join('.'),
    label: path.map(part => PATH_LABELS[part] ?? part).join(' · '),
    value: rendered
  });
}

function summaryGroup(path: string): PolicySummaryGroup['key'] {
  if (/^(capability\.(subdomain|dns|bruteforce)|execution\.(subdomain|generate|resolve))/.test(path)) return 'domain';
  if (/^(capability\.port|execution\.port_scan)/.test(path)) return 'port';
  if (/^(capability\.(http|tls|crawl)|execution\.(http_probe|tls_inspect|crawl)|auth|proxy_url)/.test(path))
    return 'site';
  if (/^(capability\.(vuln|capture|extract|fuzz)|execution\.vuln_scan)/.test(path)) return 'vuln';
  return 'global';
}

export function summarizeScanPolicy(spec: Api.Policy.ScanPolicy): PolicySummaryGroup[] {
  const items: PolicySummaryItem[] = [];
  flatten(spec, [], items);
  const titles: Record<PolicySummaryGroup['key'], string> = {
    domain: '域名配置',
    port: '端口配置',
    site: '站点配置',
    vuln: '漏洞配置',
    global: '目标与全局配置'
  };
  return (Object.keys(titles) as PolicySummaryGroup['key'][])
    .map(key => ({ key, title: titles[key], items: items.filter(item => summaryGroup(item.path) === key) }))
    .filter(group => group.items.length);
}

export function policyBrief(spec: Api.Policy.ScanPolicy): string {
  const brief: string[] = [];
  const sources = spec.capability?.subdomain?.sources;
  if (sources?.length) brief.push(`${sources.length} 个被动源`);
  const port = spec.capability?.port?.ports || spec.capability?.port?.top_ports;
  if (port) brief.push(`端口 ${port}`);
  const severities = spec.capability?.vuln?.severities;
  if (severities?.length) brief.push(`漏洞 ${severities.join('/')}`);
  else if (spec.capability?.vuln?.tags?.length) brief.push(`标签 ${spec.capability.vuln.tags.join('/')}`);
  const executionCount = Object.values(spec.execution ?? {}).filter(item => Object.keys(item).length).length;
  if (executionCount) brief.push(`${executionCount} 项执行覆盖`);
  if (spec.target?.max_targets) brief.push(`目标上限 ${spec.target.max_targets}`);
  return brief.join(' · ') || '继承基础 Preset';
}
