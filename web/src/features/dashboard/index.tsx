import { lazy, Suspense, useCallback, useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { queryKeys } from '@/api'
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
import { LiveStatus, PageHeader, QueryState } from '@/components/shared'
import { useStrategies } from '@/features/scans/query'
import { useScopeLive } from '@/features/scans/use-scope-live'
import { AssetTypeList } from './components/asset-type-list'
import { ChartSkeleton } from './components/chart-skeleton'
import { RecentScans } from './components/recent-scans'
import { StatCards } from './components/stat-cards'
import { StatusCards } from './components/status-cards'
import { SystemHealthSection } from './components/system-health-section'
import { useDashboardOverview, useDashboardProjects } from './query'
import { assetTabForType, sumValues, TREND_OPTIONS } from './utils'

// Recharts 体积较大，按需加载；固定高度骨架避免 CLS
const AssetRiskChart = lazy(() =>
  import('./components/asset-risk-chart').then((module) => ({
    default: module.AssetRiskChart,
  }))
)
const ScanTrendChart = lazy(() =>
  import('./components/scan-trend-chart').then((module) => ({
    default: module.ScanTrendChart,
  }))
)
const SeverityChart = lazy(() =>
  import('./components/severity-chart').then((module) => ({
    default: module.SeverityChart,
  }))
)
const TechnologyChart = lazy(() =>
  import('./components/technology-chart').then((module) => ({
    default: module.TechnologyChart,
  }))
)

const route = getRouteApi('/_authenticated/dashboard')
const ALL_PROJECTS = '__all__'

export function Dashboard() {
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const queryClient = useQueryClient()

  const projectId = search.project_id ?? ''
  const days = search.days === 30 ? 30 : 7

  const scopeLive = useScopeLive({ projectId: projectId || undefined })
  const overviewQuery = useDashboardOverview(projectId || undefined, days, {
    live: scopeLive.isLive,
  })
  const projectsQuery = useDashboardProjects()
  const strategiesQuery = useStrategies()
  const [isRefreshing, setIsRefreshing] = useState(false)
  const refreshAll = async () => {
    setIsRefreshing(true)
    try {
      await Promise.allSettled([
        overviewQuery.refetch(),
        queryClient.invalidateQueries({ queryKey: queryKeys.system.health() }),
      ])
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

  // 稳定引用，避免轮询重渲染时打断 memo / lazy 图表
  const counts = useMemo(
    () => overview?.asset_counts ?? {},
    [overview?.asset_counts]
  )
  const statusCounts = useMemo(
    () => overview?.scan_status_counts ?? {},
    [overview?.scan_status_counts]
  )
  const severityCounts = useMemo(
    () => overview?.severity_counts ?? {},
    [overview?.severity_counts]
  )
  const assetTrend = useMemo(
    () => overview?.asset_trend ?? [],
    [overview?.asset_trend]
  )
  const scanTrend = useMemo(
    () => overview?.scan_trend ?? [],
    [overview?.scan_trend]
  )
  const technologyTop5 = useMemo(
    () => overview?.technology_top5 ?? [],
    [overview?.technology_top5]
  )
  const recentScans = useMemo(
    () => overview?.recent_scans ?? [],
    [overview?.recent_scans]
  )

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

  const drillScans = useCallback(
    (status?: Api.Scan.ScanStatus) => {
      void navigate({
        to: '/scans',
        search: {
          status: status ?? '',
          project_id: projectId || undefined,
        },
        viewTransition: true,
      })
    },
    [navigate, projectId]
  )

  const drillAsset = useCallback(
    (type: string, severity?: string) => {
      void navigate({
        to: '/assets',
        search: {
          tab: assetTabForType(type),
          project_id: projectId || undefined,
          severity: severity ?? '',
        },
        viewTransition: true,
      })
    },
    [navigate, projectId]
  )

  const openAssets = useCallback(() => {
    void navigate({
      to: '/assets',
      search: { project_id: projectId || undefined },
      viewTransition: true,
    })
  }, [navigate, projectId])

  const drillSeverity = useCallback(
    (severity: string) => drillAsset('vulnerability', severity),
    [drillAsset]
  )
  const drillTechnology = useCallback(
    () => drillAsset('technology'),
    [drillAsset]
  )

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
            {scopeLive.enabled || scopeLive.state !== 'disabled' ? (
              <LiveStatus
                state={scopeLive.state}
                lastSyncedAt={scopeLive.lastSyncedAt}
                onRetry={scopeLive.retry}
              />
            ) : null}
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
                <Suspense
                  fallback={
                    <ChartSkeleton height={260} label='资产风险图表加载中' />
                  }
                >
                  <AssetRiskChart data={assetTrend} />
                </Suspense>
              </section>
              <section className='min-w-0 lg:border-s lg:ps-6'>
                <h3 className='mb-1 text-sm font-medium'>任务趋势</h3>
                <Suspense
                  fallback={
                    <ChartSkeleton height={260} label='任务趋势图表加载中' />
                  }
                >
                  <ScanTrendChart data={scanTrend} />
                </Suspense>
              </section>
            </CardContent>
          </Card>

          <div className='grid gap-4 lg:grid-cols-3'>
            <div className='lg:col-span-2'>
              <RecentScans
                scans={recentScans}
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
                <Suspense
                  fallback={
                    <ChartSkeleton height={220} label='漏洞严重度图表加载中' />
                  }
                >
                  <SeverityChart
                    counts={severityCounts}
                    onSelect={drillSeverity}
                  />
                </Suspense>
              </section>
              <section className='min-w-0 lg:border-s lg:ps-6'>
                <h3 className='mb-1 text-sm font-medium'>Web 指纹 TOP 5</h3>
                <Suspense
                  fallback={
                    <ChartSkeleton height={220} label='Web 指纹图表加载中' />
                  }
                >
                  <TechnologyChart
                    data={technologyTop5}
                    onSelect={drillTechnology}
                  />
                </Suspense>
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

          <SystemHealthSection live={scopeLive.isLive} />
        </div>
      </QueryState>
    </Main>
  )
}
