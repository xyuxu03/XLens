import { describe, expect, it } from 'vitest';
import { dimensionByKey, dimensionIsScannable } from './catalog';
import {
  buildAssetListQuery,
  buildAssetSelectionQuery,
  buildRiskCruiseRequest,
  createAssetDimensionState,
  parseAssetExplorerSession,
  sinceToRFC3339,
  splitFilterValues
} from './asset-query';

describe('asset list query', () => {
  it('maps compact site filters to the GET /assets contract', () => {
    const state = createAssetDimensionState();
    state.search = ' example ';
    state.source = 'httpx';
    state.attrs = { title: ' Admin ', server: 'nginx', technologies: 'Vue' };
    state.statusCodes = [200, 301];
    state.authRequired = 'true';
    state.since = '7d';

    expect(buildAssetListQuery(dimensionByKey('site'), state, { projectId: 'project-1' })).toEqual({
      type: 'webapp',
      project_id: 'project-1',
      scan_id: undefined,
      tag: undefined,
      search: 'example',
      source: 'httpx',
      severity: undefined,
      since: '7d',
      status_code: '200,301',
      auth_required: true,
      attr_title: 'Admin',
      attr_server: 'nginx',
      attr_technologies: 'Vue'
    });
  });

  it('keeps endpoint auth=false and numeric status filters', () => {
    const state = createAssetDimensionState();
    state.attrs = { method: 'POST', path: '/api/', param: 'id' };
    state.statusCodes = [401, 403];
    state.authRequired = 'false';

    const query = buildAssetSelectionQuery(dimensionByKey('endpoint'), state, { scanId: 'scan-1' });
    expect(query).toMatchObject({
      types: ['endpoint'],
      attrs: { method: 'POST', path: '/api/', param: 'id' },
      status_codes: [401, 403],
      auth_required: false,
      scan_id: 'scan-1'
    });
  });

  it('does not apply status or severity controls to unrelated dimensions', () => {
    const state = createAssetDimensionState();
    state.statusCodes = [200];
    state.authRequired = 'true';
    state.severity = ['critical'];
    state.attrs = { title: 'ignored' };

    const query = buildAssetListQuery(dimensionByKey('secret'), state);
    expect(query.status_code).toBeUndefined();
    expect(query.auth_required).toBeUndefined();
    expect(query.severity).toBeUndefined();
    expect(query.attr_title).toBeUndefined();
  });
});

describe('per-tab session state', () => {
  it('restores independent filters, severity and pagination and rejects unknown attrs', () => {
    const session = parseAssetExplorerSession(
      JSON.stringify({
        active: 'vulnerability',
        projectId: 'project-1',
        dimensions: {
          site: { search: 'shop', page: 3, pageSize: 100 },
          vulnerability: {
            attrs: { cve: 'CVE-2026-0001', __proto__: 'bad', unknown: 'bad' },
            severity: ['critical', 'high'],
            page: 4,
            statusCodes: [200, 99, 301, 301],
            authRequired: 'false'
          }
        }
      })
    );

    expect(session.active).toBe('vulnerability');
    expect(session.projectId).toBe('project-1');
    expect(session.dimensions.site).toMatchObject({ search: 'shop', page: 3, pageSize: 100 });
    expect(session.dimensions.vulnerability).toMatchObject({
      attrs: { cve: 'CVE-2026-0001' },
      severity: ['critical', 'high'],
      page: 4,
      statusCodes: [200, 301],
      authRequired: 'false'
    });
  });

  it('survives invalid JSON without throwing', () => {
    expect(parseAssetExplorerSession('{bad')).toEqual({ dimensions: {} });
  });
});

describe('risk cruise request', () => {
  const now = new Date('2026-11-04T12:00:00.000Z');

  it('converts relative time to RFC3339 for asset_query', () => {
    expect(sinceToRFC3339('24h', now)).toBe('2026-11-03T12:00:00.000Z');
    expect(sinceToRFC3339('7d', now)).toBe('2026-10-28T12:00:00.000Z');
    expect(sinceToRFC3339('not-a-date', now)).toBeUndefined();

    const state = createAssetDimensionState();
    state.since = '24h';
    state.severity = ['high', 'critical'];
    state.attrs = { template_id: 'exposed-panel', cve: 'CVE-2026-0001', matched_url: 'https://example.com' };
    expect(buildAssetSelectionQuery(dimensionByKey('vulnerability'), state, {}, now)).toMatchObject({
      types: ['vulnerability'],
      severity: 'high,critical',
      attrs: {
        template_id: 'exposed-panel',
        cve: 'CVE-2026-0001',
        matched_url: 'https://example.com'
      },
      since: '2026-11-03T12:00:00.000Z'
    });
  });

  it('uses only asset_ids for selected assets and applies scanner tags/severity', () => {
    const request = buildRiskCruiseRequest({
      projectId: 'project-1',
      name: ' 巡航任务 ',
      preset: 'normal',
      tags: ['cve', 'exposure'],
      severities: ['high'],
      mode: 'selected',
      assetIds: ['asset-1', 'asset-1', 'asset-2'],
      assetQuery: { types: ['url'] }
    });

    expect(request).toEqual({
      project_id: 'project-1',
      name: '巡航任务',
      targets: [],
      preset: 'normal',
      pipeline: 'vulnerability_scan',
      confirm: undefined,
      asset_ids: ['asset-1', 'asset-2'],
      override: { capability: { vuln: { tags: ['cve', 'exposure'], severities: ['high'] } } }
    });
    expect(request.asset_query).toBeUndefined();
  });

  it('uses only asset_query for the complete filtered result set', () => {
    const assetQuery = { types: ['webapp'] as Api.Asset.AssetType[], search: 'shop' };
    const request = buildRiskCruiseRequest({
      projectId: 'project-1',
      name: '',
      preset: 'aggressive',
      tags: [],
      severities: [],
      mode: 'filtered',
      assetIds: ['ignored'],
      assetQuery
    });
    expect(request.asset_query).toBe(assetQuery);
    expect(request.asset_ids).toBeUndefined();
    expect(request.override).toBeUndefined();
    expect(request.name).toBeUndefined();
  });

  it('enables cruising only for backend-supported dimensions', () => {
    for (const key of ['site', 'subdomain', 'ip', 'port', 'service', 'url', 'endpoint', 'vulnerability']) {
      expect(dimensionIsScannable(dimensionByKey(key))).toBe(true);
    }
    for (const key of ['cidr', 'certificate', 'technology', 'secret']) {
      expect(dimensionIsScannable(dimensionByKey(key))).toBe(false);
    }
  });

  it('splits comma, Chinese comma and whitespace separated values', () => {
    expect(splitFilterValues('cve, exposure，sqli  cve')).toEqual(['cve', 'exposure', 'sqli']);
  });
});
