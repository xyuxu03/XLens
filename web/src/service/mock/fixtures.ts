/**
 * XLens mock fixtures — seed data aligned to the M4 Go domain/service structs
 * (json tags). Realistic enough to drive Dashboard / Scans / Scan detail /
 * Create-scan / Assets / Profiles.
 */

const now = Date.now();
const iso = (offsetMs: number) => new Date(now + offsetMs).toISOString();
const id = (p: string, n: number) => `${p}-${String(n).padStart(4, '0')}`;

export const projects: Api.Project.Project[] = [
  {
    id: 'proj-0001',
    seq: 1,
    name: 'Demo Corp Recon',
    scope_domains: ['demo.corp'],
    scope_cidrs: [],
    egress_policy: { deny_private: true, deny_metadata: true, proxy_id: '' },
    config: {},
    created_at: iso(-1000 * 60 * 60 * 24 * 30)
  }
];

export const proxies: Api.Proxy.ProxyItem[] = [
  {
    id: 'pxy-0001',
    name: 'clash',
    url: 'http://127.0.0.1:7890',
    scheme: 'http',
    enabled: true,
    note: '本地 Clash 出口',
    created_at: iso(-1000 * 60 * 60 * 24 * 10),
    updated_at: iso(-1000 * 60 * 60 * 24)
  },
  {
    id: 'pxy-0002',
    name: 'corp-egress',
    url: 'socks5://10.0.0.8:1080',
    scheme: 'socks5',
    enabled: false,
    note: '公司出口（维护中）',
    created_at: iso(-1000 * 60 * 60 * 24 * 20),
    updated_at: iso(-1000 * 60 * 60 * 48)
  }
];

export const defaultProxy: Api.Proxy.DefaultProxy = { id: 'pxy-0001', name: 'clash', url: 'http://127.0.0.1:7890' };

export const captureConfig: Api.Proxy.CaptureConfig = {
  enabled: false,
  listen: '127.0.0.1:8888',
  project_id: '',
  running: false,
  ca_ready: false,
  captured: 0,
  dropped: 0,
  project: ''
};

const scanProgress = (total: number, done: number, findings: number): Api.Scan.ScanProgress => ({
  total_jobs: total,
  queued: Math.max(0, total - done - 2),
  leased: done < total ? 2 : 0,
  running: done < total ? 1 : 0,
  done,
  failed: done < total ? 1 : 0,
  cancelled: 0,
  findings
});

export const scans: Api.Scan.Scan[] = [
  {
    id: 'scan-0001',
    seq: 1,
    project_id: 'proj-0001',
    target_set_id: 'ts-0001',
    pipeline: 'full_recon',
    policy_snapshot: { name: 'normal' },
    status: 'running',
    progress: scanProgress(120, 78, 142),
    created_at: iso(-1000 * 60 * 45),
    started_at: iso(-1000 * 60 * 44)
  },
  {
    id: 'scan-0002',
    seq: 2,
    project_id: 'proj-0001',
    target_set_id: 'ts-0002',
    pipeline: 'port_scan',
    policy_snapshot: { name: 'aggressive' },
    status: 'completed',
    progress: scanProgress(64, 64, 312),
    created_at: iso(-1000 * 60 * 60 * 3),
    started_at: iso(-1000 * 60 * 60 * 3),
    finished_at: iso(-1000 * 60 * 60 * 2)
  },
  {
    id: 'scan-0003',
    seq: 3,
    project_id: 'proj-0001',
    target_set_id: 'ts-0001',
    pipeline: 'web_discovery',
    policy_snapshot: { name: 'stealth' },
    status: 'paused',
    progress: scanProgress(48, 20, 31),
    created_at: iso(-1000 * 60 * 60 * 5),
    started_at: iso(-1000 * 60 * 60 * 5)
  },
  {
    id: 'scan-0004',
    seq: 4,
    project_id: 'proj-0001',
    target_set_id: 'ts-0001',
    pipeline: 'vulnerability_scan',
    policy_snapshot: { name: 'normal' },
    status: 'failed',
    progress: scanProgress(30, 12, 8),
    error: 'nuclei engine: template load failed',
    created_at: iso(-1000 * 60 * 60 * 8),
    started_at: iso(-1000 * 60 * 60 * 8),
    finished_at: iso(-1000 * 60 * 60 * 7)
  }
];

export const stages: Record<string, Api.Scan.Stage[]> = {
  'scan-0001': [
    {
      id: 'stage-0001', scan_id: 'scan-0001', name: 'subfinder', capability: 'subdomain',
      status: 'done', round: 1, total_jobs: 12, done_jobs: 12, failed_jobs: 0, findings: 8,
      budget_used: 0, created_at: iso(-1000 * 60 * 44), started_at: iso(-1000 * 60 * 44), finished_at: iso(-1000 * 60 * 40)
    },
    {
      id: 'stage-0002', scan_id: 'scan-0001', name: 'dnsx', capability: 'resolve',
      status: 'done', round: 1, total_jobs: 20, done_jobs: 20, failed_jobs: 0, findings: 18,
      budget_used: 0, created_at: iso(-1000 * 60 * 40), started_at: iso(-1000 * 60 * 40), finished_at: iso(-1000 * 60 * 35)
    },
    {
      id: 'stage-0003', scan_id: 'scan-0001', name: 'naabu', capability: 'port_scan',
      status: 'running', round: 1, total_jobs: 40, done_jobs: 28, failed_jobs: 1, findings: 56,
      budget_used: 0, created_at: iso(-1000 * 60 * 35), started_at: iso(-1000 * 60 * 35)
    },
    {
      id: 'stage-0004', scan_id: 'scan-0001', name: 'httpx', capability: 'http_probe',
      status: 'running', round: 1, total_jobs: 48, done_jobs: 18, failed_jobs: 0, findings: 60,
      budget_used: 0, created_at: iso(-1000 * 60 * 30), started_at: iso(-1000 * 60 * 30),
      feedback: { enabled: true, max_rounds: 2, budget: 100 }
    }
  ],
  'scan-0002': [
    {
      id: 'stage-0010', scan_id: 'scan-0002', name: 'naabu', capability: 'port_scan',
      status: 'done', round: 1, total_jobs: 64, done_jobs: 64, failed_jobs: 0, findings: 312,
      budget_used: 0, created_at: iso(-1000 * 60 * 60 * 3), started_at: iso(-1000 * 60 * 60 * 3), finished_at: iso(-1000 * 60 * 60 * 2)
    }
  ]
};

export const scanEvents: Record<string, Api.Event.ScanEvent[]> = {
  'scan-0001': [
    { seq: 1, scan_id: 'scan-0001', type: 'scan_started', payload: {}, created_at: iso(-1000 * 60 * 44) },
    { seq: 2, scan_id: 'scan-0001', type: 'stage_started', payload: { stage: 'subfinder' }, created_at: iso(-1000 * 60 * 44) },
    { seq: 3, scan_id: 'scan-0001', type: 'stage_done', payload: { stage: 'subfinder', findings: 8 }, created_at: iso(-1000 * 60 * 40) },
    { seq: 4, scan_id: 'scan-0001', type: 'stage_started', payload: { stage: 'dnsx' }, created_at: iso(-1000 * 60 * 40) },
    { seq: 5, scan_id: 'scan-0001', type: 'stage_done', payload: { stage: 'dnsx', findings: 18 }, created_at: iso(-1000 * 60 * 35) },
    { seq: 6, scan_id: 'scan-0001', type: 'stage_started', payload: { stage: 'naabu' }, created_at: iso(-1000 * 60 * 35) },
    { seq: 7, scan_id: 'scan-0001', type: 'jobs_enqueued', payload: { count: 40 }, created_at: iso(-1000 * 60 * 35) },
    { seq: 8, scan_id: 'scan-0001', type: 'stage_started', payload: { stage: 'httpx' }, created_at: iso(-1000 * 60 * 30) },
    { seq: 9, scan_id: 'scan-0001', type: 'stage_feedback', payload: { stage: 'httpx', round: 1 }, created_at: iso(-1000 * 60 * 20) }
  ]
};

const mkAsset = (
  i: number,
  type: Api.Asset.AssetType,
  value: string,
  attrs: Record<string, unknown> = {},
  sourceScan = 'scan-0001'
): Api.Asset.Asset => ({
  id: id('asset', i),
  project_id: 'proj-0001',
  type,
  value,
  attrs,
  tags: [],
  source: sourceScan,
  source_scan_id: sourceScan,
  first_seen: iso(-1000 * 60 * 40),
  last_seen: iso(-1000 * 60 * 5)
});

export const assets: Api.Asset.Asset[] = [
  mkAsset(1, 'domain', 'demo.corp', { tld: 'corp' }),
  mkAsset(2, 'subdomain', 'www.demo.corp'),
  mkAsset(3, 'subdomain', 'api.demo.corp'),
  mkAsset(4, 'subdomain', 'mail.demo.corp'),
  mkAsset(5, 'ip', '203.0.113.10', { asn: 'AS64500' }),
  mkAsset(6, 'ip', '203.0.113.11', { asn: 'AS64500' }, 'scan-0002'),
  mkAsset(7, 'port', '203.0.113.10:443', { port: 443, proto: 'tcp' }),
  mkAsset(8, 'port', '203.0.113.10:80', { port: 80, proto: 'tcp' }),
  mkAsset(9, 'port', '203.0.113.11:22', { port: 22, proto: 'tcp' }, 'scan-0002'),
  mkAsset(10, 'service', 'https://203.0.113.10:443', { scheme: 'https', title: 'Demo Corp', status: 200 }),
  mkAsset(11, 'url', 'https://demo.corp/', { status: 200 }),
  mkAsset(12, 'url', 'https://demo.corp/login', { status: 200 }),
  mkAsset(13, 'webapp', 'https://demo.corp', { title: 'Demo Corp', status: 200, tech: ['nginx', 'React'] }),
  mkAsset(14, 'technology', 'nginx'),
  mkAsset(15, 'technology', 'React'),
  mkAsset(16, 'certificate', 'demo.corp', { issuer: "Let's Encrypt", not_after: iso(1000 * 60 * 60 * 24 * 60) }),
  mkAsset(17, 'cdn', 'Cloudflare'),
  mkAsset(18, 'vulnerability', 'CVE-2023-44487', { severity: 'high', template: 'http/cves/2023/CVE-2023-44487' }),
  mkAsset(19, 'asn', 'AS64500', { holder: 'Demo Networks' }),
  mkAsset(20, 'secret', 'AKIAIOSFODNN7EXAMPLE', { kind: 'aws-access-key-id', from: 'https://demo.corp/static/app.min.js' }),
  mkAsset(21, 'secret', 'eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc123def456', {
    kind: 'jwt',
    from: 'https://demo.corp/static/vendor.js',
    context: 'const token = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc123def456";'
  })
];

export const observations: Record<string, Api.Observation.Observation[]> = {
  'scan-0001': [
    {
      id: 'obs-1', scan_id: 'scan-0001', stage_id: 'stage-0002', capability: 'resolve',
      subject_type: 'ip', subject_value: '203.0.113.10', state: 'alive', attrs: {},
      observed_at: iso(-1000 * 60 * 35)
    },
    {
      id: 'obs-2', scan_id: 'scan-0001', stage_id: 'stage-0003', capability: 'port_scan',
      subject_type: 'port', subject_value: '203.0.113.10:443', state: 'open', attrs: {},
      observed_at: iso(-1000 * 60 * 30)
    }
  ]
};

export const endpoints: Api.Endpoint.Endpoint[] = [
  {
    id: 'ep-0001', project_id: 'proj-0001', method: 'GET', url: 'https://demo.corp/api/v1/users',
    params: [{ name: 'page', in: 'query', type: 'integer' }], content_type: 'application/json',
    status_code: 200, source: 'openapi', confidence: 'authoritative', from: 'https://demo.corp/openapi.json',
    first_seen: iso(-1000 * 60 * 30), last_seen: iso(-1000 * 60 * 5)
  },
  {
    id: 'ep-0002', project_id: 'proj-0001', method: 'POST', url: 'https://demo.corp/api/v1/login',
    params: [{ name: 'username', in: 'body' }, { name: 'password', in: 'body' }],
    content_type: 'application/json', status_code: 200, source: 'katana', confidence: 'candidate',
    first_seen: iso(-1000 * 60 * 25), last_seen: iso(-1000 * 60 * 5)
  }
];

/** policy presets (backend returns names only, M4) */
export const presets: string[] = ['stealth', 'normal', 'aggressive', 'custom'];

/** pipeline templates (service.PipelineInfo) */
export const pipelines: Api.Meta.PipelineInfo[] = [
  { name: 'dns', stages: [{ name: 'dnsx', capability: 'resolve' }] },
  { name: 'port_scan', stages: [{ name: 'naabu', capability: 'port_scan' }] },
  {
    name: 'service_scan',
    stages: [
      { name: 'naabu', capability: 'port_scan' },
      { name: 'http', capability: 'http_probe' },
      { name: 'tls', capability: 'tls_inspect' }
    ]
  },
  {
    name: 'discovery',
    stages: [
      { name: 'subfinder', capability: 'subdomain' },
      { name: 'dnsx', capability: 'resolve' }
    ]
  },
  {
    name: 'web_discovery',
    stages: [
      { name: 'http', capability: 'http_probe' },
      { name: 'tls', capability: 'tls_inspect' },
      { name: 'katana', capability: 'crawl', optional: true }
    ]
  },
  {
    name: 'api_discovery',
    stages: [
      { name: 'katana', capability: 'crawl' },
      { name: 'api-extract', capability: 'api_extract' }
    ]
  },
  {
    name: 'full_recon',
    stages: [
      { name: 'subfinder', capability: 'subdomain' },
      { name: 'dnsx', capability: 'resolve' },
      { name: 'naabu', capability: 'port_scan' },
      { name: 'http', capability: 'http_probe' },
      { name: 'tls', capability: 'tls_inspect' },
      { name: 'katana', capability: 'crawl' }
    ]
  },
  { name: 'vulnerability_scan', stages: [{ name: 'nuclei', capability: 'vuln_scan' }] }
];
