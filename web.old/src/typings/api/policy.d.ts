declare namespace Api {
  /**
   * namespace Policy
   *
   * backend api module: "policies" (scanner/policy.ScanPolicy)
   */
  namespace Policy {
    /** Built-in base policy used by a reusable custom policy. */
    type BasePolicyPreset = 'stealth' | 'normal' | 'aggressive' | 'custom';

    /** Scans and schedules also accept a project policy by id or name. */
    type PolicyPreset = BasePolicyPreset | `custom:${string}`;

    /** Go time.Duration is serialized as integer nanoseconds. */
    type Duration = number;

    /** per-capability execution policy (scheduling/rate semantics only) */
    interface ExecutionPolicy {
      concurrency?: number;
      qps?: number;
      pps?: number;
      timeout?: Duration;
      retry?: number;
      batch_size?: number;
      delay?: Duration;
      proxy_url?: string;
    }

    interface AuthOptions {
      headers?: Record<string, string>;
      cookies?: string;
    }

    /** subdomain enumeration options */
    interface SubdomainOptions {
      sources?: string[];
      exclude_sources?: string[];
      recursive?: boolean;
    }

    interface DNSOptions {
      resolvers?: string[];
      types?: string[];
      drop_wildcard?: boolean;
      cdn_check?: boolean;
    }

    interface PortOptions {
      ports?: string;
      top_ports?: string;
      mode?: 'connect' | 'syn' | string;
      exclude_hosts?: string[];
    }

    interface HTTPOptions {
      tech_detect?: boolean;
      follow_redirects?: boolean;
      headers?: Record<string, string>;
      proxy?: string;
      cdn_detect?: boolean;
    }

    interface TLSOptions {
      mode?: string;
      sni?: string;
    }

    interface CrawlOptions {
      depth?: number;
      rate_limit?: number;
      out_of_scope?: string[];
      js_extract?: boolean;
      known_files?: '' | 'robots' | 'sitemap' | 'all' | string;
      form_extraction?: boolean;
      headless?: boolean;
    }

    interface ExtractOptions {
      openapi?: boolean;
      graphql?: boolean;
      js?: boolean;
      forms?: boolean;
      response?: boolean;
      secrets?: boolean;
    }

    interface VulnOptions {
      tags?: string[];
      severities?: string[];
      template_dirs?: string[];
    }

    interface BruteforceOptions {
      wordlist?: string;
      wordlist_file?: string;
      use_massdns?: boolean;
    }

    interface CaptureOptions {
      enabled?: boolean;
    }

    interface FuzzOptions {
      wordlist?: string;
      extensions?: string;
      threads?: number;
      max_time_sec?: number;
    }

    /** Strongly typed per-capability options; keys mirror scanner/policy.CapabilityOptions. */
    interface CapabilityOptions {
      subdomain?: SubdomainOptions;
      dns?: DNSOptions;
      port?: PortOptions;
      http?: HTTPOptions;
      tls?: TLSOptions;
      crawl?: CrawlOptions;
      extract?: ExtractOptions;
      vuln?: VulnOptions;
      bruteforce?: BruteforceOptions;
      capture?: CaptureOptions;
      fuzz?: FuzzOptions;
    }

    interface ExpansionBudget {
      max_targets?: number;
      max_addresses?: number;
      max_prefixes?: number;
    }

    /** scope enforcement + expansion budget + include/exclude */
    interface TargetPolicy {
      scope_enforcement?: '' | 'strict' | 'detect';
      max_targets?: number;
      expansion_budget?: ExpansionBudget;
      include?: string[];
      exclude?: string[];
    }

    interface PipelineOptions {
      feedback_max_rounds?: number;
      feedback_budget?: number;
      pause_mode?: '' | 'drain' | 'graceful';
    }

    interface EgressRules {
      deny_private?: boolean;
      deny_metadata?: boolean;
      allow_cidrs?: string[];
      deny_cidrs?: string[];
    }

    /** Platform-stamped in scan snapshots; editable only through advanced JSON for round-trip fidelity. */
    interface Enforcement {
      scope_domains?: string[];
      scope_cidrs?: string[];
      egress?: EgressRules;
    }

    /** scanner/policy.ScanPolicy; omitted fields inherit from the selected base preset. */
    interface ScanPolicy {
      name?: string;
      proxy_url?: string;
      enforcement?: Enforcement;
      auth?: AuthOptions;
      execution?: Record<string, ExecutionPolicy>;
      capability?: CapabilityOptions;
      target?: TargetPolicy;
      pipeline?: PipelineOptions;
    }

    /** model.PolicyDefinition returned by /policies/custom. */
    interface CustomPolicy {
      id: string;
      project_id: string;
      name: string;
      preset: BasePolicyPreset;
      spec: ScanPolicy;
      created_at: string;
    }

    /** Create/update body. Update additionally sends project_id as a query parameter. */
    interface CustomPolicyRequest {
      project_id: string;
      name: string;
      preset: BasePolicyPreset;
      spec: ScanPolicy;
    }

    /** planner.ExpansionEstimate (two-phase confirmation, ADR 0004 §8.7) */
    interface ExpansionEstimate {
      targets: number;
      addresses: number;
      prefixes: number;
      requires_asn: boolean;
      /** Go time.Duration serialized as integer nanoseconds */
      est_duration: number;
      exceeds: boolean;
      reasons?: string[];
    }
  }
}
