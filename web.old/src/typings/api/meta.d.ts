declare namespace Api {
  /**
   * namespace Meta
   *
   * backend api module: "meta" (M4: policies presets + pipelines templates)
   */
  namespace Meta {
    /** service.StageInfo (one stage of a pipeline template) */
    interface StageInfo {
      name: string;
      capability: string;
      optional?: boolean;
      feedback?: boolean;
    }

    /** service.PipelineInfo (built-in pipeline template) */
    interface PipelineInfo {
      name: string;
      stages: StageInfo[];
    }

    /** GET /pipelines response */
    interface PipelinesResponse {
      pipelines: PipelineInfo[];
    }

    /** service.StrategyInfo (discovery strategy, ADR 0009) */
    interface StrategyInfo {
      name: string;
      title: string;
      description: string;
      defaults: DiscoveryParams;
    }

    /** strategy advanced params (max_rounds / max_jobs_per_stage / tags / severities / no_brute) */
    interface DiscoveryParams {
      max_rounds?: number;
      max_jobs_per_stage?: number;
      /** vuln strategy only: nuclei tags (empty = curated presets) */
      tags?: string[];
      /** vuln strategy only: nuclei severity filter (critical|high|medium|low|info) */
      severities?: string[];
      /** true = skip the active subdomain bruteforce stage */
      no_brute?: boolean;
      /** vuln strategy only: append the nuclei DAST/fuzzing template set and crawl-discovered parameterized URLs */
      dast?: boolean;
    }

    /** GET /strategies response */
    interface StrategiesResponse {
      strategies: StrategyInfo[];
    }

    /** GET /policies response */
    interface PoliciesResponse {
      presets: string[];
    }

    /** 可被 pipeline spec 覆盖的选项白名单条目 */
    interface OptionInfo {
      name: string;
      kind: string;
      desc?: string;
    }

    /** service.CapabilityInfo (one capability registry entry) */
    interface CapabilityInfo {
      name: string;
      input: string;
      output?: string;
      phase: number;
      options?: OptionInfo[];
    }

    /** GET /capabilities response */
    interface CapabilitiesResponse {
      capabilities: CapabilityInfo[];
      /** a platform DEFAULT proxy is configured (设置 → 代理) */
      proxy_configured: boolean;
      /** passive-source API credentials available (false = weak subdomain coverage) */
      subfinder_providers_configured: boolean;
      /** nuclei templates available (false = vuln_scan disabled) */
      vuln_configured?: boolean;
      /** resolved nuclei template directories (empty = where to drop a release) */
      vuln_template_dirs?: string[];
    }

    /** service.Profile: subject + assets grouped by type (all five profile queries share this shape) */
    interface Profile {
      subject: string;
      subdomains?: Asset.Asset[];
      ips?: Asset.Asset[];
      ports?: Asset.Asset[];
      services?: Asset.Asset[];
      urls?: Asset.Asset[];
      webapps?: Asset.Asset[];
      technologies?: Asset.Asset[];
      certificates?: Asset.Asset[];
      asns?: Asset.Asset[];
      cdns?: Asset.Asset[];
      vulnerabilities?: Asset.Asset[];
      other?: Asset.Asset[];
    }

    /** profile kind → query param name used by the five /profiles/* endpoints */
    type ProfileKind = 'domain' | 'ip' | 'cidr' | 'webapp' | 'service';
  }
}
