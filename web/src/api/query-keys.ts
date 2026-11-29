/**
 * React Query key factory for the XLens API layer.
 *
 * Keeping keys in one place lets screens invalidate the exact domain/scope
 * without importing another feature's implementation.
 */
export type QueryKey = readonly unknown[]

export const queryKeys = {
  auth: {
    all: ['auth'] as const,
    userInfo: () => [...queryKeys.auth.all, 'user-info'] as const,
  },
  projects: {
    all: ['projects'] as const,
    list: () => [...queryKeys.projects.all, 'list'] as const,
    detail: (id: string) => [...queryKeys.projects.all, 'detail', id] as const,
  },
  scans: {
    all: ['scans'] as const,
    list: (params?: unknown) =>
      [...queryKeys.scans.all, 'list', params ?? null] as const,
    detail: (id: string) => [...queryKeys.scans.all, 'detail', id] as const,
    summary: (id: string) => [...queryKeys.scans.all, 'summary', id] as const,
    results: (id: string, params?: unknown) =>
      [...queryKeys.scans.all, 'results', id, params ?? null] as const,
    targets: (id: string) => [...queryKeys.scans.all, 'targets', id] as const,
    events: (id: string, since?: number) =>
      [...queryKeys.scans.all, 'events', id, since ?? null] as const,
    diff: (id: string) => [...queryKeys.scans.all, 'diff', id] as const,
  },
  batches: {
    all: ['batches'] as const,
    list: (params?: unknown) =>
      [...queryKeys.batches.all, 'list', params ?? null] as const,
    detail: (id: string) => [...queryKeys.batches.all, 'detail', id] as const,
    results: (id: string) => [...queryKeys.batches.all, 'results', id] as const,
  },
  discoveries: {
    all: ['discoveries'] as const,
    list: (params?: unknown) =>
      [...queryKeys.discoveries.all, 'list', params ?? null] as const,
    detail: (id: string) =>
      [...queryKeys.discoveries.all, 'detail', id] as const,
  },
  assets: {
    all: ['assets'] as const,
    list: (params?: unknown) =>
      [...queryKeys.assets.all, 'list', params ?? null] as const,
    detail: (id: string) => [...queryKeys.assets.all, 'detail', id] as const,
    graph: (id: string) => [...queryKeys.assets.all, 'graph', id] as const,
    counts: (params?: unknown) =>
      [...queryKeys.assets.all, 'counts', params ?? null] as const,
  },
  endpoints: {
    all: ['endpoints'] as const,
    list: (params?: unknown) =>
      [...queryKeys.endpoints.all, 'list', params ?? null] as const,
    detail: (id: string) => [...queryKeys.endpoints.all, 'detail', id] as const,
    urls: (params?: unknown) =>
      [...queryKeys.endpoints.all, 'urls', params ?? null] as const,
    apis: (params?: unknown) =>
      [...queryKeys.endpoints.all, 'apis', params ?? null] as const,
    webapp: (origin: string) =>
      [...queryKeys.endpoints.all, 'webapp', origin] as const,
  },
  dashboard: {
    all: ['dashboard'] as const,
    overview: (params?: unknown) =>
      [...queryKeys.dashboard.all, 'overview', params ?? null] as const,
    recentEvents: (params?: unknown) =>
      [...queryKeys.dashboard.all, 'recent-events', params ?? null] as const,
    latestEvents: (params?: unknown) =>
      [...queryKeys.dashboard.all, 'latest-events', params ?? null] as const,
  },
  meta: {
    all: ['meta'] as const,
    policies: () => [...queryKeys.meta.all, 'policies'] as const,
    policyPresets: () => [...queryKeys.meta.all, 'policy-presets'] as const,
    pipelines: () => [...queryKeys.meta.all, 'pipelines'] as const,
    strategies: () => [...queryKeys.meta.all, 'strategies'] as const,
    capabilities: () => [...queryKeys.meta.all, 'capabilities'] as const,
    profile: (kind: string, subject: string, projectId?: string) =>
      [
        ...queryKeys.meta.all,
        'profile',
        kind,
        subject,
        projectId ?? null,
      ] as const,
  },
  policies: {
    all: ['policies'] as const,
    custom: (params?: unknown) =>
      [...queryKeys.policies.all, 'custom', params ?? null] as const,
    detail: (ref: string) =>
      [...queryKeys.policies.all, 'detail', ref] as const,
  },
  pipelines: {
    all: ['pipelines'] as const,
    custom: (params?: unknown) =>
      [...queryKeys.pipelines.all, 'custom', params ?? null] as const,
    detail: (ref: string) =>
      [...queryKeys.pipelines.all, 'detail', ref] as const,
    converters: () => [...queryKeys.pipelines.all, 'converters'] as const,
  },
  schedules: {
    all: ['schedules'] as const,
    list: (params?: unknown) =>
      [...queryKeys.schedules.all, 'list', params ?? null] as const,
    changes: (ref: string) =>
      [...queryKeys.schedules.all, 'changes', ref] as const,
  },
  notifications: {
    all: ['notifications'] as const,
    events: () => [...queryKeys.notifications.all, 'events'] as const,
    channels: (params?: unknown) =>
      [...queryKeys.notifications.all, 'channels', params ?? null] as const,
  },
  users: {
    all: ['users'] as const,
    list: () => [...queryKeys.users.all, 'list'] as const,
  },
  mcp: {
    all: ['mcp'] as const,
    config: () => [...queryKeys.mcp.all, 'config'] as const,
    policy: () => [...queryKeys.mcp.all, 'policy'] as const,
    tokens: () => [...queryKeys.mcp.all, 'tokens'] as const,
  },
  audit: {
    all: ['audit'] as const,
    list: (params?: unknown) =>
      [...queryKeys.audit.all, 'list', params ?? null] as const,
  },
  proxies: {
    all: ['proxies'] as const,
    list: () => [...queryKeys.proxies.all, 'list'] as const,
    detail: (id: string) => [...queryKeys.proxies.all, 'detail', id] as const,
    default: () => [...queryKeys.proxies.all, 'default'] as const,
  },
  rules: {
    all: ['rules'] as const,
    nucleiTemplates: (params?: unknown) =>
      [...queryKeys.rules.all, 'nuclei-templates', params ?? null] as const,
    nucleiStats: () => [...queryKeys.rules.all, 'nuclei-stats'] as const,
    nucleiSync: () => [...queryKeys.rules.all, 'nuclei-sync'] as const,
    dictionaries: () => [...queryKeys.rules.all, 'dictionaries'] as const,
    fingerprints: (params?: unknown) =>
      [...queryKeys.rules.all, 'fingerprints', params ?? null] as const,
    falsePositives: (params?: unknown) =>
      [...queryKeys.rules.all, 'false-positives', params ?? null] as const,
    cdns: () => [...queryKeys.rules.all, 'cdns'] as const,
  },
  icp: {
    all: ['icp'] as const,
    lookup: (domain: string) =>
      [...queryKeys.icp.all, 'lookup', domain] as const,
    tasks: (params?: unknown) =>
      [...queryKeys.icp.all, 'tasks', params ?? null] as const,
    task: (id: string) => [...queryKeys.icp.all, 'task', id] as const,
  },
  intel: {
    all: ['intel'] as const,
    githubStatus: () => [...queryKeys.intel.all, 'github-status'] as const,
    githubSearch: (q: string) =>
      [...queryKeys.intel.all, 'github-search', q] as const,
    cveSearch: (q: string) =>
      [...queryKeys.intel.all, 'cve-search', q] as const,
    monitors: () => [...queryKeys.intel.all, 'monitors'] as const,
    monitor: (id: string) => [...queryKeys.intel.all, 'monitor', id] as const,
    monitorResults: (id: string) =>
      [...queryKeys.intel.all, 'monitor-results', id] as const,
  },
  ai: {
    all: ['ai'] as const,
    config: () => [...queryKeys.ai.all, 'config'] as const,
    runs: (params?: unknown) =>
      [...queryKeys.ai.all, 'runs', params ?? null] as const,
    run: (id: string) => [...queryKeys.ai.all, 'run', id] as const,
    insights: (params?: unknown) =>
      [...queryKeys.ai.all, 'insights', params ?? null] as const,
    actions: (params?: unknown) =>
      [...queryKeys.ai.all, 'actions', params ?? null] as const,
    candidates: (params?: unknown) =>
      [...queryKeys.ai.all, 'candidates', params ?? null] as const,
    chatMessages: (conversationId = 'default', projectId?: string) =>
      [
        ...queryKeys.ai.all,
        'chat-messages',
        conversationId,
        projectId ?? null,
      ] as const,
  },
  system: {
    all: ['system'] as const,
    health: () => [...queryKeys.system.all, 'health'] as const,
    version: () => [...queryKeys.system.all, 'version'] as const,
    scanSettings: () => [...queryKeys.system.all, 'scan-settings'] as const,
    enrichment: () => [...queryKeys.system.all, 'enrichment'] as const,
  },
} as const
