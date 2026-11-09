import { describe, expect, it } from 'vitest';
import {
  buildScanPolicy,
  createPolicyForm,
  customPolicyPreset,
  customPolicyRef,
  findCustomPolicy,
  parseScanPolicy,
  policyBrief,
  splitPolicyValues,
  summarizeScanPolicy
} from './model';

describe('custom ScanPolicy visual model', () => {
  it('emits only real ScanPolicy keys from the four ARL sections', () => {
    const form = createPolicyForm();
    form.name = 'careful web';
    form.capability.subdomain.sources = 'crtsh, hackertarget，crtsh';
    form.capability.subdomain.recursive = true;
    form.capability.port.ports = '80,443,8000-8001';
    form.capability.port.mode = 'connect';
    form.capability.http.follow_redirects = true;
    form.capability.http.headers = 'X-Scan: yes\nAuthorization: Bearer token';
    form.capability.crawl.depth = 3;
    form.capability.vuln.tags = 'cve exposure';
    form.capability.vuln.severities = ['critical', 'high'];
    form.execution.resolve.qps = 12.5;
    form.execution.resolve.timeoutMs = 250;
    form.target.scope_enforcement = 'strict';
    form.target.max_expanded_targets = 100;
    form.pipeline.feedback_max_rounds = 2;

    expect(buildScanPolicy(form)).toEqual({
      name: 'careful web',
      execution: { resolve: { qps: 12.5, timeout: 250_000_000 } },
      capability: {
        subdomain: { sources: ['crtsh', 'hackertarget'], recursive: true },
        port: { ports: '80,443,8000-8001', mode: 'connect' },
        http: {
          follow_redirects: true,
          headers: { 'X-Scan': 'yes', Authorization: 'Bearer token' }
        },
        crawl: { depth: 3 },
        vuln: { tags: ['cve', 'exposure'], severities: ['critical', 'high'] }
      },
      target: { scope_enforcement: 'strict', expansion_budget: { max_targets: 100 } },
      pipeline: { feedback_max_rounds: 2 }
    });
  });

  it('does not invent empty backend keys and rejects malformed headers', () => {
    const form = createPolicyForm();
    form.name = 'inherited';
    expect(buildScanPolicy(form)).toEqual({ name: 'inherited' });

    form.capability.http.headers = 'not-a-header';
    expect(() => buildScanPolicy(form)).toThrow('Key: Value');
  });

  it('preserves legal advanced-only fields across a visual round trip', () => {
    const base: Api.Policy.ScanPolicy = {
      name: 'old',
      proxy_url: 'http://proxy:8080',
      execution: {
        port_scan: { concurrency: 2, delay: 500 },
        api_extract: { batch_size: 3 }
      },
      capability: {
        http: { tech_detect: true },
        crawl: { known_files: 'all', form_extraction: true, headless: true },
        extract: { graphql: true },
        fuzz: { threads: 2 }
      }
    };
    const form = createPolicyForm(base);
    form.name = 'new';
    form.capability.http.tech_detect = false;
    form.capability.crawl.headless = false;
    form.execution.port_scan.concurrency = null;

    const result = buildScanPolicy(form, base);
    expect(result.name).toBe('new');
    expect(result.proxy_url).toBe('http://proxy:8080');
    expect(result.execution?.port_scan).toEqual({ delay: 500 });
    expect(result.execution?.api_extract).toEqual({ batch_size: 3 });
    expect(result.capability?.http).toBeUndefined();
    expect(result.capability?.crawl).toEqual({ known_files: 'all', form_extraction: true });
    expect(result.capability?.extract).toEqual({ graphql: true });
    expect(result.capability?.fuzz).toEqual({ threads: 2 });
  });

  it('parses advanced JSON objects and rejects malformed or non-object values', () => {
    expect(parseScanPolicy('{"capability":{"tls":{"mode":"auto","sni":"example.com"}}}')).toEqual({
      capability: { tls: { mode: 'auto', sni: 'example.com' } }
    });
    expect(() => parseScanPolicy('[]')).toThrow('JSON 对象');
    expect(() => parseScanPolicy('{bad')).toThrow('JSON 解析失败');
  });
});

describe('custom preset references and summaries', () => {
  const policies: Api.Policy.CustomPolicy[] = [
    {
      id: 'pol_1',
      project_id: 'project-1',
      name: 'production',
      preset: 'normal',
      created_at: '2026-11-04T00:00:00Z',
      spec: {
        capability: {
          subdomain: { sources: ['crtsh'] },
          port: { ports: '80,443' },
          vuln: { severities: ['high'] }
        },
        execution: { http_probe: { qps: 20 } }
      }
    }
  ];

  it('uses custom:<id-or-name> and resolves either reference form', () => {
    expect(customPolicyPreset('pol_1')).toBe('custom:pol_1');
    expect(customPolicyRef('custom: production ')).toBe('production');
    expect(customPolicyRef('normal')).toBe('');
    expect(findCustomPolicy(policies, 'custom:pol_1')?.name).toBe('production');
    expect(findCustomPolicy(policies, 'custom:production')?.id).toBe('pol_1');
  });

  it('builds compact and expandable summaries from actual stored fields', () => {
    expect(policyBrief(policies[0].spec)).toBe('1 个被动源 · 端口 80,443 · 漏洞 high · 1 项执行覆盖');
    const groups = summarizeScanPolicy(policies[0].spec);
    expect(groups.map(group => group.key)).toEqual(['domain', 'port', 'site', 'vuln']);
    expect(groups.find(group => group.key === 'port')?.items[0]).toMatchObject({
      path: 'capability.port.ports',
      value: '80,443'
    });
  });

  it('normalizes comma, Chinese comma and whitespace separated values', () => {
    expect(splitPolicyValues('cve, exposure，sqli  cve')).toEqual(['cve', 'exposure', 'sqli']);
  });
});
