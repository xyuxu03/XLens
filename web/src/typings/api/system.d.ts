declare namespace Api {
  namespace System {
    interface RuntimeConfig {
      default_preset: 'stealth' | 'normal' | 'aggressive' | 'custom';
      concurrency: number;
      qps: number;
      pps: number;
      blocked_domains: string[];
      blocked_cidrs: string[];
    }
    interface Health {
      version: string;
      uptime_seconds: number;
      db: { ok: boolean; latency_ms: number };
      scans: { active: number };
      jobs: { queued: number; running: number; failed: number };
      goroutines: number;
      memory: { alloc_bytes: number };
      disk?: { available_bytes: number };
      vuln_configured: boolean;
    }
    interface Version {
      version: string;
      go_version: string;
      goos: string;
      goarch: string;
      build_revision?: string;
      build_time?: string;
      build_dirty: boolean;
      schema_version: number;
      chrome_available: boolean;
    }
    interface ReleaseAsset {
      name: string;
      size: number;
      content_type?: string;
      browser_download_url: string;
    }
    interface UpdateInfo {
      current_version: string;
      latest_version: string;
      update_available: boolean;
      html_url: string;
      notes: string;
      published_at: string;
      assets: ReleaseAsset[];
    }
    interface Backup {
      name: string;
      size: number;
      sha256: string;
      created_at: string;
    }
    interface RestoreResult {
      id: string;
      size: number;
      sha256: string;
      schema_version: number;
      restart_required: boolean;
    }
  }
}
