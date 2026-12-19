import { useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { queryKeys } from '@/api'
import { Download, Plus, RefreshCw } from 'lucide-react'
import { toast } from 'sonner'
import { useCapabilities } from '@/hooks/use-capabilities'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { Main } from '@/components/layout/main'
import { LiveStatus, PageHeader } from '@/components/shared'
import { useScopeLive } from '@/features/scans/use-scope-live'
import { ProjectsBulkBar } from './components/projects-bulk-bar'
import { buildProjectsColumns } from './components/projects-columns'
import { ProjectsCreateDialog } from './components/projects-create-dialog'
import { ProjectsDeleteDialog } from './components/projects-delete-dialog'
import { ProjectsScopeDialog } from './components/projects-scope-dialog'
import { useProjectScanTotals, useProjectsList, useProxyOptions } from './query'
import {
  ALL_GROUPS_VALUE,
  downloadCsv,
  projectScopeList,
  UNGROUPED_VALUE,
} from './utils'

const route = getRouteApi('/_authenticated/projects/')

type GroupOption = { value: string; label: string }

export function Projects() {
  const { canWrite } = useCapabilities()
  const navigate = route.useNavigate()
  const search = route.useSearch()
  const queryClient = useQueryClient()

  // URL search 是唯一状态源：q/group/page/pageSize
  const q = search.q ?? ''
  const groupFilter = search.group ?? ''
  const page = search.page ?? 1
  const pageSize = search.pageSize ?? 10

  const projectsQuery = useProjectsList()
  const projects = useMemo(() => projectsQuery.data ?? [], [projectsQuery.data])
  const { options: proxyOptions, defaultProxy } = useProxyOptions()

  // ---- 筛选（客户端） ----
  const groupOptions = useMemo<GroupOption[]>(() => {
    const groups = [
      ...new Set(
        projects
          .map((project) => project.group)
          .filter((value): value is string => !!value)
      ),
    ].sort((a, b) => a.localeCompare(b, 'zh-CN'))
    return [
      { value: ALL_GROUPS_VALUE, label: '全部项目' },
      { value: UNGROUPED_VALUE, label: '未分组' },
      ...groups.map((value) => ({ value, label: value })),
    ]
  }, [projects])

  const filtered = useMemo(() => {
    const kw = q.trim().toLowerCase()
    return projects.filter((project) => {
      if (groupFilter === UNGROUPED_VALUE) {
        if (project.group) return false
      } else if (groupFilter && project.group !== groupFilter) {
        return false
      }
      if (!kw) return true
      return (
        `${project.name} ${project.group ?? ''}`.toLowerCase().includes(kw) ||
        projectScopeList(project).some((entry) =>
          entry.toLowerCase().includes(kw)
        )
      )
    })
  }, [projects, q, groupFilter])

  // 一次聚合请求返回全部项目的任务数；筛选只影响展示，不触发额外请求。
  const projectIds = useMemo(
    () => projects.map((project) => project.id),
    [projects]
  )
  const scanTotalsQuery = useProjectScanTotals(projectIds)
  const { totals: scanTotals } = scanTotalsQuery
  const scopeLive = useScopeLive()

  // ---- 客户端分页 ----
  const pageCount = Math.max(1, Math.ceil(filtered.length / pageSize))
  const safePage = Math.min(page, pageCount)
  const paged = useMemo(
    () => filtered.slice((safePage - 1) * pageSize, safePage * pageSize),
    [filtered, safePage, pageSize]
  )

  const setPaging = (patch: {
    q?: string
    group?: string
    page?: number
    pageSize?: number
  }) => {
    navigate({
      to: '/projects',
      search: {
        q: patch.q ?? q,
        group: patch.group ?? groupFilter,
        page: patch.page ?? (patch.pageSize ? 1 : safePage),
        pageSize: patch.pageSize ?? pageSize,
      },
      replace: true,
    })
  }

  const proxyLabelFor = (project: Api.Project.Project) => {
    const proxyId = project.egress_policy?.proxy_id ?? ''
    if (proxyId === 'direct') return '直连'
    if (!proxyId)
      return defaultProxy?.url ? `默认 · ${defaultProxy.name}` : '直连'
    const found = proxyOptions.find((option) => option.value === proxyId)
    return found ? found.label : '未知代理'
  }

  // ---- 选择与对话框 ----
  const [rowSelection, setRowSelection] = useState<Record<string, boolean>>({})
  const [createOpen, setCreateOpen] = useState(false)
  const [scopeTarget, setScopeTarget] = useState<Api.Project.Project | null>(
    null
  )
  const [deleteTarget, setDeleteTarget] = useState<Api.Project.Project | null>(
    null
  )

  const selected = useMemo(
    () => projects.filter((project) => rowSelection[project.id]),
    [projects, rowSelection]
  )

  /** 导出当前选中行（无选中则导出当前筛选的全部行），单元格含 CSV · 公式转义 */
  const exportCsv = () => {
    if (!scanTotalsQuery.isSuccess || scanTotalsQuery.isError) {
      toast.error('任务统计暂不可用，请刷新统计后重试导出')
      void scanTotalsQuery.refetch()
      return
    }
    exportProjectsCsv(selected.length ? selected : filtered, scanTotals)
  }

  const columns = buildProjectsColumns({
    canWrite,
    scanTotals,
    scanStatsUnavailable: !scanTotalsQuery.isSuccess || scanTotalsQuery.isError,
    proxyLabel: proxyLabelFor,
    onScan: (project: Api.Project.Project) =>
      navigate({
        href: `/scans/new?project_id=${encodeURIComponent(project.id)}`,
        viewTransition: true,
      }),
    onEditScope: (project: Api.Project.Project) => setScopeTarget(project),
    onSettings: (project: Api.Project.Project) =>
      navigate({
        to: '/projects/$projectId',
        params: { projectId: String(project.seq) },
        search: { tab: 'config', settings: '1' },
        viewTransition: true,
      }),
    onMonitor: (project: Api.Project.Project) =>
      navigate({
        href: `/schedules?tab=monitor&project_id=${encodeURIComponent(project.id)}`,
        viewTransition: true,
      }),
    onDelete: (project: Api.Project.Project) => setDeleteTarget(project),
  })

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='项目管理'
        description='统一维护项目范围、扫描任务与出站策略'
        actions={
          <>
            {scopeLive.enabled || scopeLive.state !== 'disabled' ? (
              <LiveStatus
                state={scopeLive.state}
                lastSyncedAt={scopeLive.lastSyncedAt}
                onRetry={scopeLive.retry}
              />
            ) : null}
            <Button
              variant='outline'
              size='sm'
              onClick={() => exportCsv()}
              aria-label='导出 CSV'
            >
              <Download />
              导出
            </Button>
            <Button
              variant='ghost'
              size='sm'
              onClick={() =>
                queryClient.invalidateQueries({
                  queryKey: queryKeys.projects.all,
                })
              }
              disabled={projectsQuery.isFetching}
            >
              <RefreshCw
                className={projectsQuery.isFetching ? 'animate-spin' : ''}
              />
              刷新
            </Button>
            {canWrite && (
              <Button size='sm' onClick={() => setCreateOpen(true)}>
                <Plus />
                新建项目
              </Button>
            )}
          </>
        }
      />

      <div className='flex flex-col gap-3'>
        <div className='flex flex-wrap items-center gap-2'>
          <Input
            value={q}
            onChange={(event) => setPaging({ q: event.target.value, page: 1 })}
            placeholder='搜索名称 / 范围'
            aria-label='搜索项目'
            className='h-9 w-full max-w-64'
          />
          <Select
            value={groupFilter || ALL_GROUPS_VALUE}
            onValueChange={(value) =>
              setPaging({
                group: value === ALL_GROUPS_VALUE ? '' : value,
                page: 1,
              })
            }
          >
            <SelectTrigger size='sm' className='w-40' aria-label='按集团筛选'>
              <SelectValue placeholder='全部项目' />
            </SelectTrigger>
            <SelectContent>
              {groupOptions.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {(q || groupFilter) && (
            <Button
              variant='ghost'
              size='sm'
              className='h-8'
              onClick={() => setPaging({ q: '', group: '', page: 1 })}
            >
              重置
            </Button>
          )}
        </div>

        <ServerDataTable
          caption='项目列表'
          columns={columns}
          data={paged}
          total={filtered.length}
          pagination={{
            pageIndex: safePage - 1,
            pageSize,
          }}
          onPaginationChange={(updater) => {
            const next =
              typeof updater === 'function'
                ? updater({ pageIndex: safePage - 1, pageSize })
                : updater
            setPaging({
              page: Math.max(1, next.pageIndex + 1),
              pageSize: next.pageSize,
            })
          }}
          isLoading={projectsQuery.isLoading}
          isFetching={projectsQuery.isFetching}
          error={
            projectsQuery.error instanceof Error ? projectsQuery.error : null
          }
          onRetry={() => projectsQuery.refetch()}
          emptyMessage={
            q || groupFilter
              ? '当前筛选条件下没有匹配的项目'
              : '新建项目后即可按业务边界组织扫描任务'
          }
          getRowId={(row) => row.id}
          rowSelection={rowSelection}
          onRowSelectionChange={setRowSelection}
          bulkActions={
            canWrite ? (
              <ProjectsBulkBar
                selected={selected}
                filteredCount={filtered.length}
                onClearSelection={() => setRowSelection({})}
              />
            ) : null
          }
        />
      </div>

      {canWrite && createOpen && (
        <ProjectsCreateDialog onOpenChange={() => setCreateOpen(false)} />
      )}
      {scopeTarget && (
        <ProjectsScopeDialog
          project={scopeTarget}
          onOpenChange={() => setScopeTarget(null)}
        />
      )}
      {deleteTarget && (
        <ProjectsDeleteDialog
          project={deleteTarget}
          onOpenChange={() => setDeleteTarget(null)}
        />
      )}
    </Main>
  )
}

/** 导出当前筛选（或选中）的项目清单，单元格已做 CSV · 公式转义 */
function exportProjectsCsv(
  rows: Api.Project.Project[],
  scanTotals: Record<string, number>
) {
  const body = rows.map((project) => [
    project.seq,
    project.group ?? '',
    project.name,
    projectScopeList(project).join(' '),
    // Missing aggregate → blank cell instead of claiming zero tasks.
    scanTotals[project.id] ?? '',
  ])
  downloadCsv(`xlens-projects-${Date.now()}.csv`, [
    ['id', 'group', 'name', 'scope', 'scans'],
    ...body,
  ])
  toast.success(`已导出 ${rows.length} 个项目`)
}
