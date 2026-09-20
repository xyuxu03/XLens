declare namespace Api {
  /**
   * namespace Policy
   *
   * backend api module: "policies" (ScanPolicy four-part model, ADR 0005)
   */
  namespace Policy {
    /** policy preset */
    type PolicyPreset = 'stealth' | 'normal' | 'aggressive' | 'custom';

    /** per-capability execution policy (scheduling/rate semantics only) */
    interface ExecutionPolicy {
      concurrency?: number;
      qps?: number;
      pps?: number;
      timeout?: string;
      retry?: number;
      batch_size?: number;
      delay?: string;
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
      mode?: string;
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
      min_version?: string;
      cert_only?: boolean;
    }

    interface CrawlOptions {
      depth?: number;
      rate_limit?: number;
      out_of_scope?: string[];
      js_extract?: boolean;
    }

    interface VulnOptions {
      tags?: string[];
      severities?: string[];
      template_dirs?: string[];
    }

    interface BruteforceOptions {
      wordlist?: string[];
      wordlist_file?: string;
      use_massdns?: boolean;
    }

    /** per-capability options, keyed by capability name */
    type CapabilityOptions = {
      subdomain?: SubdomainOptions;
      dns?: DNSOptions;
      port?: PortOptions;
      http?: HTTPOptions;
      tls?: TLSOptions;
      crawl?: CrawlOptions;
      vuln?: VulnOptions;
      bruteforce?: BruteforceOptions;
      [key: string]: unknown;
    };

    interface ExpansionBudget {
      max_targets?: number;
      max_addresses?: number;
      max_prefixes?: number;
    }

    /** scope enforcement + expansion budget + include/exclude */
    interface TargetPolicy {
      scope_enforcement: 'strict' | 'detect';
      max_targets?: number;
      expansion_budget?: ExpansionBudget;
      include?: string[];
      exclude?: string[];
    }

    interface PipelineOptions {
      feedback_max_rounds?: number;
      feedback_budget?: number;
      pause_mode?: 'drain' | 'graceful';
    }

    /** ScanPolicy four-part model */
    interface ScanPolicy {
      name: string;
      execution?: Record<string, ExecutionPolicy>;
      capability: CapabilityOptions;
      target: TargetPolicy;
      pipeline: PipelineOptions;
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
