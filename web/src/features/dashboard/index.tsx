import { useMemo, useState } from 'react'
import { getRouteApi } from '@tanstack/react-router'
import {
  DatabaseIcon,
  PlayCircleIcon,
  RadarIcon,
  RotateCwIcon,
  ShieldAlertIcon,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Main } from '@/components/layout/main'
import { PageHeader, QueryState } from '@/components/shared'
import { useStrategies } from '@/features/scans/query'
import { AssetRiskChart } from './components/asset-risk-chart'
import { AssetTypeList } from './components/asset-type-list'
import { RecentScans } from './components/recent-scans'
import { ScanTrendChart } from './components/scan-trend-chart'
import { SeverityChart } from './components/severity-chart'
import { StatCards } from './components/stat-cards'
import { StatusCards } from './components/status-cards'
import { SystemHealth } from './components/system-health'
import { TechnologyChart } from './components/technology-chart'
import {
  useDashboardOverview,
  useDashboardProjects,
  useSystemHealth,
} from './query'
import { assetTabForType, sumValues, TREND_OPTIONS } from './utils'

const route = getRouteApi('/_authenticated/dashboard')
const ALL_PROJECTS = '__all__'

export function Dashboard() {
  const search = route.useSearch()
  const navigate = route.useNavigate()

  const projectId = search.project_id ?? ''
  const days = search.days === 30 ? 30 : 7

  const overviewQuery = useDashboardOverview(projectId || undefined, days)
  const healthQuery = useSystemHealth()
  const projectsQuery = useDashboardProjects()
  const strategiesQuery = useStrategies()
  const [isRefreshing, setIsRefreshing] = useState(false)
  const refreshAll = async () => {
    setIsRefreshing(true)
    try {
      await Promise.allSettled([overviewQuery.refetch(), healthQuery.refetch()])
    } finally {
      setIsRefreshing(false)
    }
  }

  const overview = overviewQuery.data
  const projects = useMemo(() => projectsQuery.data ?? [], [projectsQuery.data])
  const strategyTitles = useMemo(() => {
    const map: Record<string, string> = {}
    for (const item of strategiesQuery.data?.strategies ?? [])
      map[item.name] = item.title
    return map
  }, [strategiesQuery.data])

  const counts = overview?.asset_counts ?? {}
  const statusCounts = overview?.scan_status_counts ?? {}
  const severityCounts = overview?.severity_counts ?? {}
  const totalAssets = sumValues(counts)
  const scanTotal = sumValues(statusCounts)
  const totalVulns = counts.vulnerability ?? 0
  const runningScans = statusCounts.running ?? 0
  const criticalHigh =
    (severityCounts.critical ?? 0) + (severityCounts.high ?? 0)

  const setSearch = (patch: { project_id?: string; days?: number }) => {
    void navigate({
      to: '/dashboard',
      search: {
        project_id: projectId || undefined,
        days,
        ...patch,
      },
      replace: true,
    })
  }

  const drillScans = (status?: Api.Scan.ScanStatus) => {
    void navigate({
      to: '/scans',
      search: {
        status: status ?? '',
        project_id: projectId || undefined,
      },
    })
  }

  const drillAsset = (type: string, severity?: string) => {
    void navigate({
      to: '/assets',
      search: {
        tab: assetTabForType(type),
        project_id: projectId || undefined,
        severity: severity ?? '',
      },
    })
  }

  const openAssets = () => {
    void navigate({
      to: '/assets',
      search: { project_id: projectId || undefined },
    })
  }

  const stats = [
    {
      key: 'assets',
      label: '资产总量',
      value: totalAssets,
      icon: DatabaseIcon,
      className: 'text-info',
      onClick: openAssets,
    },
    {
      key: 'scans',
      label: '扫描任务',
      value: scanTotal,
      icon: RadarIcon,
      className: 'text-primary',
      onClick: () => drillScans(),
    },
    {
      key: 'vulnerabilities',
      label: '漏洞风险',
      value: totalVulns,
      icon: ShieldAlertIcon,
      className: 'text-destructive',
      hint: criticalHigh ? `严重+高危 ${criticalHigh}` : undefined,
      onClick: () => drillAsset('vulnerability'),
    },
    {
      key: 'running',
      label: '运行中任务',
      value: runningScans,
      icon: PlayCircleIcon,
      className: 'text-success',
      onClick: () => drillScans('running'),
    },
  ]

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='业务总览'
        description='资产、任务与漏洞风险实时概览'
        actions={
          <>
            <Select
              value={projectId || ALL_PROJECTS}
              onValueChange={(value) =>
                setSearch({
                  project_id: value === ALL_PROJECTS ? undefined : value,
                })
              }
            >
              <SelectTrigger size='sm' className='w-44' aria-label='按项目筛选'>
                <SelectValue placeholder='全部项目' />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL_PROJECTS}>全部项目</SelectItem>
                {projects.map((project) => (
                  <SelectItem key={project.id} value={project.id}>
                    {project.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>

            <Tabs
              value={String(days)}
              onValueChange={(value) => setSearch({ days: Number(value) })}
            >
              <TabsList>
                {TREND_OPTIONS.map((option) => (
                  <TabsTrigger
                    key={option.value}
                    value={String(option.value)}
                    className='flex-none'
                  >
                    {option.label}
                  </TabsTrigger>
                ))}
              </TabsList>
            </Tabs>

            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() => void refreshAll()}
              disabled={isRefreshing}
              aria-busy={isRefreshing}
              className='min-w-24'
            >
              <RotateCwIcon
                className={isRefreshing ? 'motion-safe:animate-spin' : ''}
              />
              刷新
            </Button>
          </>
        }
      />

      <QueryState
        isLoading={overviewQuery.isLoading}
        isError={overviewQuery.isError}
        error={overviewQuery.error}
        onRetry={() => void overviewQuery.refetch()}
      >
        <div className='flex flex-col gap-4'>
          <StatCards stats={stats} />

          <Card>
            <CardHeader>
              <CardTitle>趋势分析</CardTitle>
              <CardDescription>
                近 {days} 天资产、漏洞与任务每日变化
              </CardDescription>
            </CardHeader>
            <CardContent className='grid gap-6 lg:grid-cols-2'>
              <section className='min-w-0'>
                <h3 className='mb-1 text-sm font-medium'>资产 / 风险</h3>
                <AssetRiskChart data={overview?.asset_trend ?? []} />
              </section>
              <section className='min-w-0 lg:border-s lg:ps-6'>
                <h3 className='mb-1 text-sm font-medium'>任务趋势</h3>
                <ScanTrendChart data={overview?.scan_trend ?? []} />
              </section>
            </CardContent>
          </Card>

          <div className='grid gap-4 lg:grid-cols-3'>
            <div className='lg:col-span-2'>
              <RecentScans
                scans={overview?.recent_scans ?? []}
                strategyTitles={strategyTitles}
              />
            </div>
            <StatusCards counts={statusCounts} onSelect={drillScans} />
          </div>

          <Card>
            <CardHeader>
              <CardTitle>风险与资产洞察</CardTitle>
              <CardDescription>
                漏洞严重度、Web 指纹与资产类型分布
              </CardDescription>
            </CardHeader>
            <CardContent className='grid gap-6 lg:grid-cols-3'>
              <section className='min-w-0'>
                <h3 className='mb-1 text-sm font-medium'>漏洞严重度</h3>
                <SeverityChart
                  counts={severityCounts}
                  onSelect={(severity) => drillAsset('vulnerability', severity)}
                />
              </section>
              <section className='min-w-0 lg:border-s lg:ps-6'>
                <h3 className='mb-1 text-sm font-medium'>Web 指纹 TOP 5</h3>
                <TechnologyChart
                  data={overview?.technology_top5 ?? []}
                  onSelect={() => drillAsset('technology')}
                />
              </section>
              <section className='min-w-0 lg:border-s lg:ps-6'>
                <h3 className='mb-1 text-sm font-medium'>资产类型</h3>
                <AssetTypeList
                  counts={counts}
                  total={totalAssets}
                  onSelect={(type) => drillAsset(type)}
                />
              </section>
            </CardContent>
          </Card>

          <SystemHealth
            health={healthQuery.data}
            isLoading={healthQuery.isLoading}
          />
        </div>
      </QueryState>
    </Main>
  )
}
