import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { fetchListScansPaged, queryKeys } from '@/api'
import { Radar } from 'lucide-react'
import { useCapabilities } from '@/hooks/use-capabilities'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Main } from '@/components/layout/main'
import { PageHeader, QueryState } from '@/components/shared'
import { ProjectAssetsTab } from './components/detail/project-assets-tab'
import { ProjectConfigTab } from './components/detail/project-config-tab'
import { ProjectOverviewTab } from './components/detail/project-overview-tab'
import { ProjectScansTab } from './components/detail/project-scans-tab'
import { useProjectDetail, useProxyOptions } from './query'

const route = getRouteApi('/_authenticated/projects/$projectId')

type ProjectDetailTab = 'overview' | 'assets' | 'scans' | 'config'

export function ProjectDetail() {
  const { projectId } = route.useParams()
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const { canWrite } = useCapabilities()

  const projectQuery = useProjectDetail(projectId)
  const project = projectQuery.data ?? null
  // tab 保存在 URL：viewer 深链到 config 时强制回落到 overview
  const activeTab: ProjectDetailTab =
    !canWrite && (search.tab ?? 'overview') === 'config'
      ? 'overview'
      : (search.tab ?? 'overview')

  const setTab = (tab: string) =>
    navigate({
      to: '/projects/$projectId',
      params: { projectId },
      search: { tab: tab as ProjectDetailTab, settings: undefined },
      replace: true,
    })

  const { options: proxyOptions, defaultProxy } = useProxyOptions()

  const projectProxyLabel = useMemo(() => {
    if (!project) return '—'
    const proxyId = project.egress_policy?.proxy_id ?? ''
    if (proxyId === 'direct') return '直连'
    if (!proxyId)
      return defaultProxy?.url ? `默认 · ${defaultProxy.name}` : '直连'
    const found = proxyOptions.find((option) => option.value === proxyId)
    return found ? found.label : '未知代理'
  }, [project, proxyOptions, defaultProxy])

  // 精确统计：每个状态一个 limit=1 的 with_total 小请求，避免旧版 limit=100 截断
  const totalQuery = useProjectScanCount(projectId, undefined)
  const runningQuery = useProjectScanCount(projectId, 'running')
  const pendingQuery = useProjectScanCount(projectId, 'pending')
  const completedQuery = useProjectScanCount(projectId, 'completed')
  const statsLoading =
    totalQuery.isPending ||
    runningQuery.isPending ||
    pendingQuery.isPending ||
    completedQuery.isPending

  // 最近任务：后端列表按 created_at DESC 返回，取前 6 条即为最近创建
  const recentQuery = useQuery({
    queryKey: queryKeys.scans.list({
      project_id: projectId,
      limit: 6,
      recent: true,
    }),
    queryFn: () =>
      fetchListScansPaged({
        project_id: projectId,
        limit: 6,
        with_total: true,
      }),
    enabled: !!projectId && activeTab === 'overview',
  })
  const recentScans = useMemo(
    () => recentQuery.data?.items ?? [],
    [recentQuery.data]
  )

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title={project?.name ?? '项目详情'}
        breadcrumbs={[{ label: '项目管理' }, { label: project?.name ?? '…' }]}
        description={
          project
            ? `${project.group || '未分组'} · 项目 #${project.seq}`
            : '加载项目信息…'
        }
        actions={
          canWrite && project ? (
            <Button
              size='sm'
              onClick={() =>
                navigate({
                  href: `/scans/new?project_id=${encodeURIComponent(project.id)}`,
                })
              }
            >
              <Radar />
              发起扫描
            </Button>
          ) : null
        }
      />

      <QueryState
        isLoading={projectQuery.isLoading}
        isError={projectQuery.isError}
        error={projectQuery.error}
        onRetry={() => projectQuery.refetch()}
      >
        {project ? (
          <Tabs value={activeTab} onValueChange={(tab) => setTab(tab)}>
            <TabsList>
              <TabsTrigger value='overview'>概览</TabsTrigger>
              <TabsTrigger value='assets'>资产</TabsTrigger>
              <TabsTrigger value='scans'>扫描任务</TabsTrigger>
              {canWrite && <TabsTrigger value='config'>项目配置</TabsTrigger>}
            </TabsList>
            <TabsContent value='overview' className='mt-4'>
              <ProjectOverviewTab
                project={project}
                stats={{
                  total: totalQuery.data ?? 0,
                  running: (runningQuery.data ?? 0) + (pendingQuery.data ?? 0),
                  completed: completedQuery.data ?? 0,
                }}
                statsLoading={statsLoading}
                recentScans={recentScans}
                recentLoading={recentQuery.isPending}
                proxyLabel={projectProxyLabel}
                hasAuth={Boolean(project.config?.auth)}
              />
            </TabsContent>
            <TabsContent value='assets' className='mt-4'>
              <ProjectAssetsTab project={project} />
            </TabsContent>
            <TabsContent value='scans' className='mt-4'>
              <ProjectScansTab projectId={project.id} />
            </TabsContent>
            {canWrite && (
              <TabsContent value='config' className='mt-4'>
                <ProjectConfigTab
                  key={`${project.id}-${projectQuery.dataUpdatedAt}`}
                  projectId={project.id}
                  project={project}
                />
              </TabsContent>
            )}
          </Tabs>
        ) : null}
      </QueryState>
    </Main>
  )
}

/** 项目内指定状态（或不限状态）的任务总数 */
function useProjectScanCount(projectId: string, status?: Api.Scan.ScanStatus) {
  return useQuery({
    queryKey: queryKeys.scans.list({
      project_id: projectId,
      status,
      limit: 1,
      with_total: true,
    }),
    queryFn: () =>
      fetchListScansPaged({
        project_id: projectId,
        ...(status ? { status } : {}),
        limit: 1,
        with_total: true,
      }),
    enabled: !!projectId,
    select: (data) => data.total ?? data.items.length,
  })
}
