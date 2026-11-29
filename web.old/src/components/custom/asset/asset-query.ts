import type { AssetDimension } from './catalog';

export type AuthRequiredFilter = '' | 'true' | 'false';

export interface AssetDimensionState {
  search: string;
  source: string;
  attrs: Record<string, string>;
  severity: string[];
  since: string;
  statusCodes: number[];
  authRequired: AuthRequiredFilter;
  includeSuppressed: boolean;
  page: number;
  pageSize: number;
}

export interface AssetExplorerSession {
  active?: string;
  projectId?: string;
  dimensions: Record<string, AssetDimensionState>;
}

export interface AssetQueryContext {
  projectId?: string;
  scanId?: string;
  tag?: string;
}

const ATTR_FILTER_KEYS = new Set([
  'title',
  'server',
  'webserver',
  'ip',
  'ips',
  'cname',
  'record_type',
  'method',
  'template_id',
  'cve',
  'kind',
  'from',
  'host',
  'path',
  'param',
  'params',
  'technology',
  'technologies',
  'favicon',
  'mmh3',
  'issuer',
  'subject',
  'san',
  'sha1',
  'sha256',
  'os',
  'name',
  'matched_url'
]);

export function createAssetDimensionState(): AssetDimensionState {
  return {
    search: '',
    source: '',
    attrs: {},
    severity: [],
    since: '',
    statusCodes: [],
    authRequired: '',
    includeSuppressed: false,
    page: 1,
    pageSize: 50
  };
}

function positiveInteger(value: unknown, fallback: number) {
  return typeof value === 'number' && Number.isInteger(value) && value > 0 ? value : fallback;
}

export function restoreAssetDimensionState(value: unknown): AssetDimensionState {
  const state = createAssetDimensionState();
  if (!value || typeof value !== 'object') return state;
  const input = value as Record<string, unknown>;
  if (typeof input.search === 'string') state.search = input.search;
  if (typeof input.source === 'string') state.source = input.source;
  if (typeof input.since === 'string') state.since = input.since;
  if (input.authRequired === 'true' || input.authRequired === 'false') state.authRequired = input.authRequired;
  if (typeof input.includeSuppressed === 'boolean') state.includeSuppressed = input.includeSuppressed;
  if (Array.isArray(input.severity)) state.severity = input.severity.filter((v): v is string => typeof v === 'string');
  if (Array.isArray(input.statusCodes)) {
    state.statusCodes = [
      ...new Set(
        input.statusCodes.filter(
          (v): v is number => typeof v === 'number' && Number.isInteger(v) && v >= 100 && v <= 599
        )
      )
    ];
  }
  if (input.attrs && typeof input.attrs === 'object' && !Array.isArray(input.attrs)) {
    for (const [key, attrValue] of Object.entries(input.attrs)) {
      if (ATTR_FILTER_KEYS.has(key) && typeof attrValue === 'string') state.attrs[key] = attrValue;
    }
  }
  state.page = positiveInteger(input.page, 1);
  state.pageSize = Math.min(positiveInteger(input.pageSize, 50), 500);
  return state;
}

export function parseAssetExplorerSession(raw: string | null): AssetExplorerSession {
  const session: AssetExplorerSession = { dimensions: {} };
  if (!raw) return session;
  try {
    const input = JSON.parse(raw) as Record<string, unknown>;
    if (typeof input.active === 'string') session.active = input.active;
    if (typeof input.projectId === 'string') session.projectId = input.projectId;
    if (input.dimensions && typeof input.dimensions === 'object' && !Array.isArray(input.dimensions)) {
      for (const [key, value] of Object.entries(input.dimensions)) {
        session.dimensions[key] = restoreAssetDimensionState(value);
      }
    }
  } catch {
    return session;
  }
  return session;
}

function dimensionHasFilter(dimension: AssetDimension, kind: 'attr' | 'status' | 'auth') {
  return dimension.filters?.some(field => (field.kind ?? 'attr') === kind) ?? false;
}

function selectedAttrs(dimension: AssetDimension, state: AssetDimensionState) {
  const attrs: Record<string, string> = {};
  for (const field of dimension.filters ?? []) {
    if ((field.kind ?? 'attr') !== 'attr' || !ATTR_FILTER_KEYS.has(field.key)) continue;
    const value = state.attrs[field.key]?.trim();
    if (value) attrs[field.key] = value;
  }
  return attrs;
}

export function buildAssetListQuery(
  dimension: AssetDimension,
  state: AssetDimensionState,
  context: AssetQueryContext = {}
): Api.Asset.AssetQuery {
  const query: Api.Asset.AssetQuery = {
    type: dimension.types.join(','),
    project_id: context.projectId || undefined,
    scan_id: context.scanId || undefined,
    tag: context.tag || undefined,
    search: state.search.trim() || undefined,
    source: dimension.source || state.source.trim() || undefined,
    severity: dimension.severity && state.severity.length ? state.severity.join(',') : undefined,
    since: state.since || undefined,
    status_code:
      dimensionHasFilter(dimension, 'status') && state.statusCodes.length ? state.statusCodes.join(',') : undefined,
    auth_required:
      dimensionHasFilter(dimension, 'auth') && state.authRequired ? state.authRequired === 'true' : undefined,
    include_suppressed: dimension.key === 'vulnerability' && state.includeSuppressed ? '1' : undefined
  };
  const attrs = selectedAttrs(dimension, state);
  for (const [key, value] of Object.entries(attrs)) query[`attr_${key}`] = value;
  return query;
}

export function sinceToRFC3339(value: string, now = new Date()): string | undefined {
  if (!value) return undefined;
  const relative = /^(\d+)([hd])$/.exec(value);
  if (relative) {
    const amount = Number(relative[1]);
    const milliseconds = amount * (relative[2] === 'd' ? 24 * 60 * 60 * 1000 : 60 * 60 * 1000);
    return new Date(now.getTime() - milliseconds).toISOString();
  }
  const timestamp = Date.parse(value);
  return Number.isNaN(timestamp) ? undefined : new Date(timestamp).toISOString();
}

export function buildAssetSelectionQuery(
  dimension: AssetDimension,
  state: AssetDimensionState,
  context: AssetQueryContext = {},
  now = new Date()
): Api.Scan.AssetSelectionQuery {
  const attrs = selectedAttrs(dimension, state);
  const query: Api.Scan.AssetSelectionQuery = {
    types: [...dimension.types],
    search: state.search.trim() || undefined,
    source: dimension.source || state.source.trim() || undefined,
    severity: dimension.severity && state.severity.length ? state.severity.join(',') : undefined,
    attrs: Object.keys(attrs).length ? attrs : undefined,
    status_codes:
      dimensionHasFilter(dimension, 'status') && state.statusCodes.length ? [...state.statusCodes] : undefined,
    auth_required:
      dimensionHasFilter(dimension, 'auth') && state.authRequired ? state.authRequired === 'true' : undefined,
    tag: context.tag || undefined,
    scan_id: context.scanId || undefined,
    since: sinceToRFC3339(state.since, now)
  };
  return query;
}

export interface RiskCruiseRequestOptions {
  projectId: string;
  name: string;
  preset: Api.Policy.PolicyPreset;
  tags: string[];
  severities: string[];
  mode: 'selected' | 'filtered';
  assetIds: string[];
  assetQuery: Api.Scan.AssetSelectionQuery;
  confirm?: boolean;
}

export function buildRiskCruiseRequest(options: RiskCruiseRequestOptions): Api.Scan.CreateScanRequest {
  const request: Api.Scan.CreateScanRequest = {
    project_id: options.projectId,
    name: options.name.trim() || undefined,
    targets: [],
    preset: options.preset,
    pipeline: 'vulnerability_scan',
    confirm: options.confirm
  };
  if (options.mode === 'selected') request.asset_ids = [...new Set(options.assetIds)];
  else request.asset_query = options.assetQuery;
  const vuln: Api.Policy.VulnOptions = {};
  if (options.tags.length) vuln.tags = options.tags;
  if (options.severities.length) vuln.severities = options.severities;
  if (Object.keys(vuln).length) request.override = { capability: { vuln } };
  return request;
}

export function splitFilterValues(value: string) {
  return [
    ...new Set(
      value
        .split(/[,，\s]+/)
        .map(item => item.trim())
        .filter(Boolean)
    )
  ];
}
