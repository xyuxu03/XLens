import { useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  fetchHTTPAuthSettings,
  fetchPolicyPresets,
  fetchScanRuntimeConfig,
  fetchUpdateScanRuntimeConfig,
  fetchWorkerSettings,
  queryKeys,
  updateHTTPAuthSettings,
  updateWorkerSettings,
} from '@/api'
import {
  CheckIcon,
  CpuIcon,
  GaugeIcon,
  KeyRoundIcon,
  LoaderCircleIcon,
  RotateCwIcon,
  SaveIcon,
  ShieldIcon,
  ZapIcon,
  type LucideIcon,
} from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { QueryState } from '@/components/shared'
import { SettingsSection } from '../components/settings-section'

type PresetName = 'stealth' | 'normal' | 'aggressive'
type WorkerProfileId = 'light' | 'standard' | 'performance'

const WORKER_PROFILE_ORDER: WorkerProfileId[] = [
  'light',
  'standard',
  'performance',
]

const WORKER_PROFILE_META: Record<
  WorkerProfileId,
  { title: string; icon: LucideIcon; fallbackDescription: string }
> = {
  light: {
    title: '轻量',
    icon: CpuIcon,
    fallbackDescription: '解析 64 / HTTP 32，降低内存与并发占用。',
  },
  standard: {
    title: '标准',
    icon: GaugeIcon,
    fallbackDescription: '解析 128 / HTTP 64，适合日常扫描。',
  },
  performance: {
    title: '高性能',
    icon: ZapIcon,
    fallbackDescription: '解析 256 / HTTP 128，更高扫描并发。',
  },
}

type FormState = {
  defaultPreset: Api.System.RuntimeConfig['default_preset']
  blockedDomains: string
  blockedCidrs: string
}

const PRESET_ORDER: PresetName[] = ['stealth', 'normal', 'aggressive']

const PRESET_META: Record<
  PresetName,
  { title: string; description: string; icon: LucideIcon }
> = {
  stealth: {
    title: '隐匿',
    description: '低并发、低速率的探测，尽量降低被防护设备发现和拦截的概率。',
    icon: ShieldIcon,
  },
  normal: {
    title: '标准',
    description: '速度与隐蔽性平衡，适合日常资产排查和周期性扫描。',
    icon: GaugeIcon,
  },
  aggressive: {
    title: '激进',
    description: '高并发高速率，扫描更快，但更容易触发 WAF 与限流。',
    icon: ZapIcon,
  },
}

const EMPTY_FORM: FormState = {
  defaultPreset: 'normal',
  blockedDomains: '',
  blockedCidrs: '',
}

function normalizeLines(value: string): string[] {
  return value
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean)
}

function formatRate(value?: number): string {
  return value && value > 0 ? value.toLocaleString('zh-CN') : '—'
}

function sameLines(text: string, values: string[]): boolean {
  const lines = normalizeLines(text)
  return (
    lines.length === values.length &&
    lines.every((line, index) => line === values[index])
  )
}

/** 运行与安全：速度档位、禁扫域名与禁扫 IP/CIDR */
export function SettingsRuntime() {
  const queryClient = useQueryClient()
  const configQuery = useQuery({
    queryKey: queryKeys.system.scanSettings(),
    queryFn: fetchScanRuntimeConfig,
    staleTime: 15_000,
  })
  const presetsQuery = useQuery({
    queryKey: queryKeys.meta.policyPresets(),
    queryFn: fetchPolicyPresets,
    staleTime: 60_000,
  })
  const httpAuthQuery = useQuery({
    queryKey: queryKeys.system.httpAuth(),
    queryFn: fetchHTTPAuthSettings,
    retry: false,
    staleTime: 15_000,
  })
  const workersQuery = useQuery({
    queryKey: queryKeys.system.workers(),
    queryFn: ({ signal }) => fetchWorkerSettings({ signal }),
    retry: false,
    staleTime: 15_000,
  })

  const [draft, setDraft] = useState<FormState | null>(null)
  const [saving, setSaving] = useState(false)
  const [workersSaving, setWorkersSaving] = useState<string | null>(null)
  const [httpAuthSaving, setHTTPAuthSaving] = useState(false)
  const [httpAuthConfirmOpen, setHTTPAuthConfirmOpen] = useState(false)

  const config = configQuery.data
  const presets = presetsQuery.data?.presets ?? []
  const serverForm = useMemo<FormState | null>(() => {
    if (!config) return null
    return {
      defaultPreset: config.default_preset,
      blockedDomains: (config.blocked_domains ?? []).join('\n'),
      blockedCidrs: (config.blocked_cidrs ?? []).join('\n'),
    }
  }, [config])
  const form = draft ?? serverForm ?? EMPTY_FORM

  const dirty = useMemo(() => {
    if (!draft || !config) return false
    return (
      draft.defaultPreset !== config.default_preset ||
      !sameLines(draft.blockedDomains, config.blocked_domains ?? []) ||
      !sameLines(draft.blockedCidrs, config.blocked_cidrs ?? [])
    )
  }, [draft, config])

  const isLoading = configQuery.isLoading || presetsQuery.isLoading
  const isFetching =
    configQuery.isFetching || presetsQuery.isFetching || workersQuery.isFetching

  function patch(next: Partial<FormState>) {
    setDraft((prev) => ({ ...(prev ?? serverForm ?? EMPTY_FORM), ...next }))
  }

  async function refresh() {
    await Promise.all([
      configQuery.refetch(),
      presetsQuery.refetch(),
      workersQuery.refetch(),
    ])
  }

  async function applyWorkerProfile(profileId: WorkerProfileId) {
    if (workersSaving || workersQuery.data?.profile === profileId) return
    setWorkersSaving(profileId)
    try {
      const updated = await updateWorkerSettings({ profile: profileId })
      queryClient.setQueryData(queryKeys.system.workers(), updated)
      toast.success(`已切换为${WORKER_PROFILE_META[profileId].title}资源档位`)
    } catch (error) {
      toast.error(getErrorMessage(error, '切换资源档位失败'))
    } finally {
      setWorkersSaving(null)
    }
  }

  async function save() {
    if (!config || !dirty || saving) return
    setSaving(true)
    try {
      const updated = await fetchUpdateScanRuntimeConfig({
        default_preset: form.defaultPreset,
        concurrency: config.concurrency,
        qps: config.qps,
        pps: config.pps,
        blocked_domains: normalizeLines(form.blockedDomains),
        blocked_cidrs: normalizeLines(form.blockedCidrs),
      })
      queryClient.setQueryData(queryKeys.system.scanSettings(), updated)
      setDraft(null)
      toast.success('扫描设置已保存')
    } catch (error) {
      toast.error(getErrorMessage(error, '保存扫描设置失败'))
    } finally {
      setSaving(false)
    }
  }

  async function setHTTPAuth(enabled: boolean) {
    if (httpAuthSaving) return
    setHTTPAuthSaving(true)
    try {
      const updated = await updateHTTPAuthSettings(enabled)
      queryClient.setQueryData(queryKeys.system.httpAuth(), updated)
      setHTTPAuthConfirmOpen(false)
      toast.success(enabled ? 'HTTP 认证门禁已开启' : 'HTTP 认证门禁已关闭')
    } catch (error) {
      toast.error(getErrorMessage(error, '更新 HTTP 认证设置失败'))
    } finally {
      setHTTPAuthSaving(false)
    }
  }

  return (
    <SettingsSection
      title='运行与安全'
      description='扫描速度档位与禁扫范围仅影响之后新建的扫描任务；运行资源档位立即生效并自动保存。'
      actions={
        <>
          {dirty ? (
            <Badge variant='outline' className='text-warning'>
              未保存
            </Badge>
          ) : null}
          <Button
            type='button'
            variant='ghost'
            size='sm'
            onClick={() => void refresh()}
            disabled={isFetching}
          >
            <RotateCwIcon className={isFetching ? 'animate-spin' : ''} />
            刷新
          </Button>
          <Button
            type='button'
            size='sm'
            onClick={() => void save()}
            disabled={!dirty || saving || isLoading}
          >
            {saving ? (
              <LoaderCircleIcon className='animate-spin' />
            ) : (
              <SaveIcon />
            )}
            {saving ? '保存中…' : '保存'}
          </Button>
        </>
      }
    >
      <QueryState
        isLoading={isLoading}
        isError={configQuery.isError || presetsQuery.isError}
        error={configQuery.error ?? presetsQuery.error}
        onRetry={() => void refresh()}
      >
        <div className='flex flex-col gap-6'>
          <section
            aria-labelledby='runtime-preset-heading'
            className='flex flex-col gap-3'
          >
            <div className='space-y-1'>
              <h3 id='runtime-preset-heading' className='text-sm font-semibold'>
                速度档位
              </h3>
              <p className='text-xs text-muted-foreground'>
                档位由后端内置，以下为该档位在各扫描能力上的真实并发与速率。
              </p>
            </div>

            <div
              role='radiogroup'
              aria-label='扫描速度档位'
              className='grid gap-3 sm:grid-cols-3'
            >
              {PRESET_ORDER.map((name) => {
                const meta = PRESET_META[name]
                const detail = presets.find((preset) => preset.name === name)
                const portScan = detail?.execution.port_scan
                const resolve = detail?.execution.resolve
                const Icon = meta.icon
                const active = form.defaultPreset === name

                return (
                  <button
                    key={name}
                    type='button'
                    role='radio'
                    aria-checked={active}
                    onClick={() => patch({ defaultPreset: name })}
                    className={cn(
                      'flex h-full flex-col rounded-lg border p-3 text-start transition-colors hover:bg-muted/50',
                      active && 'border-primary bg-primary/5 hover:bg-primary/5'
                    )}
                  >
                    <span className='flex items-center gap-2'>
                      <Icon
                        aria-hidden='true'
                        className='size-4 text-muted-foreground'
                      />
                      <span className='font-medium'>{meta.title}</span>
                      <span className='font-mono text-xs text-muted-foreground'>
                        {name}
                      </span>
                      {active ? (
                        <CheckIcon
                          aria-hidden='true'
                          className='ms-auto size-4 text-primary'
                        />
                      ) : null}
                    </span>
                    <span className='mt-1.5 block text-xs leading-relaxed text-muted-foreground'>
                      {meta.description}
                    </span>
                    <span className='mt-3 grid gap-1 border-t pt-2 text-xs text-muted-foreground'>
                      <span className='flex items-center justify-between gap-2'>
                        <span>端口扫描</span>
                        <span className='tabular-nums'>
                          并发 {formatRate(portScan?.concurrency)} · PPS{' '}
                          {formatRate(portScan?.pps)}
                        </span>
                      </span>
                      <span className='flex items-center justify-between gap-2'>
                        <span>域名解析</span>
                        <span className='tabular-nums'>
                          并发 {formatRate(resolve?.concurrency)} · QPS{' '}
                          {formatRate(resolve?.qps)}
                        </span>
                      </span>
                    </span>
                  </button>
                )
              })}
            </div>

            {form.defaultPreset === 'custom' ? (
              <p className='text-xs text-muted-foreground'>
                当前为自定义档位；选择上方任一档位后将切换为内置预设。
              </p>
            ) : null}
          </section>

          <section
            aria-labelledby='worker-profile-heading'
            className='flex flex-col gap-3'
          >
            <div className='flex flex-wrap items-start justify-between gap-2'>
              <div className='space-y-1'>
                <h3
                  id='worker-profile-heading'
                  className='text-sm font-semibold'
                >
                  运行资源档位
                </h3>
                <p className='text-xs text-muted-foreground'>
                  控制本机后台并发执行槽位，点击后立即生效并自动保存。
                </p>
              </div>
              {workersQuery.data ? (
                <Badge
                  variant={
                    workersQuery.data.profile === 'custom'
                      ? 'outline'
                      : 'default'
                  }
                >
                  当前：
                  {workersQuery.data.profile === 'custom'
                    ? '自定义'
                    : (WORKER_PROFILE_META[
                        workersQuery.data.profile as WorkerProfileId
                      ]?.title ?? workersQuery.data.profile)}
                </Badge>
              ) : null}
            </div>

            {workersQuery.isError ? (
              <p className='text-xs text-destructive'>
                {getErrorMessage(
                  workersQuery.error,
                  '资源档位暂时不可用（请确认后端支持 /settings/workers）'
                )}
              </p>
            ) : workersQuery.isLoading ? (
              <p className='text-xs text-muted-foreground'>正在读取资源档位…</p>
            ) : (
              <>
                <div
                  role='radiogroup'
                  aria-label='运行资源档位'
                  className='grid gap-3 sm:grid-cols-3'
                >
                  {WORKER_PROFILE_ORDER.map((profileId) => {
                    const meta = WORKER_PROFILE_META[profileId]
                    const profile = workersQuery.data?.profiles?.find(
                      (item) => item.id === profileId
                    )
                    const caps =
                      profile?.capabilities ??
                      workersQuery.data?.capabilities ??
                      {}
                    const active = workersQuery.data?.profile === profileId
                    const applying = workersSaving === profileId
                    const Icon = meta.icon
                    const totalSlots = Object.values(caps).reduce(
                      (sum, value) =>
                        sum + (typeof value === 'number' ? value : 0),
                      0
                    )

                    return (
                      <button
                        key={profileId}
                        type='button'
                        role='radio'
                        aria-checked={active}
                        disabled={Boolean(workersSaving)}
                        onClick={() => void applyWorkerProfile(profileId)}
                        className={cn(
                          'flex h-full flex-col rounded-lg border p-3 text-start transition-colors hover:bg-muted/50 disabled:cursor-not-allowed disabled:opacity-60',
                          active &&
                            'border-primary bg-primary/5 hover:bg-primary/5'
                        )}
                      >
                        <span className='flex items-center gap-2'>
                          <Icon
                            aria-hidden='true'
                            className='size-4 text-muted-foreground'
                          />
                          <span className='font-medium'>{meta.title}</span>
                          {applying ? (
                            <LoaderCircleIcon
                              aria-hidden='true'
                              className='ms-auto size-4 animate-spin text-primary'
                            />
                          ) : active ? (
                            <CheckIcon
                              aria-hidden='true'
                              className='ms-auto size-4 text-primary'
                            />
                          ) : null}
                        </span>
                        <span className='mt-1.5 block text-xs leading-relaxed text-muted-foreground'>
                          {profile?.description ?? meta.fallbackDescription}
                        </span>
                        <span className='mt-3 grid gap-1 border-t pt-2 text-xs text-muted-foreground'>
                          <span className='flex items-center justify-between gap-2'>
                            <span>域名解析</span>
                            <span className='tabular-nums'>
                              {formatRate(caps.resolve)}
                            </span>
                          </span>
                          <span className='flex items-center justify-between gap-2'>
                            <span>HTTP 探测</span>
                            <span className='tabular-nums'>
                              {formatRate(caps.http_probe)}
                            </span>
                          </span>
                          <span className='flex items-center justify-between gap-2'>
                            <span>总槽位</span>
                            <span className='tabular-nums'>
                              {formatRate(totalSlots)}
                            </span>
                          </span>
                        </span>
                      </button>
                    )
                  })}
                </div>
                {workersQuery.data?.profile === 'custom' ? (
                  <p className='text-xs text-muted-foreground'>
                    当前为自定义配置；点击上方任一档位会立即切换并保存。
                  </p>
                ) : null}
              </>
            )}
          </section>

          <section
            aria-labelledby='http-auth-heading'
            className='flex flex-col gap-3 rounded-lg border p-4'
          >
            <div className='flex flex-wrap items-start justify-between gap-3'>
              <div className='space-y-1'>
                <h3
                  id='http-auth-heading'
                  className='flex items-center gap-2 text-sm font-semibold'
                >
                  <KeyRoundIcon aria-hidden='true' className='size-4' />
                  HTTP 认证门禁
                </h3>
                <p className='max-w-3xl text-xs leading-relaxed text-muted-foreground'>
                  开启后，浏览器访问控制台和未认证 REST 请求会先要求 HTTP Basic
                  认证；凭据使用当前控制台账号。Bearer API 与 MCP
                  请求不受影响。公网部署请同时启用 HTTPS。
                </p>
              </div>
              <div className='flex items-center gap-3'>
                <Badge
                  variant={httpAuthQuery.data?.enabled ? 'default' : 'outline'}
                >
                  {httpAuthQuery.data?.enabled ? '已开启' : '已关闭'}
                </Badge>
                <Switch
                  checked={httpAuthQuery.data?.enabled ?? false}
                  disabled={httpAuthQuery.isLoading || httpAuthSaving}
                  onCheckedChange={(checked) => {
                    if (checked) {
                      setHTTPAuthConfirmOpen(true)
                    } else {
                      void setHTTPAuth(false)
                    }
                  }}
                  aria-label='开启 HTTP 认证门禁'
                />
              </div>
            </div>
            {httpAuthQuery.isError ? (
              <p className='text-xs text-destructive'>
                {getErrorMessage(
                  httpAuthQuery.error,
                  'HTTP 认证设置暂时不可用'
                )}
              </p>
            ) : null}
          </section>

          <ConfirmDialog
            open={httpAuthConfirmOpen}
            onOpenChange={setHTTPAuthConfirmOpen}
            title='开启 HTTP 认证门禁'
            desc='开启后，浏览器访问控制台和未认证 REST 请求会先要求 HTTP Basic 认证。凭据为当前控制台账号，Bearer API 与 MCP 不受影响。确认开启？'
            confirmText='确认开启'
            isLoading={httpAuthSaving}
            handleConfirm={() => void setHTTPAuth(true)}
          />

          <section
            aria-labelledby='runtime-scope-heading'
            className='flex flex-col gap-3'
          >
            <div className='space-y-1'>
              <h3 id='runtime-scope-heading' className='text-sm font-semibold'>
                禁扫范围
              </h3>
              <p className='text-xs text-muted-foreground'>
                命中禁扫域名或 IP/CIDR 的目标会被跳过，每行一条。
              </p>
            </div>

            <div className='grid gap-4 md:grid-cols-2'>
              <div className='flex flex-col gap-1.5'>
                <Label htmlFor='runtime-blocked-domains'>禁扫域名</Label>
                <Textarea
                  id='runtime-blocked-domains'
                  rows={6}
                  value={form.blockedDomains}
                  onChange={(event) =>
                    patch({ blockedDomains: event.target.value })
                  }
                  placeholder={'example.com\ninternal.example.org'}
                  className='font-mono text-sm'
                />
              </div>
              <div className='flex flex-col gap-1.5'>
                <Label htmlFor='runtime-blocked-cidrs'>禁扫 IP / CIDR</Label>
                <Textarea
                  id='runtime-blocked-cidrs'
                  rows={6}
                  value={form.blockedCidrs}
                  onChange={(event) =>
                    patch({ blockedCidrs: event.target.value })
                  }
                  placeholder={'10.0.0.0/8\n192.168.1.1'}
                  className='font-mono text-sm'
                />
              </div>
            </div>
          </section>
        </div>
      </QueryState>
    </SettingsSection>
  )
}
