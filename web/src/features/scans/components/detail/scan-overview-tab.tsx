import {
  CableIcon,
  DatabaseIcon,
  GitForkIcon,
  GlobeIcon,
  Link2Icon,
  NetworkIcon,
  ServerIcon,
  ShieldAlertIcon,
  type LucideIcon,
} from 'lucide-react'
import { formatCount, formatDateTime, progressPercent } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { CopyableText } from '@/components/shared'
import {
  isKnownScanStatus,
  scanStatusMeta,
  scanTargetPreview,
  shortScanId,
  targetPreviewSummary,
} from '../../utils'

type ScanOverviewTabProps = {
  scan:
    | Api.Scan.ScanDetail
    | (Api.Scan.ScanSummaryHeader & {
        stages?: Api.Scan.Stage[]
        target_count?: number
        target_preview?: string[]
        targets?: string[]
      })
  summary?: Api.Scan.ScanSummary
  /** set when the summary request failed; suppresses fake zeros */
  summaryError?: unknown
  targets?: Api.Scan.TargetSetView
  /** optional authoritative target total supplied by the caller */
  targetsTotal?: number
  projectName: string
  /** human title of the scan's fixed discovery recipe (strategy) */
  strategyTitle?: string
}

type Metric = {
  label: string
  value: number | null
  icon: LucideIcon
  className: string
}

function buildMetrics(counts?: Record<string, number>): Metric[] {
  const n = (key: string) => (counts ? (counts[key] ?? 0) : null)
  const total = counts
    ? Object.values(counts).reduce((sum, value) => sum + value, 0)
    : null
  return [
    {
      label: '总资产',
      value: total,
      icon: DatabaseIcon,
      className: 'text-info',
    },
    {
      label: '站点',
      value: n('webapp'),
      icon: GlobeIcon,
      className: 'text-primary',
    },
    {
      label: '子域名',
      value: counts === undefined ? null : n('subdomain')! + n('domain')!,
      icon: GitForkIcon,
      className: 'text-primary',
    },
    {
      label: 'IP',
      value: n('ip'),
      icon: NetworkIcon,
      className: 'text-info',
    },
    {
      label: '端口',
      value: n('port'),
      icon: CableIcon,
      className: 'text-success',
    },
    {
      label: '服务',
      value: n('service'),
      icon: ServerIcon,
      className: 'text-success',
    },
    {
      label: 'URL / 端点',
      value: counts === undefined ? null : n('url')! + n('endpoint')!,
      icon: Link2Icon,
      className: 'text-warning',
    },
    {
      label: '漏洞',
      value: n('vulnerability'),
      icon: ShieldAlertIcon,
      className: 'text-destructive',
    },
  ]
}

const PROGRESS_FIELDS: Array<{
  key: keyof Api.Scan.ScanProgress
  label: string
}> = [
  { key: 'done', label: '已完成' },
  { key: 'failed', label: '失败' },
  { key: 'cancelled', label: '已取消' },
  { key: 'running', label: '进行中' },
  { key: 'leased', label: '租约中' },
  { key: 'queued', label: '待处理' },
]

/** 概览：执行进度 + 真实产出指标 + 资产类型分布 + 任务/执行详情 */
export function ScanOverviewTab({
  scan,
  summary,
  summaryError,
  targets,
  targetsTotal,
  projectName,
  strategyTitle,
}: ScanOverviewTabProps) {
  const summaryAvailable = Boolean(summary) && !summaryError
  const assetCounts = summaryAvailable ? summary?.asset_counts : undefined
  const metrics = buildMetrics(assetCounts)
  const totalAssets = metrics[0]?.value ?? null
  const typeEntries = Object.entries(assetCounts ?? {}).filter(
    ([, count]) => count > 0
  )
  const meta = scanStatusMeta(scan.status)
  const progress = scan.progress
  const totalJobs = progress?.total_jobs ?? 0
  const doneJobs = progress?.done ?? 0
  const activeTransition =
    isKnownScanStatus(scan.status) && meta.active && scan.status !== 'paused'
  // A live task with no persisted total yet is still being counted; do not
  // present it as a confident 0.
  const totalKnown = totalJobs > 0 || !activeTransition
  const percent = totalKnown ? progressPercent(doneJobs, totalJobs) : 0

  const loadedTargetsRaw =
    targets?.loaded ?? targets?.targets?.length ?? targets?.next_seq ?? 0
  const authoritativeTotal =
    targetsTotal ??
    (typeof targets?.target_set?.count === 'number'
      ? targets.target_set.count
      : undefined) ??
    (typeof scan.target_count === 'number' ? scan.target_count : undefined) ??
    (typeof targets?.total === 'number' ? targets.total : undefined)
  const loadedTargets =
    authoritativeTotal !== undefined &&
    authoritativeTotal >= 0 &&
    loadedTargetsRaw > authoritativeTotal
      ? authoritativeTotal
      : loadedTargetsRaw
  const targetCountLabel =
    authoritativeTotal !== undefined
      ? loadedTargets > 0 && loadedTargets < authoritativeTotal
        ? `共 ${formatCount(authoritativeTotal)} 个，已加载 ${formatCount(loadedTargets)} 个`
        : `共 ${formatCount(authoritativeTotal)} 个`
      : loadedTargets > 0
        ? `已加载 ${formatCount(loadedTargets)} 个`
        : '—'
  const preview = scan.target_preview?.length
    ? scan.target_preview
    : scanTargetPreview(scan, 3)
  const targetValues =
    preview.length > 0
      ? preview.slice(0, 3)
      : (targets?.targets ?? []).slice(0, 3).map((item) => item.value)
  const previewText = targetPreviewSummary(targetValues, authoritativeTotal, 3)

  return (
    <div className='grid gap-4 lg:grid-cols-3'>
      <div className='flex flex-col gap-4 lg:col-span-2'>
        <Card>
          <CardHeader>
            <CardTitle>任务进度</CardTitle>
            <CardDescription>
              {summaryAvailable && totalAssets !== null
                ? `作业执行进度与本次扫描产出，共 ${formatCount(totalAssets)} 个资产`
                : '作业执行进度；资产统计暂不可用'}
            </CardDescription>
          </CardHeader>
          <CardContent className='flex flex-col gap-5'>
            <div>
              <div className='mb-2 flex items-center justify-between text-sm text-muted-foreground'>
                <span>{totalKnown ? `${percent}%` : '统计中'}</span>
                <span className='font-mono tabular-nums'>
                  {totalKnown ? `${doneJobs}/${totalJobs}` : '统计中'}
                </span>
              </div>
              <div
                role='progressbar'
                aria-valuenow={totalKnown ? percent : undefined}
                aria-valuemin={0}
                aria-valuemax={100}
                aria-label='扫描进度'
                className='h-2 w-full overflow-hidden rounded-full bg-muted'
              >
                <div
                  className='h-full rounded-full bg-primary transition-all'
                  style={{ width: `${percent}%` }}
                />
              </div>
            </div>

            <div className='grid grid-cols-3 gap-3 border-t pt-4 sm:grid-cols-6'>
              {PROGRESS_FIELDS.map((field) => (
                <div key={field.key} className='min-w-0'>
                  <div className='font-mono text-sm leading-tight font-semibold tabular-nums'>
                    {progress && typeof progress[field.key] === 'number'
                      ? formatCount(progress[field.key])
                      : '—'}
                  </div>
                  <div className='truncate text-xs text-muted-foreground'>
                    {field.label}
                  </div>
                </div>
              ))}
            </div>

            <div className='grid grid-cols-2 gap-4 border-t pt-4 sm:grid-cols-4'>
              {metrics.map((metric) => {
                const Icon = metric.icon
                return (
                  <div key={metric.label} className='flex items-center gap-2.5'>
                    <Icon
                      aria-hidden='true'
                      className={`size-5 shrink-0 ${metric.className}`}
                    />
                    <div className='min-w-0'>
                      <div className='text-lg leading-tight font-semibold tabular-nums'>
                        {formatCount(metric.value)}
                      </div>
                      <div className='truncate text-xs text-muted-foreground'>
                        {metric.label}
                      </div>
                    </div>
                  </div>
                )
              })}
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>资产类型分布</CardTitle>
            <CardDescription>
              {summaryAvailable
                ? '仅展示本次扫描真实产出的类型'
                : '资产类型统计暂不可用'}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {!summaryAvailable ? (
              <p className='text-sm text-muted-foreground'>
                资产类型统计暂不可用
              </p>
            ) : typeEntries.length ? (
              <div className='flex flex-wrap gap-2'>
                {typeEntries.map(([type, count]) => (
                  <Badge key={type} variant='secondary' className='gap-1.5'>
                    <span className='font-mono text-xs'>{type}</span>
                    <span className='tabular-nums'>{formatCount(count)}</span>
                  </Badge>
                ))}
              </div>
            ) : (
              <p className='text-sm text-muted-foreground'>暂无资产数据</p>
            )}
          </CardContent>
        </Card>
      </div>

      <div className='flex flex-col gap-4'>
        <Card>
          <CardHeader>
            <CardTitle>任务详情</CardTitle>
          </CardHeader>
          <CardContent>
            <dl className='flex flex-col gap-3 text-sm'>
              <DetailRow label='任务 ID'>
                <span className='font-mono'>#{shortScanId(scan.id)}</span>
              </DetailRow>
              <DetailRow label='任务名称'>{scan.name || '—'}</DetailRow>
              <DetailRow label='所属项目'>{projectName}</DetailRow>
              <DetailRow label='任务类型'>
                {strategyTitle || scan.pipeline || '—'}
              </DetailRow>
              <DetailRow label='目标范围'>
                <span
                  className='font-mono text-xs break-all'
                  title={targetValues.join('\n')}
                >
                  {previewText}
                </span>
              </DetailRow>
              <DetailRow label='输入目标'>
                <span className='tabular-nums'>{targetCountLabel}</span>
              </DetailRow>
              <DetailRow label='创建时间'>
                {formatDateTime(scan.created_at)}
              </DetailRow>
              <DetailRow label='完成时间'>
                {scan.finished_at ? formatDateTime(scan.finished_at) : '—'}
              </DetailRow>
            </dl>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>执行状况</CardTitle>
          </CardHeader>
          <CardContent>
            <dl className='flex flex-col gap-3 text-sm'>
              <DetailRow label='当前状态'>
                <span>{meta.label}</span>
              </DetailRow>
              <DetailRow label='完成进度'>
                <span className='tabular-nums'>
                  {totalKnown ? `${doneJobs} / ${totalJobs}` : '统计中'}
                </span>
              </DetailRow>
              <DetailRow label='发现数量'>
                <span className='tabular-nums'>
                  {progress && typeof progress.findings === 'number'
                    ? formatCount(progress.findings)
                    : '—'}
                </span>
              </DetailRow>
              <DetailRow label='原始 ID'>
                <CopyableText
                  value={scan.id}
                  label='原始任务 ID'
                  className='font-mono text-xs'
                />
              </DetailRow>
              {scan.error ? (
                <DetailRow label='错误'>
                  <span className='break-words text-destructive'>
                    {scan.error}
                  </span>
                </DetailRow>
              ) : null}
            </dl>
            <p className='mt-3 border-t pt-3 text-xs text-muted-foreground'>
              {meta.hint}
            </p>
          </CardContent>
        </Card>
      </div>
    </div>
  )
}

function DetailRow({
  label,
  children,
}: {
  label: string
  children: React.ReactNode
}) {
  return (
    <div className='flex items-start justify-between gap-3'>
      <dt className='shrink-0 text-muted-foreground'>{label}</dt>
      <dd className='min-w-0 text-end'>{children}</dd>
    </div>
  )
}
