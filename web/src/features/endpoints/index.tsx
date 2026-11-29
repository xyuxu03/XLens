import { useMemo, useState } from 'react'
import { getRouteApi } from '@tanstack/react-router'
import { fetchAllEndpoints } from '@/api'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { Main } from '@/components/layout/main'
import { PageHeader } from '@/components/shared'
import { buildCandidateColumns } from './components/candidate-columns'
import { CandidateDetailSheet } from './components/candidate-detail-sheet'
import { EndpointAIDialog } from './components/endpoint-ai-dialog'
import { buildEndpointColumns } from './components/endpoint-columns'
import { EndpointDetailSheet } from './components/endpoint-detail-sheet'
import {
  EndpointFilters,
  type EndpointFilterValues,
} from './components/endpoint-filters'
import {
  useAPIs,
  useEndpointCandidates,
  useEndpointProjects,
  useEndpointsList,
} from './query'
import {
  buildEndpointCurl,
  exportEndpointsCsv,
  type EndpointTab,
  type EndpointsSearch,
} from './utils'

const route = getRouteApi('/_authenticated/endpoints/')
const ALL_PROJECTS = '__all__'

export function Endpoints() {
  const navigate = route.useNavigate()
  const search = route.useSearch()

  const tab = (search.tab ?? 'endpoints') as EndpointTab
  const projectId = search.project_id ?? ''
  const q = search.q ?? ''
  const method = search.method ?? ''
  const source = search.source ?? ''
  const status = search.status ?? ''
  const auth = search.auth ?? ''
  const page = search.page ?? 1
  const pageSize = search.pageSize ?? 20

  const [endpointDetail, setEndpointDetail] =
    useState<Api.Endpoint.Endpoint | null>(null)
  const [candidateDetail, setCandidateDetail] =
    useState<Api.AI.EndpointCandidate | null>(null)
  const [aiOpen, setAiOpen] = useState(false)
  const [exporting, setExporting] = useState(false)

  const projectsQuery = useEndpointProjects()
  const projects = useMemo(() => projectsQuery.data ?? [], [projectsQuery.data])

  const statusNumber = Number(status)
  const statusFilter =
    Number.isFinite(statusNumber) && statusNumber >= 100
      ? statusNumber
      : undefined

  const endpointParams = useMemo<Api.Endpoint.EndpointQuery>(
    () => ({
      project_id: projectId || undefined,
      search: q.trim() || undefined,
      method: method || undefined,
      source: (source || undefined) as Api.Endpoint.EndpointSource | undefined,
      status: statusFilter,
      auth_required: auth === '' ? undefined : auth === 'true',
      limit: pageSize,
      offset: (page - 1) * pageSize,
    }),
    [projectId, q, method, source, statusFilter, auth, page, pageSize]
  )

  const endpointsQuery = useEndpointsList(endpointParams)
  const endpoints = useMemo(
    () => endpointsQuery.data?.items ?? [],
    [endpointsQuery.data]
  )
  const endpointTotal = endpointsQuery.data?.total ?? 0

  const apisQuery = useAPIs(projectId || undefined)
  const apis = useMemo(() => apisQuery.data ?? [], [apisQuery.data])

  const candidatesQuery = useEndpointCandidates({
    project_id: projectId || undefined,
    limit: pageSize,
    offset: (page - 1) * pageSize,
  })
  const candidates = useMemo(
    () => candidatesQuery.data?.items ?? [],
    [candidatesQuery.data]
  )
  const candidateTotal = candidatesQuery.data?.total ?? 0

  const setSearch = (patch: Partial<EndpointsSearch>) => {
    void navigate({
      to: '/endpoints',
      search: {
        tab,
        project_id: projectId,
        q,
        method,
        source,
        status,
        auth,
        page,
        pageSize,
        ...patch,
      },
      replace: true,
    })
  }

  const filterValues: EndpointFilterValues = {
    projectId,
    q,
    method,
    source,
    status,
    auth,
  }

  const resetFilters = () =>
    setSearch({
      project_id: '',
      q: '',
      method: '',
      source: '',
      status: '',
      auth: '',
      page: 1,
    })

  async function exportCsv() {
    setExporting(true)
    try {
      const all = await fetchAllEndpoints({
        ...endpointParams,
        limit: undefined,
        offset: undefined,
      })
      exportEndpointsCsv(all)
      toast.success(`已导出 ${all.length} 个端点`)
    } catch (error) {
      toast.error(getErrorMessage(error, '导出失败'))
    } finally {
      setExporting(false)
    }
  }

  const endpointColumns = buildEndpointColumns({
    onDetail: setEndpointDetail,
    onCopyCurl: (endpoint) => {
      void navigator.clipboard.writeText(buildEndpointCurl(endpoint))
      toast.success('cURL 已复制')
    },
  })
  const candidateColumns = buildCandidateColumns({
    onDetail: setCandidateDetail,
    onCopyCurl: (candidate) => {
      void navigator.clipboard.writeText(buildEndpointCurl(candidate))
      toast.success('cURL 已复制')
    },
  })

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='端点 / API'
        description='结构化梳理爬取端点、权威 API 清单与 AI 接口候选'
        actions={
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => setAiOpen(true)}
          >
            AI API 发现
          </Button>
        }
      />

      <Tabs
        value={tab}
        onValueChange={(next) =>
          setSearch({ tab: next as EndpointTab, page: 1 })
        }
        className='gap-3'
      >
        <TabsList className='h-auto w-full flex-wrap justify-start'>
          <TabsTrigger value='endpoints' className='h-8 flex-none'>
            端点
            <span className='font-mono text-xs text-muted-foreground tabular-nums'>
              {endpointTotal}
            </span>
          </TabsTrigger>
          <TabsTrigger value='apis' className='h-8 flex-none'>
            权威 API
            <span className='font-mono text-xs text-muted-foreground tabular-nums'>
              {apis.length}
            </span>
          </TabsTrigger>
          <TabsTrigger value='candidates' className='h-8 flex-none'>
            AI 候选
            <span className='font-mono text-xs text-muted-foreground tabular-nums'>
              {candidateTotal}
            </span>
          </TabsTrigger>
        </TabsList>

        <TabsContent value='endpoints' className='mt-0 flex flex-col gap-3'>
          <EndpointFilters
            projects={projects}
            values={filterValues}
            isFetching={endpointsQuery.isFetching}
            exporting={exporting}
            onChange={(patch) => setSearch({ ...patch, page: 1 })}
            onReset={resetFilters}
            onRefresh={() => void endpointsQuery.refetch()}
            onExport={() => void exportCsv()}
            onAI={() => setAiOpen(true)}
          />
          <ServerDataTable
            caption='端点 / API 列表'
            columns={endpointColumns}
            data={endpoints}
            total={endpointTotal}
            pagination={{ pageIndex: page - 1, pageSize }}
            onPaginationChange={(updater) => {
              const next =
                typeof updater === 'function'
                  ? updater({ pageIndex: page - 1, pageSize })
                  : updater
              setSearch({
                page: Math.max(1, next.pageIndex + 1),
                pageSize: next.pageSize,
              })
            }}
            pageSizes={[20, 50, 100]}
            isLoading={endpointsQuery.isLoading}
            isFetching={endpointsQuery.isFetching}
            error={
              endpointsQuery.error instanceof Error
                ? endpointsQuery.error
                : null
            }
            onRetry={() => void endpointsQuery.refetch()}
            emptyMessage='还没有结构化端点，运行 Web 扫描后端点会出现在这里'
            getRowId={(row) => row.id}
          />
        </TabsContent>

        <TabsContent value='apis' className='mt-0 flex flex-col gap-3'>
          <div className='flex flex-wrap items-center gap-2'>
            <Select
              value={projectId || ALL_PROJECTS}
              onValueChange={(value) =>
                setSearch({
                  project_id: value === ALL_PROJECTS ? '' : value,
                  page: 1,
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
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() => void apisQuery.refetch()}
              disabled={apisQuery.isFetching}
            >
              刷新
            </Button>
          </div>
          {apis.length ? (
            <ServerDataTable
              caption='权威 API 清单'
              columns={endpointColumns}
              data={apis}
              total={apis.length}
              pagination={{ pageIndex: 0, pageSize: Math.max(apis.length, 10) }}
              onPaginationChange={() => undefined}
              isLoading={apisQuery.isLoading}
              isFetching={apisQuery.isFetching}
              error={apisQuery.error instanceof Error ? apisQuery.error : null}
              onRetry={() => void apisQuery.refetch()}
              emptyMessage='暂无权威 API 清单'
              getRowId={(row) => row.id}
            />
          ) : (
            <div className='rounded-lg border py-16 text-center text-sm text-muted-foreground'>
              {apisQuery.isLoading
                ? '正在加载权威 API 清单…'
                : '暂无权威 API 清单（需要 openapi / graphql 源）'}
            </div>
          )}
        </TabsContent>

        <TabsContent value='candidates' className='mt-0 flex flex-col gap-3'>
          <div className='flex flex-wrap items-center gap-2'>
            <Select
              value={projectId || ALL_PROJECTS}
              onValueChange={(value) =>
                setSearch({
                  project_id: value === ALL_PROJECTS ? '' : value,
                  page: 1,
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
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => setAiOpen(true)}
            >
              发起 AI 分析
            </Button>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() => void candidatesQuery.refetch()}
              disabled={candidatesQuery.isFetching}
            >
              刷新
            </Button>
          </div>
          <ServerDataTable
            caption='AI 端点候选'
            columns={candidateColumns}
            data={candidates}
            total={candidateTotal}
            pagination={{ pageIndex: page - 1, pageSize }}
            onPaginationChange={(updater) => {
              const next =
                typeof updater === 'function'
                  ? updater({ pageIndex: page - 1, pageSize })
                  : updater
              setSearch({
                page: Math.max(1, next.pageIndex + 1),
                pageSize: next.pageSize,
              })
            }}
            pageSizes={[20, 50, 100]}
            isLoading={candidatesQuery.isLoading}
            isFetching={candidatesQuery.isFetching}
            error={
              candidatesQuery.error instanceof Error
                ? candidatesQuery.error
                : null
            }
            onRetry={() => void candidatesQuery.refetch()}
            emptyMessage='暂无 AI 接口候选，发起一次 AI API 发现后查看'
            getRowId={(row) => row.id}
          />
        </TabsContent>
      </Tabs>

      <EndpointDetailSheet
        key={endpointDetail?.id ?? 'endpoint-none'}
        endpoint={endpointDetail}
        onOpenChange={(open) => {
          if (!open) setEndpointDetail(null)
        }}
      />
      <CandidateDetailSheet
        key={candidateDetail?.id ?? 'candidate-none'}
        candidate={candidateDetail}
        onOpenChange={(open) => {
          if (!open) setCandidateDetail(null)
        }}
      />
      <EndpointAIDialog
        open={aiOpen}
        onOpenChange={setAiOpen}
        projectId={projectId}
        projects={projects}
      />
    </Main>
  )
}
