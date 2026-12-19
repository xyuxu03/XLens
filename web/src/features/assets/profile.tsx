import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { fetchGetProfile, queryKeys } from '@/api'
import {
  ArrowLeftIcon,
  BoxesIcon,
  GlobeIcon,
  LayersIcon,
  ShieldAlertIcon,
} from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Main } from '@/components/layout/main'
import { PageHeader, QueryState } from '@/components/shared'

const route = getRouteApi('/_authenticated/assets/profile')

const KIND_LABELS: Record<Api.Meta.ProfileKind, string> = {
  domain: '域名',
  ip: 'IP',
  cidr: 'C 段',
  webapp: 'Web 应用',
  service: '服务',
}

const SECTIONS: Array<{
  key: keyof Api.Meta.Profile
  label: string
}> = [
  { key: 'subdomains', label: '子域名 / 域名' },
  { key: 'ips', label: 'IP' },
  { key: 'ports', label: '端口' },
  { key: 'services', label: '服务' },
  { key: 'urls', label: 'URL' },
  { key: 'webapps', label: 'Web 应用' },
  { key: 'technologies', label: '技术' },
  { key: 'certificates', label: '证书' },
  { key: 'asns', label: 'ASN' },
  { key: 'cdns', label: 'CDN' },
  { key: 'vulnerabilities', label: '漏洞' },
  { key: 'other', label: '其他' },
]

function assetSubtitle(asset: Api.Asset.Asset): string {
  if (!asset.attrs) return ''
  return Object.entries(asset.attrs)
    .slice(0, 3)
    .map(([key, value]) => `${key}: ${String(value)}`)
    .join(' · ')
}

/** 资产画像：按类别汇总一个目标在整个攻击面上的关联资产 */
export function AssetProfile() {
  const {
    kind = 'domain',
    subject = '',
    project_id: projectId = '',
  } = route.useSearch()
  const navigate = route.useNavigate()

  const profileQuery = useQuery({
    queryKey: queryKeys.meta.profile(kind, subject, projectId || undefined),
    queryFn: () => fetchGetProfile(kind, subject, projectId || undefined),
    enabled: Boolean(subject),
  })

  const profile = profileQuery.data
  const sections = useMemo(
    () =>
      SECTIONS.map((section) => ({
        ...section,
        items: (profile?.[section.key] as Api.Asset.Asset[] | undefined) ?? [],
      })).filter((section) => section.items.length > 0),
    [profile]
  )
  const totalItems = sections.reduce(
    (sum, section) => sum + section.items.length,
    0
  )

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title={subject || '资产画像'}
        description='按资产类别汇总该目标在整个攻击面上的关联信息'
        breadcrumbs={[
          { label: '资产中心', href: '/assets' },
          { label: '资产画像' },
        ]}
        actions={
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() =>
              void navigate({ to: '/assets', viewTransition: true })
            }
          >
            <ArrowLeftIcon />
            返回资产中心
          </Button>
        }
      />

      <div className='flex flex-wrap items-center gap-2'>
        <Badge variant='outline'>{KIND_LABELS[kind] ?? kind}</Badge>
        <span className='font-mono text-sm break-all text-muted-foreground'>
          {subject}
        </span>
      </div>

      <QueryState
        isLoading={profileQuery.isLoading}
        isError={profileQuery.isError}
        error={profileQuery.error}
        onRetry={() => void profileQuery.refetch()}
        isEmpty={!profileQuery.isLoading && sections.length === 0}
        emptyTitle='暂无画像数据'
        emptyDescription='该目标还没有被任何扫描任务采集到关联信息，完成一次扫描后再回来查看。'
      >
        <div className='grid items-start gap-4 sm:grid-cols-2 xl:grid-cols-3'>
          <Card className='sm:col-span-2 xl:col-span-3'>
            <CardContent className='grid grid-cols-2 gap-4 sm:grid-cols-4'>
              <Stat
                icon={LayersIcon}
                label='资产类别'
                value={sections.length}
                className='text-primary'
              />
              <Stat
                icon={BoxesIcon}
                label='关联条目'
                value={totalItems}
                className='text-info'
              />
              <Stat
                icon={GlobeIcon}
                label='Web 应用'
                value={profile?.webapps?.length ?? 0}
                className='text-success'
              />
              <Stat
                icon={ShieldAlertIcon}
                label='漏洞'
                value={profile?.vulnerabilities?.length ?? 0}
                className='text-destructive'
              />
            </CardContent>
          </Card>

          {sections.map((section) => (
            <Card key={section.key}>
              <CardHeader>
                <div className='flex items-center justify-between gap-2'>
                  <CardTitle className='text-base'>{section.label}</CardTitle>
                  <Badge variant='secondary' className='font-mono tabular-nums'>
                    {section.items.length}
                  </Badge>
                </div>
              </CardHeader>
              <CardContent className='max-h-64 overflow-y-auto'>
                <ul className='flex flex-col gap-2'>
                  {section.items.map((asset) => (
                    <li key={asset.id} className='min-w-0'>
                      <div
                        className={
                          section.key === 'vulnerabilities'
                            ? 'truncate font-mono text-sm text-destructive'
                            : 'truncate font-mono text-sm'
                        }
                        title={asset.value}
                      >
                        {asset.value}
                      </div>
                      {assetSubtitle(asset) ? (
                        <div
                          className='truncate text-xs text-muted-foreground'
                          title={assetSubtitle(asset)}
                        >
                          {assetSubtitle(asset)}
                        </div>
                      ) : null}
                    </li>
                  ))}
                </ul>
              </CardContent>
            </Card>
          ))}
        </div>
      </QueryState>
    </Main>
  )
}

function Stat({
  icon: Icon,
  label,
  value,
  className,
}: {
  icon: typeof LayersIcon
  label: string
  value: number
  className: string
}) {
  return (
    <div className='flex items-center gap-3'>
      <Icon aria-hidden='true' className={`size-6 shrink-0 ${className}`} />
      <div>
        <div className='text-xl leading-tight font-semibold tabular-nums'>
          {value.toLocaleString('zh-CN')}
        </div>
        <div className='text-xs text-muted-foreground'>{label}</div>
      </div>
    </div>
  )
}
