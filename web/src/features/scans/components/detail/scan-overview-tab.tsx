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
import { shortScanId, targetSummary } from '../../utils'

type ScanOverviewTabProps = {
  scan: Api.Scan.ScanDetail
  summary?: Api.Scan.ScanSummary
  targets?: Api.Scan.TargetSetView
  projectName: string
  /** human title of the scan's fixed discovery recipe (strategy) */
  strategyTitle?: string
}

type Metric = {
  label: string
  value: number
  icon: LucideIcon
  className: string
}

function buildMetrics(counts: Record<string, number>): Metric[] {
  const total = Object.values(counts).reduce((sum, value) => sum + value, 0)
  return [
    {
      label: '总资产',
      value: total,
      icon: DatabaseIcon,
      className: 'text-info',
    },
    {
      label: '站点',
      value: counts.webapp ?? 0,
      icon: GlobeIcon,
      className: 'text-primary',
    },
    {
      label: '子域名',
      value: (counts.subdomain ?? 0) + (counts.domain ?? 0),
      icon: GitForkIcon,
      className: 'text-primary',
    },
    {
      label: 'IP',
      value: counts.ip ?? 0,
      icon: NetworkIcon,
      className: 'text-info',
    },
    {
      label: '端口',
      value: counts.port ?? 0,
      icon: CableIcon,
      className: 'text-success',
    },
    {
      label: '服务',
      value: counts.service ?? 0,
      icon: ServerIcon,
      className: 'text-success',
    },
    {
      label: 'URL / 端点',
      value: (counts.url ?? 0) + (counts.endpoint ?? 0),
      icon: Link2Icon,
      className: 'text-warning',
    },
    {
      label: '漏洞',
      value: counts.vulnerability ?? 0,
      icon: ShieldAlertIcon,
      className: 'text-destructive',
    },
  ]
}

/** 概览：执行进度 + 真实产出指标 + 资产类型分布 + 任务/执行详情 */
export function ScanOverviewTab({
  scan,
  summary,
  targets,
  projectName,
  strategyTitle,
}: ScanOverviewTabProps) {
  const assetCounts = summary?.asset_counts ?? {}
  const metrics = buildMetrics(assetCounts)
  const totalAssets = metrics[0]?.value ?? 0
  const percent = progressPercent(
    scan.progress?.done ?? 0,
    scan.progress?.total_jobs ?? 0
  )
  const targetValues = (targets?.targets ?? []).map((item) => item.value)
  const typeEntries = Object.entries(assetCounts).filter(
    ([, count]) => count > 0
  )

  return (
    <div className='grid gap-4 lg:grid-cols-3'>
      <div className='flex flex-col gap-4 lg:col-span-2'>
        <Card>
          <CardHeader>
            <CardTitle>任务进度</CardTitle>
            <CardDescription>
              作业执行进度与本次扫描产出，共 {formatCount(totalAssets)} 个资产
            </CardDescription>
          </CardHeader>
          <CardContent className='flex flex-col gap-5'>
            <div>
              <div className='mb-2 flex items-center justify-between text-sm text-muted-foreground'>
                <span>{percent}%</span>
                <span className='font-mono tabular-nums'>
                  {scan.progress?.done ?? 0}/{scan.progress?.total_jobs ?? 0}
                </span>
              </div>
              <div
                role='progressbar'
                aria-valuenow={percent}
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

            <div className='grid grid-cols-2 gap-4 sm:grid-cols-4'>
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
            <CardDescription>仅展示本次扫描真实产出的类型</CardDescription>
          </CardHeader>
          <CardContent>
            {typeEntries.length ? (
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
                <span className='font-mono text-xs break-all'>
                  {targetSummary(targetValues, 3)}
                </span>
              </DetailRow>
              <DetailRow label='输入目标'>
                {targets?.targets?.length ?? 0} 个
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
              <DetailRow label='完成进度'>
                <span className='tabular-nums'>
                  {scan.progress?.done ?? 0} / {scan.progress?.total_jobs ?? 0}
                </span>
              </DetailRow>
              <DetailRow label='发现数量'>
                <span className='tabular-nums'>
                  {formatCount(scan.progress?.findings ?? 0)}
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
