import { useEffect, useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import {
  fetchCancelScan,
  fetchDeleteScan,
  fetchPauseScan,
  fetchRestartScan,
  fetchResumeScan,
  fetchRetryScan,
} from '@/api'
import { Plus } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { invalidateAfterScanMutation } from '@/lib/query/query-invalidation'
import { useCapabilities } from '@/hooks/use-capabilities'
import { useConsoleCapabilities } from '@/hooks/use-console-capabilities'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { Main } from '@/components/layout/main'
import { LiveStatus, PageHeader } from '@/components/shared'
import { ScansBulkBar } from './components/scans-bulk-bar'
import { buildScanColumns } from './components/scans-columns'
import { ScansFilters } from './components/scans-filters'
import { ScansStatusTabs } from './components/scans-status-tabs'
import {
  useProjectOptions,
  useScanStatusCounts,
  useScansList,
  useStrategies,
} from './query'
import { useScopeLive } from './use-scope-live'
import {
  LIFECYCLE_LABELS,
  type ScanLifecycleAction,
  type ScanStatusTab,
  type ScansSearch,
} from './utils'

const route = getRouteApi('/_authenticated/scans/')

export function Scans() {
  const { canWrite } = useCapabilities()
  const navigate = route.useNavigate()
  const search = route.useSearch()

  const projectId = search.project_id ?? ''
  const status = search.status ?? ''
  const q = search.q ?? ''
  const strategy = search.strategy ?? ''
  const batchId = search.batch_id ?? ''
  const page = search.page ?? 1
  const pageSize = search.pageSize ?? 10
  const [autoRefresh, setAutoRefresh] = useState(true)
  const consoleCaps = useConsoleCapabilities()

  const params = useMemo<Api.Scan.ListScansParams>(
    () => ({
      project_id: projectId || undefined,
      status: status || undefined,
      search: q.trim() || undefined,
      strategy: strategy || undefined,
      batch_id: batchId || undefined,
      limit: pageSize,
      offset: (page - 1) * pageSize,
      with_total: true,
      ...(consoleCaps.compactScans ? { view: 'compact' as const } : {}),
    }),
    [
      projectId,
      status,
      q,
      strategy,
      batchId,
      page,
      pageSize,
      consoleCaps.compactScans,
    ]
  )

  const scopeLive = useScopeLive({
    projectId: projectId || undefined,
    enabled: autoRefresh,
  })
  const scansQuery = useScansList(params, autoRefresh, {
    live: scopeLive.isLive,
    enabled: consoleCaps.resolved,
  })
  const scans = useMemo(() => scansQuery.data?.items ?? [], [scansQuery.data])
  const total = scansQuery.data?.total ?? 0

  const {
    counts,
    isLoading: countsLoading,
    isError: countsError,
  } = useScanStatusCounts(projectId || undefined, autoRefresh, {
    live: scopeLive.isLive,
  })
  const projectsQuery = useProjectOptions()
  const strategiesQuery = useStrategies()

  const strategies = useMemo(
    () => strategiesQuery.data?.strategies ?? [],
    [strategiesQuery.data]
  )
  const strategyTitles = useMemo(() => {
    const map: Record<string, string> = {}
    for (const item of strategies) map[item.name] = item.title
    return map
  }, [strategies])

  const projects = useMemo(() => projectsQuery.data ?? [], [projectsQuery.data])
  const projectNames = useMemo(() => {
    const map: Record<string, string> = {}
    for (const project of projects) map[project.id] = project.name
    return map
  }, [projects])

  // ---- URL 状态 ----
  const setSearch = (
    patch: Partial<Omit<ScansSearch, 'status'>> & { status?: string }
  ) => {
    void navigate({
      to: '/scans',
      search: {
        project_id: projectId,
        q,
        strategy,
        batch_id: batchId,
        page,
        pageSize,
        ...patch,
        status: (patch.status ?? status) as Api.Scan.ScanStatus | '',
      },
      replace: true,
    })
  }

  // Deleting the last row on the last page leaves the URL pointing past the
  // new last page; clamp it back once the refreshed total arrives.
  useEffect(() => {
    if (!scansQuery.isSuccess) return
    const maxPage = Math.max(1, Math.ceil(total / pageSize))
    if (page > maxPage) {
      setSearch({ page: maxPage })
    }
    // setSearch is re-created per render; the primitives it closes over are
    // listed here instead of the function identity to avoid re-running.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, pageSize, total, scansQuery.isSuccess])

  const [rowSelection, setRowSelection] = useState<Record<string, boolean>>({})
  const selected = useMemo(
    () => scans.filter((scan) => rowSelection[scan.id]),
    [scans, rowSelection]
  )

  // ---- 行级生命周期 ----
  const queryClient = useQueryClient()
  const [pendingId, setPendingId] = useState<string | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Api.Scan.Scan | null>(null)
  const [deleting, setDeleting] = useState(false)

  async function handleLifecycle(
    scan: Api.Scan.Scan,
    action: ScanLifecycleAction
  ) {
    setPendingId(scan.id)
    try {
      const fn = {
        pause: fetchPauseScan,
        resume: fetchResumeScan,
        cancel: fetchCancelScan,
        retry: fetchRetryScan,
      }[action]
      await fn(scan.id)
      toast.success(`${LIFECYCLE_LABELS[action]}指令已发送`)
      await invalidateAfterScanMutation(queryClient)
    } catch (error) {
      toast.error(getErrorMessage(error, `${LIFECYCLE_LABELS[action]}失败`))
    } finally {
      setPendingId(null)
    }
  }

  async function handleRestart(scan: Api.Scan.Scan) {
    setPendingId(scan.id)
    try {
      const result = await fetchRestartScan(scan.id)
      const next = result.scan
      if (next?.seq) {
        toast.success('已创建新的扫描任务')
        await invalidateAfterScanMutation(queryClient)
        await navigate({
          to: '/scans/$scanId',
          params: { scanId: String(next.seq) },
          viewTransition: true,
        })
        return
      }
      toast.error('重新扫描没有返回任务，请检查目标是否有效')
    } catch (error) {
      toast.error(getErrorMessage(error, '重新扫描失败'))
    } finally {
      setPendingId(null)
    }
  }

  async function handleDelete() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await fetchDeleteScan(deleteTarget.id)
      toast.success('扫描记录已删除，已发现的资产保留')
      setDeleteTarget(null)
      await invalidateAfterScanMutation(queryClient)
    } catch (error) {
      toast.error(getErrorMessage(error, '删除扫描记录失败'))
    } finally {
      setDeleting(false)
    }
  }

  const columns = buildScanColumns({
    canWrite,
    pendingId,
    projectName: (id) => projectNames[id] ?? '—',
    strategyTitle: (pipeline) => strategyTitles[pipeline] ?? pipeline,
    onDetail: (scan) =>
      navigate({
        to: '/scans/$scanId',
        params: { scanId: String(scan.seq) },
        viewTransition: true,
      }),
    onLifecycle: (scan, action) => void handleLifecycle(scan, action),
    onRestart: (scan) => void handleRestart(scan),
    onDelete: (scan) => setDeleteTarget(scan),
  })

  const hasFilters = Boolean(projectId || status || q || strategy || batchId)

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='扫描任务'
        description='统一管理资产发现任务、执行进度与生命周期'
        actions={
          <div className='flex items-center gap-2'>
            {scopeLive.enabled || scopeLive.state !== 'disabled' ? (
              <LiveStatus
                state={scopeLive.state}
                lastSyncedAt={scopeLive.lastSyncedAt}
                onRetry={scopeLive.retry}
              />
            ) : null}
            {canWrite ? (
              <Button
                size='sm'
                onClick={() =>
                  void navigate({ to: '/scans/new', viewTransition: true })
                }
              >
                <Plus />
                新建任务
              </Button>
            ) : null}
          </div>
        }
      />

      <div className='flex flex-col gap-3'>
        <ScansFilters
          projects={projects}
          strategies={strategies}
          values={{ projectId, strategy, q, batchId, status }}
          autoRefresh={autoRefresh}
          isFetching={scansQuery.isFetching}
          onChange={(patch) =>
            setSearch({
              ...(patch as Partial<ScansSearch>),
              status: patch.status ?? status,
              page: 1,
            })
          }
          onAutoRefreshChange={setAutoRefresh}
          onReset={() =>
            setSearch({
              project_id: '',
              status: '',
              q: '',
              strategy: '',
              batch_id: '',
              page: 1,
            })
          }
          onRefresh={() => void scansQuery.refetch()}
        />

        <ScansStatusTabs
          value={status as ScanStatusTab}
          counts={counts}
          isLoading={countsLoading}
          isError={countsError}
          onChange={(next) => setSearch({ status: next, page: 1 })}
        />

        <ServerDataTable
          caption='扫描任务列表'
          columns={columns}
          data={scans}
          total={total}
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
          isLoading={scansQuery.isLoading}
          isFetching={scansQuery.isFetching}
          error={scansQuery.error instanceof Error ? scansQuery.error : null}
          onRetry={() => void scansQuery.refetch()}
          emptyMessage={
            hasFilters
              ? '当前筛选条件下没有匹配的扫描任务'
              : '还没有扫描任务，新建一个资产发现任务开始吧'
          }
          getRowId={(row) => row.id}
          rowSelection={rowSelection}
          onRowSelectionChange={setRowSelection}
          bulkActions={
            canWrite ? (
              <ScansBulkBar
                selected={selected}
                filteredCount={total}
                onClearSelection={() => setRowSelection({})}
                onRemoveSelected={(ids) =>
                  setRowSelection((prev) => {
                    const next = { ...prev }
                    for (const id of ids) delete next[id]
                    return next
                  })
                }
                onRetainSelection={(ids) =>
                  setRowSelection(
                    Object.fromEntries(ids.map((id) => [id, true]))
                  )
                }
              />
            ) : null
          }
        />
      </div>

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null)
        }}
        title='删除扫描记录'
        desc={
          deleteTarget
            ? `确认删除「${deleteTarget.name || `扫描 #${deleteTarget.seq}`}」？已发现的资产保留，扫描记录不可恢复。`
            : ''
        }
        confirmText='删除'
        destructive
        isLoading={deleting}
        handleConfirm={() => void handleDelete()}
      />
    </Main>
  )
}
