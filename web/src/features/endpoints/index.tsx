import { useMemo, useState } from 'react'
import { getRouteApi } from '@tanstack/react-router'
import { fetchAllEndpoints } from '@/api'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { Main } from '@/components/layout/main'
import { PageHeader } from '@/components/shared'
import { buildEndpointColumns } from './components/endpoint-columns'
import { EndpointDetailSheet } from './components/endpoint-detail-sheet'
import {
  EndpointFilters,
  type EndpointFilterValues,
} from './components/endpoint-filters'
import { useEndpointProjects, useEndpointsList } from './query'
import {
  buildEndpointCurl,
  exportEndpointsCsv,
  type EndpointsSearch,
} from './utils'

const route = getRouteApi('/_authenticated/endpoints/')

export function Endpoints() {
  const navigate = route.useNavigate()
  const search = route.useSearch()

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

  const setSearch = (patch: Partial<EndpointsSearch>) => {
    void navigate({
      to: '/endpoints',
      search: {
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

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='端点 / API'
        description='结构化梳理爬取端点、OpenAPI / GraphQL 权威接口与参数'
      />

      <div className='flex flex-col gap-3'>
        <EndpointFilters
          projects={projects}
          values={filterValues}
          isFetching={endpointsQuery.isFetching}
          exporting={exporting}
          onChange={(patch) => setSearch({ ...patch, page: 1 })}
          onReset={resetFilters}
          onRefresh={() => void endpointsQuery.refetch()}
          onExport={() => void exportCsv()}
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
            endpointsQuery.error instanceof Error ? endpointsQuery.error : null
          }
          onRetry={() => void endpointsQuery.refetch()}
          emptyMessage='还没有结构化端点，运行 Web 扫描后端点会出现在这里'
          getRowId={(row) => row.id}
        />
      </div>

      <EndpointDetailSheet
        key={endpointDetail?.id ?? 'endpoint-none'}
        endpoint={endpointDetail}
        onOpenChange={(open) => {
          if (!open) setEndpointDetail(null)
        }}
      />
    </Main>
  )
}
