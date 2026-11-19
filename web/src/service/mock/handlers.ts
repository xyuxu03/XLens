import type { HttpHandler } from 'msw';
import { http, HttpResponse, delay } from 'msw';
import * as fx from './fixtures';

const API = '/api/v1';
const ok = (data: unknown) => HttpResponse.json(data as Record<string, unknown> | unknown[]);
const notFound = () => HttpResponse.json({ error: 'not found' }, { status: 404 });
const created = (data: unknown) => HttpResponse.json(data as Record<string, unknown> | unknown[], { status: 201 });
const accepted = (data: unknown) => HttpResponse.json(data as Record<string, unknown> | unknown[], { status: 202 });

/** Auth (mock-only; the real M4 backend authenticates via a static Bearer token). */
function authHandlers(): HttpHandler[] {
  return [
    http.post(`${API}/auth/login`, async () => {
      await delay(150);
      return HttpResponse.json({ token: 'xlens-mock-token', refreshToken: 'xlens-mock-refresh' });
    }),
    http.get(`${API}/auth/getUserInfo`, () =>
      HttpResponse.json({ userId: 'u-0001', userName: 'admin', roles: ['R_SUPER'], buttons: [] })
    ),
    http.post(`${API}/auth/refreshToken`, () =>
      HttpResponse.json({ token: 'xlens-mock-token-2', refreshToken: 'xlens-mock-refresh-2' })
    )
  ];
}

function projectHandlers(): HttpHandler[] {
  const findProject = (ref: string | readonly string[] | undefined) =>
    fx.projects.find(project => project.id === ref || String(project.seq) === ref);

  return [
    http.get(`${API}/projects`, () => ok(fx.projects)),
    http.get(`${API}/projects/:id`, ({ params }) => {
      const p = findProject(params.id);
      return p ? ok(p) : notFound();
    }),
    http.post(`${API}/projects`, async ({ request }) => {
      const body = (await request.json()) as Api.Project.CreateProject;
      if (!body.name) return HttpResponse.json({ error: 'project name is required' }, { status: 422 });
      const p: Api.Project.Project = {
        id: `proj_${Date.now()}`,
        seq: fx.projects.length + 1,
        name: body.name,
        group: body.group,
        scope_domains: body.scope_domains || [],
        scope_cidrs: body.scope_cidrs || [],
        egress_policy: body.egress_policy || { deny_private: true, deny_metadata: true },
        config: {},
        created_at: new Date().toISOString()
      };
      fx.projects.push(p);
      return created(p);
    }),
    http.patch(`${API}/projects/:id/scope`, async ({ params, request }) => {
      const p = findProject(params.id);
      if (!p) return notFound();
      const body = (await request.json()) as Api.Project.UpdateProjectScope;
      p.scope_domains = body.scope_domains || [];
      p.scope_cidrs = body.scope_cidrs || [];
      return ok(p);
    }),
    http.patch(`${API}/projects/:id/egress`, async ({ params, request }) => {
      const p = findProject(params.id);
      if (!p) return notFound();
      const body = (await request.json()) as { egress_policy: Api.Project.EgressPolicy };
      p.egress_policy = body.egress_policy || { deny_private: true, deny_metadata: true };
      return ok(p);
    }),
    http.patch(`${API}/projects/:id/group`, async ({ params, request }) => {
      const p = findProject(params.id);
      if (!p) return notFound();
      const body = (await request.json()) as { group: string };
      p.group = body.group;
      return ok(p);
    }),
    http.patch(`${API}/projects/:id/auth`, async ({ params, request }) => {
      const p = findProject(params.id);
      if (!p) return notFound();
      const body = (await request.json()) as Api.Project.UpdateProjectAuth;
      p.config = { ...p.config, auth: body.auth ?? undefined };
      return ok(p);
    }),
    http.delete(`${API}/projects/:id`, ({ params }) => {
      const index = fx.projects.findIndex(project => project.id === params.id || String(project.seq) === params.id);
      if (index < 0) return notFound();
      fx.projects.splice(index, 1);
      return new HttpResponse(null, { status: 204 });
    })
  ];
}

/** Proxy pool + platform default (console-managed; no yaml). */
function proxyHandlers(): HttpHandler[] {
  const one = (id: string) => fx.proxies.find(x => x.id === id);
  return [
    http.get(`${API}/proxies`, () => ok({ proxies: fx.proxies })),
    http.get(`${API}/proxies/:id`, ({ params }) => {
      const p = one(String(params.id));
      return p ? ok(p) : notFound();
    }),
    http.post(`${API}/proxies`, async ({ request }) => {
      const body = (await request.json()) as Api.Proxy.CreateProxy;
      if (!body.name || !body.url) return HttpResponse.json({ error: 'name and url are required' }, { status: 422 });
      const p: Api.Proxy.ProxyItem = {
        id: `pxy-${Date.now()}`,
        name: body.name,
        url: body.url,
        scheme: body.url.split('://')[0] || 'http',
        enabled: body.enabled ?? true,
        note: body.note ?? '',
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString()
      };
      fx.proxies.push(p);
      return created(p);
    }),
    http.put(`${API}/proxies/:id`, async ({ params, request }) => {
      const p = one(String(params.id));
      if (!p) return notFound();
      const body = (await request.json()) as Api.Proxy.CreateProxy;
      Object.assign(p, {
        name: body.name ?? p.name,
        url: body.url ?? p.url,
        scheme: (body.url ?? p.url).split('://')[0] || p.scheme,
        enabled: body.enabled ?? p.enabled,
        note: body.note ?? p.note,
        updated_at: new Date().toISOString()
      });
      return ok(p);
    }),
    http.delete(`${API}/proxies/:id`, ({ params }) => {
      const i = fx.proxies.findIndex(x => x.id === params.id);
      if (i < 0) return notFound();
      fx.proxies.splice(i, 1);
      return new HttpResponse(null, { status: 204 });
    }),
    http.get(`${API}/settings/proxy-default`, () => ok(fx.defaultProxy)),
    http.put(`${API}/settings/proxy-default`, async ({ request }) => {
      const body = (await request.json()) as { id: string };
      const p = fx.proxies.find(x => x.id === body.id);
      // mutate the exported object (import bindings are read-only)
      fx.defaultProxy.id = p?.id ?? '';
      fx.defaultProxy.name = p?.name ?? '';
      fx.defaultProxy.url = p?.url ?? '';
      return ok(fx.defaultProxy);
    })
  ];
}

function targetHandlers(): HttpHandler[] {
  return [
    http.post(`${API}/targets/parse`, async ({ request }) => {
      const body = (await request.json()) as Api.Target.ParseTargetsRequest;
      const preview = parseTargets(body.targets || []);
      return ok(preview);
    })
  ];
}

/** mirror target.Parse: classify raw values into domain/ip/cidr/asn/url/... */
function parseTargets(raw: string[]): Api.Target.ParsePreview {
  const targets: Api.Target.Target[] = [];
  const skipped: Api.Scan.Skipped[] = [];
  const byType: Partial<Record<Api.Target.TargetType, number>> = {};
  let seq = 1;
  for (const line of raw) {
    const value = line.trim();
    if (!value) continue;
    const type = classifyTarget(value);
    if (!type) {
      skipped.push({ raw: value, reason: 'unrecognized target' });
      continue;
    }
    byType[type] = (byType[type] || 0) + 1;
    targets.push({ id: `t-${seq}`, target_set_id: '', seq, type, value, state: 'pending' });
    seq += 1;
  }
  return { targets, skipped, by_type: byType, count: targets.length };
}

function classifyTarget(value: string): Api.Target.TargetType | null {
  if (/^AS\d+$/i.test(value)) return 'asn';
  if (/^https?:\/\//.test(value)) return 'url';
  if (/^\d{1,3}(\.\d{1,3}){3}\/\d{1,2}$/.test(value)) return 'cidr';
  if (/^\d{1,3}(\.\d{1,3}){3}-\d{1,3}(\.\d{1,3}){3}$/.test(value)) return 'ip_range';
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(value)) return 'ip';
  if (/^[a-z0-9][a-z0-9.-]*\.[a-z]{2,}$/i.test(value)) return 'domain';
  return null;
}

function estimateFor(count: number, requiresAsn: boolean): Api.Policy.ExpansionEstimate {
  const addresses = requiresAsn ? count * 65536 : count;
  return {
    targets: count,
    addresses,
    prefixes: requiresAsn ? count : 0,
    requires_asn: requiresAsn,
    est_duration: count * 1e9 * 2, // ~2s per target, ns
    exceeds: addresses > 1_000_000,
    reasons: addresses > 1_000_000 ? ['exceeds expansion budget'] : undefined
  };
}

function scanHandlers(): HttpHandler[] {
  return [
    http.get(`${API}/scans`, ({ request }) => {
      const url = new URL(request.url);
      const projectId = url.searchParams.get('project_id');
      const status = url.searchParams.get('status') as Api.Scan.ScanStatus | null;
      const search = (url.searchParams.get('search') || '').toLowerCase();
      const strategy = url.searchParams.get('strategy');
      const batchId = url.searchParams.get('batch_id');
      const limit = Number(url.searchParams.get('limit') || '20');
      const offset = Number(url.searchParams.get('offset') || '0');
      let items = fx.scans;
      if (projectId) items = items.filter(s => s.project_id === projectId);
      if (status) items = items.filter(s => s.status === status);
      if (strategy) items = items.filter(s => s.pipeline === strategy);
      if (batchId) items = items.filter(s => s.batch_id === batchId);
      if (search) {
        items = items.filter(s =>
          `${s.name || ''} ${s.pipeline} ${(s.targets || []).join(' ')}`.toLowerCase().includes(search)
        );
      }
      const page = items.slice(offset, offset + limit);
      return ok(url.searchParams.get('with_total') === '1' ? { items: page, total: items.length } : page);
    }),
    http.get(`${API}/scans/:id/report`, ({ params }) => {
      const scan = fx.scans.find(item => item.id === params.id);
      if (!scan) return notFound();
      return new HttpResponse(JSON.stringify({ scan, generated_at: new Date().toISOString() }), {
        headers: { 'Content-Type': 'application/json' }
      });
    }),
    http.get(`${API}/scans/:id/summary`, ({ params }) => {
      const scan = fx.scans.find(item => item.id === params.id);
      if (!scan) return notFound();
      const counts: Record<string, number> = {};
      for (const asset of fx.assets.filter(item => item.source_scan_id === scan.id)) {
        counts[asset.type] = (counts[asset.type] ?? 0) + 1;
      }
      return ok({
        scan_id: scan.id,
        asset_counts: counts,
        progress: {
          total_jobs: scan.progress.total_jobs,
          done: scan.progress.done,
          failed: scan.progress.failed,
          findings: scan.progress.findings
        }
      });
    }),
    http.get(`${API}/scans/:id/diff`, ({ params }) => {
      const scan = fx.scans.find(item => item.id === params.id);
      if (!scan) return notFound();
      const assets = fx.assets.filter(item => item.source_scan_id === scan.id);
      const byType: Record<string, number> = {};
      for (const asset of assets) byType[asset.type] = (byType[asset.type] ?? 0) + 1;
      return ok({
        scan_id: scan.id,
        since: scan.created_at,
        total: assets.length,
        by_type: byType,
        assets
      });
    }),
    http.get(`${API}/scans/:id/targets`, ({ params }) => {
      const scan = fx.scans.find(item => item.id === params.id);
      if (!scan) return notFound();
      const targets = (scan.targets || []).map((value, index) => ({
        id: `target-${index + 1}`,
        value,
        seq: index + 1
      }));
      return ok({
        target_set: { id: scan.target_set_id, count: targets.length },
        targets,
        from_seq: 1,
        next_seq: targets.length + 1
      });
    }),
    http.get(`${API}/scans/:id`, ({ params }) => {
      const s = fx.scans.find(x => x.id === params.id);
      if (!s) return notFound();
      const detail: Api.Scan.ScanDetail = { ...s, stages: fx.stages[s.id] || [] };
      return ok(detail);
    }),
    http.get(`${API}/scans/:id/results`, ({ params, request }) => {
      const url = new URL(request.url);
      const limit = Number(url.searchParams.get('limit') || '500');
      const assets = fx.assets.filter(a => a.source_scan_id === params.id).slice(0, limit);
      const observations = (fx.observations[params.id as string] || []).slice(0, limit);
      return ok({ scan_id: params.id, assets, observations });
    }),
    http.get(`${API}/scans/:id/events`, ({ params, request }) => {
      const url = new URL(request.url);
      const since = Number(url.searchParams.get('since') || '0');
      const evs = (fx.scanEvents[params.id as string] || []).filter(e => e.seq > since);
      return ok(evs);
    }),
    http.post(`${API}/scans/_/estimate`, async ({ request }) => {
      const body = (await request.json()) as Api.Scan.CreateScanRequest;
      const preview = parseTargets(body.targets || []);
      const requiresAsn = preview.by_type.asn !== undefined || preview.by_type.cidr !== undefined;
      return ok({ estimate: estimateFor(preview.count, requiresAsn), skipped: preview.skipped });
    }),
    http.post(`${API}/scans`, async ({ request }) => {
      const body = (await request.json()) as Api.Scan.CreateScanRequest;
      const preview = parseTargets(body.targets || []);
      const requiresAsn = preview.by_type.asn !== undefined || preview.by_type.cidr !== undefined;
      const estimate = estimateFor(preview.count, requiresAsn);
      if (estimate.exceeds && !body.confirm) {
        return accepted({ estimate, requires_confirmation: true, skipped: preview.skipped });
      }
      const scan: Api.Scan.Scan = {
        id: `scan_${Date.now()}`,
        seq: fx.scans.length + 1,
        project_id: body.project_id,
        target_set_id: `ts_${Date.now()}`,
        pipeline: body.pipeline || 'dns',
        policy_snapshot: { name: body.preset || 'normal' },
        status: 'pending',
        progress: {
          total_jobs: preview.count,
          queued: preview.count,
          leased: 0,
          running: 0,
          done: 0,
          failed: 0,
          cancelled: 0,
          findings: 0
        },
        created_at: new Date().toISOString()
      };
      fx.scans.unshift(scan);
      fx.stages[scan.id] = buildStagesForPipeline(body.pipeline || 'dns', scan.id);
      return created({ scan, estimate, requires_confirmation: false, skipped: preview.skipped });
    }),
    http.post(`${API}/scans/batch`, async ({ request }) => {
      const body = (await request.json()) as Api.Scan.BatchScansRequest;
      const items: Api.Scan.BatchScanItem[] = [];
      for (const id of body.ids) {
        const index = fx.scans.findIndex(scan => scan.id === id);
        if (index < 0) {
          items.push({ id, ok: false, error: '扫描不存在' });
          continue;
        }
        const scan = fx.scans[index]!;
        if (body.action === 'pause') scan.status = 'paused';
        if (body.action === 'resume' || body.action === 'retry') scan.status = 'running';
        if (body.action === 'cancel') scan.status = 'cancelled';
        if (body.action === 'delete') fx.scans.splice(index, 1);
        items.push({ id, ok: true });
      }
      return ok({
        succeeded: items.filter(item => item.ok).length,
        failed: items.filter(item => !item.ok).length,
        items
      });
    }),
    http.post(`${API}/scans/:id/restart`, ({ params }) => {
      const source = fx.scans.find(scan => scan.id === params.id);
      if (!source) return notFound();
      const scan: Api.Scan.Scan = {
        ...source,
        id: `scan-${Date.now()}`,
        seq: Math.max(...fx.scans.map(item => item.seq)) + 1,
        status: 'pending',
        created_at: new Date().toISOString(),
        started_at: undefined,
        finished_at: undefined,
        progress: {
          total_jobs: source.progress.total_jobs,
          queued: source.progress.total_jobs,
          leased: 0,
          running: 0,
          done: 0,
          failed: 0,
          cancelled: 0,
          findings: 0
        }
      };
      fx.scans.unshift(scan);
      fx.stages[scan.id] = (fx.stages[source.id] || []).map(stage => ({
        ...stage,
        id: `${stage.id}-restart-${Date.now()}`,
        scan_id: scan.id,
        status: 'pending'
      }));
      return created({ scan });
    }),
    http.delete(`${API}/scans/:id`, ({ params }) => {
      const index = fx.scans.findIndex(scan => scan.id === params.id);
      if (index < 0) return notFound();
      fx.scans.splice(index, 1);
      return new HttpResponse(null, { status: 204 });
    }),
    http.post(`${API}/scans/:id/pause`, async ({ params, request }) => {
      const s = fx.scans.find(x => x.id === params.id);
      if (!s) return notFound();
      const body = (await request.json().catch(() => ({}))) as { mode?: string };
      void body;
      s.status = 'paused';
      return accepted({ status: 'pausing' });
    }),
    http.post(`${API}/scans/:id/resume`, ({ params }) => {
      const s = fx.scans.find(x => x.id === params.id);
      if (!s) return notFound();
      s.status = 'running';
      return accepted({ status: 'resumed' });
    }),
    http.post(`${API}/scans/:id/cancel`, ({ params }) => {
      const s = fx.scans.find(x => x.id === params.id);
      if (!s) return notFound();
      s.status = 'cancelled';
      return accepted({ status: 'cancelled' });
    }),
    http.post(`${API}/scans/:id/retry`, ({ params }) => {
      const s = fx.scans.find(x => x.id === params.id);
      if (!s) return notFound();
      s.status = 'running';
      return accepted({ status: 'retrying' });
    }),
    http.post(`${API}/scans/:id/append_stage`, async ({ params, request }) => {
      const s = fx.scans.find(x => x.id === params.id);
      if (!s) return notFound();
      const stage = (await request.json()) as Partial<Api.Scan.Stage>;
      const list = (fx.stages[s.id] = fx.stages[s.id] || []);
      list.push({
        id: `stage_${Date.now()}`,
        scan_id: s.id,
        name: stage.name || 'custom',
        capability: stage.capability || 'resolve',
        status: 'pending',
        round: 0,
        total_jobs: 0,
        done_jobs: 0,
        failed_jobs: 0,
        findings: 0,
        budget_used: 0,
        created_at: new Date().toISOString()
      });
      return created({ status: 'appended' });
    })
  ];
}

function buildStagesForPipeline(pipeline: string, scanId: string): Api.Scan.Stage[] {
  const tpl = fx.pipelines.find(p => p.name === pipeline);
  const stages = tpl?.stages || [{ name: 'dnsx', capability: 'resolve' }];
  return stages.map((s, i) => ({
    id: `stage_${scanId}_${i}`,
    scan_id: scanId,
    name: s.name,
    capability: s.capability,
    status: i === 0 ? 'running' : 'pending',
    round: 1,
    total_jobs: 0,
    done_jobs: 0,
    failed_jobs: 0,
    findings: 0,
    budget_used: 0,
    created_at: new Date().toISOString()
  }));
}

function assetHandlers(): HttpHandler[] {
  return [
    http.get(`${API}/assets/counts`, ({ request }) => {
      const url = new URL(request.url);
      const projectId = url.searchParams.get('project_id');
      const scanId = url.searchParams.get('scan_id');
      const source = url.searchParams.get('source');
      const counts: Record<string, number> = {};
      for (const asset of fx.assets) {
        if (projectId && asset.project_id !== projectId) continue;
        if (scanId && asset.source_scan_id !== scanId) continue;
        if (source && asset.source !== source) continue;
        counts[asset.type] = (counts[asset.type] ?? 0) + 1;
      }
      return ok(counts);
    }),
    http.get(`${API}/assets`, ({ request }) => {
      const url = new URL(request.url);
      const types = (url.searchParams.get('type') || '')
        .split(',')
        .map(t => t.trim())
        .filter(Boolean);
      const projectId = url.searchParams.get('project_id');
      const search = (url.searchParams.get('search') || '').toLowerCase();
      const scanId = url.searchParams.get('scan_id');
      const source = url.searchParams.get('source');
      const limit = Number(url.searchParams.get('limit') || '200');
      const offset = Number(url.searchParams.get('offset') || '0');
      let items = fx.assets;
      if (types.length) items = items.filter(a => types.includes(a.type));
      if (projectId) items = items.filter(a => a.project_id === projectId);
      if (scanId) items = items.filter(a => a.source_scan_id === scanId);
      if (source) items = items.filter(a => a.source === source);
      if (search) {
        items = items.filter(a => `${a.value} ${a.source} ${JSON.stringify(a.attrs)}`.toLowerCase().includes(search));
      }
      const page = items.slice(offset, offset + limit);
      return ok(url.searchParams.get('with_total') === '1' ? { items: page, total: items.length } : page);
    }),
    http.get(`${API}/assets/:id`, ({ params }) => {
      const a = fx.assets.find(x => x.id === params.id);
      return a ? ok(a) : notFound();
    }),
    http.get(`${API}/assets/:id/graph`, ({ params }) => {
      const a = fx.assets.find(x => x.id === params.id);
      if (!a) return notFound();
      const peers = fx.assets
        .filter(x => x.id !== a.id)
        .filter(x => x.project_id === a.project_id)
        .slice(0, 4)
        .map(x => ({ ...x }));
      const edges = peers.map((p, i) => ({
        id: `edge-${a.id}-${i}`,
        project_id: a.project_id,
        src_id: a.id,
        dst_id: p.id,
        relation: 'belongs_to' as const,
        first_seen: a.last_seen,
        last_seen: a.last_seen
      }));
      return ok({ asset: a, edges, peers });
    })
  ];
}

function endpointHandlers(): HttpHandler[] {
  return [
    http.get(`${API}/endpoints`, ({ request }) => {
      const url = new URL(request.url);
      const search = (url.searchParams.get('search') || '').toLowerCase();
      let items = fx.endpoints;
      if (search) items = items.filter(e => e.url.toLowerCase().includes(search));
      return ok(items);
    })
  ];
}

/** Users (account management, admin). */
function userHandlers(): HttpHandler[] {
  const users: Api.User.User[] = [
    {
      id: 'usr_mock_1',
      username: 'admin',
      role: 'admin',
      disabled: false,
      created_at: '2026-09-21T10:00:00Z',
      last_login_at: '2026-09-21T11:00:00Z'
    },
    {
      id: 'usr_mock_2',
      username: 'viewer',
      role: 'viewer',
      disabled: false,
      created_at: '2026-09-21T10:00:00Z',
      last_login_at: null
    }
  ];
  return [
    http.get(`${API}/users`, () => ok(users)),
    http.post(`${API}/users`, async ({ request }) => {
      const body = (await request.json()) as Api.User.CreateUserRequest;
      const u: Api.User.User = {
        id: `usr_mock_${users.length + 1}`,
        username: body.username,
        role: body.role,
        disabled: false,
        created_at: new Date().toISOString(),
        last_login_at: null
      };
      users.push(u);
      return created(u);
    }),
    http.patch(`${API}/users/:id`, async ({ params, request }) => {
      const id = params.id as string;
      const u = users.find(x => x.id === id);
      if (!u) return notFound();
      const body = (await request.json()) as Api.User.PatchUserRequest;
      if (body.role) u.role = body.role;
      if (typeof body.disabled === 'boolean') u.disabled = body.disabled;
      return ok(u);
    })
  ];
}

function metaHandlers(): HttpHandler[] {
  return [
    http.get(`${API}/policies`, () => ok({ presets: fx.presets })),
    http.get(`${API}/strategies`, () => ok({ strategies: fx.strategies })),
    http.get(`${API}/pipelines`, () => ok({ pipelines: fx.pipelines })),
    http.get(`${API}/capabilities`, () =>
      ok({ capabilities: [], proxy_configured: true, subfinder_providers_configured: true })
    )
  ];
}

function profileHandlers(): HttpHandler[] {
  const build = (subject: string): Api.Meta.Profile => ({
    subject,
    subdomains: fx.assets.filter(a => a.type === 'subdomain'),
    ips: fx.assets.filter(a => a.type === 'ip'),
    ports: fx.assets.filter(a => a.type === 'port'),
    services: fx.assets.filter(a => a.type === 'service'),
    urls: fx.assets.filter(a => a.type === 'url'),
    webapps: fx.assets.filter(a => a.type === 'webapp'),
    technologies: fx.assets.filter(a => a.type === 'technology'),
    certificates: fx.assets.filter(a => a.type === 'certificate'),
    asns: fx.assets.filter(a => a.type === 'asn'),
    cdns: fx.assets.filter(a => a.type === 'cdn'),
    vulnerabilities: fx.assets.filter(a => a.type === 'vulnerability'),
    other: []
  });
  const handler = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    const subject =
      url.searchParams.get('root') ||
      url.searchParams.get('ip') ||
      url.searchParams.get('cidr') ||
      url.searchParams.get('origin') ||
      url.searchParams.get('service') ||
      '';
    return ok(build(subject));
  };
  return [
    http.get(`${API}/profiles/domain`, handler),
    http.get(`${API}/profiles/ip`, handler),
    http.get(`${API}/profiles/cidr`, handler),
    http.get(`${API}/profiles/webapp`, handler),
    http.get(`${API}/profiles/service`, handler)
  ];
}

function dashboardHandlers(): HttpHandler[] {
  const assetCounts = fx.assets.reduce<Record<string, number>>((counts, asset) => {
    counts[asset.type] = (counts[asset.type] ?? 0) + 1;
    return counts;
  }, {});
  const scanStatusCounts = fx.scans.reduce<Record<string, number>>((counts, scan) => {
    counts[scan.status] = (counts[scan.status] ?? 0) + 1;
    return counts;
  }, {});
  const trend = Array.from({ length: 7 }, (_, index) =>
    new Date(Date.now() - (6 - index) * 24 * 60 * 60 * 1000).toISOString().slice(0, 10)
  );

  return [
    http.get(`${API}/dashboard/overview`, () =>
      ok({
        days: 7,
        asset_counts: assetCounts,
        scan_status_counts: scanStatusCounts,
        severity_counts: { critical: 1, high: 2, medium: 3, low: 2, info: 1 },
        technology_top5: [
          { name: 'Nginx', value: 42 },
          { name: 'Vue', value: 28 },
          { name: 'Spring Boot', value: 19 },
          { name: 'Redis', value: 12 },
          { name: 'Docker', value: 8 }
        ],
        asset_trend: trend.map((date, index) => ({
          date,
          count: [24, 38, 31, 56, 44, 72, 61][index],
          vulnerability_count: [1, 2, 0, 4, 2, 3, 5][index]
        })),
        scan_trend: trend.map((date, index) => ({
          date,
          created: [5, 8, 4, 9, 7, 11, 6][index],
          completed: [4, 7, 5, 7, 8, 9, 5][index],
          failed: [0, 1, 0, 1, 0, 1, 1][index]
        })),
        recent_scans: fx.scans
      })
    ),
    http.get(`${API}/system/health`, () =>
      ok({
        version: 'dev',
        uptime_seconds: 86400,
        db: { ok: true, latency_ms: 1.8 },
        scans: { active: 3 },
        jobs: { queued: 2, running: 3, failed: 4 },
        goroutines: 86,
        memory: { alloc_bytes: 184549376 },
        disk: { available_bytes: 53687091200 },
        vuln_configured: true
      })
    )
  ];
}

function scheduleHandlers(): HttpHandler[] {
  const findSchedule = (ref: string | readonly string[] | undefined) =>
    fx.schedules.find(item => item.id === ref || String(item.seq) === ref);

  return [
    http.get(`${API}/schedules`, ({ request }) => {
      const projectId = new URL(request.url).searchParams.get('project_id');
      return ok(projectId ? fx.schedules.filter(item => item.project_id === projectId) : fx.schedules);
    }),
    http.post(`${API}/schedules`, async ({ request }) => {
      const body = (await request.json()) as Api.Schedule.Request;
      const item: Api.Schedule.Schedule = {
        id: `schedule-${String(fx.schedules.length + 1).padStart(4, '0')}`,
        seq: Math.max(...fx.schedules.map(schedule => schedule.seq)) + 1,
        name: body.name || '未命名计划',
        project_id: body.project_id,
        strategy: body.strategy,
        preset: body.preset || 'normal',
        targets: body.targets,
        kind: body.kind || 'cron',
        cron: body.cron,
        run_at: body.run_at,
        enabled: body.enabled ?? true,
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
        next_run_at: body.enabled === false ? undefined : new Date(Date.now() + 3600000).toISOString(),
        run_count: 0
      };
      fx.schedules.unshift(item);
      return created(item);
    }),
    http.get(`${API}/schedules/:ref/changes`, () => ok({ items: fx.scheduleChanges })),
    http.post(`${API}/schedules/:ref/:action`, ({ params }) => {
      const item = findSchedule(params.ref);
      if (!item) return notFound();
      if (params.action === 'enable') item.enabled = true;
      if (params.action === 'disable') item.enabled = false;
      if (params.action === 'run') {
        item.last_run_at = new Date().toISOString();
        item.last_scan_id = fx.scans[0]?.id;
        item.run_count += 1;
      }
      item.updated_at = new Date().toISOString();
      return ok(item);
    }),
    http.put(`${API}/schedules/:ref`, async ({ params, request }) => {
      const item = findSchedule(params.ref);
      if (!item) return notFound();
      const body = (await request.json()) as Api.Schedule.Request;
      Object.assign(item, body, { updated_at: new Date().toISOString() });
      return ok(item);
    }),
    http.delete(`${API}/schedules/:ref`, ({ params }) => {
      const index = fx.schedules.findIndex(item => item.id === params.ref || String(item.seq) === params.ref);
      if (index < 0) return notFound();
      fx.schedules.splice(index, 1);
      return ok({ deleted: true });
    })
  ];
}

export function setupMockHandlers(): HttpHandler[] {
  return [
    ...authHandlers(),
    ...dashboardHandlers(),
    ...scheduleHandlers(),
    ...userHandlers(),
    ...projectHandlers(),
    ...targetHandlers(),
    ...scanHandlers(),
    ...assetHandlers(),
    ...endpointHandlers(),
    ...metaHandlers(),
    ...profileHandlers(),
    ...proxyHandlers()
  ];
}
