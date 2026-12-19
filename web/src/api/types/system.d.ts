declare namespace Api {
  namespace System {
    interface RuntimeConfig {
      default_preset: 'stealth' | 'normal' | 'aggressive' | 'custom'
      concurrency: number
      qps: number
      pps: number
      blocked_domains: string[]
      blocked_cidrs: string[]
    }

    /** 单个能力在内置档位中的执行参数。 */
    interface PresetExecInfo {
      concurrency: number
      qps: number
      pps: number
    }

    /** 内置速度档位及其各能力的真实参数。 */
    interface PresetDetail {
      name: 'stealth' | 'normal' | 'aggressive'
      execution: Record<string, PresetExecInfo>
    }

    interface PresetList {
      presets: PresetDetail[]
    }
    interface HTTPAuthSettings {
      enabled: boolean
    }

    /** 工作池资源档位：capability -> 并发执行槽位 */
    interface WorkerProfile {
      id: 'light' | 'standard' | 'performance' | string
      title: string
      description: string
      capabilities: Record<string, number>
    }

    interface WorkerSettings {
      capabilities: Record<string, number>
      /** 当前匹配的内置档位；自定义配置为 custom */
      profile: 'light' | 'standard' | 'performance' | 'custom' | string
      profiles: WorkerProfile[]
    }

    interface WorkerSettingsUpdate {
      profile?: string
      capabilities?: Record<string, number>
    }

    interface Health {
      version: string
      uptime_seconds: number
      db: { ok: boolean; latency_ms: number }
      scans: { active: number }
      /** queued=待执行；running=leased+running；failed=历史 failed+dead，并非当前队列积压。 */
      jobs: { queued: number; running: number; failed: number }
      goroutines: number
      memory: { alloc_bytes: number }
      disk?: { available_bytes: number }
      vuln_configured: boolean
    }
    interface Version {
      version: string
      go_version: string
      goos: string
      goarch: string
      build_revision?: string
      build_time?: string
      build_dirty: boolean
      schema_version: number
    }
  }
}
