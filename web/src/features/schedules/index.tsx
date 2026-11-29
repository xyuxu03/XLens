import { useEffect, useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import {
  fetchDeleteSchedule,
  fetchRunScheduleNow,
  fetchSetScheduleEnabled,
  queryKeys,
} from '@/api'
import { DatabaseIcon, PlusIcon, RotateCwIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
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
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { Main } from '@/components/layout/main'
import { PageHeader } from '@/components/shared'
import { MonitorAssetsSheet } from './components/monitor-assets-sheet'
import { ScheduleBulkBar } from './components/schedule-bulk-bar'
import { ScheduleChangesSheet } from './components/schedule-changes-sheet'
import { buildScheduleColumns } from './components/schedule-columns'
import { ScheduleFormDialog } from './components/schedule-form-dialog'
import {
  useSchedulePresets,
  useScheduleProjects,
  useSchedules,
  useScheduleStrategies,
} from './query'
import type { ScheduleTab, SchedulesSearch } from './utils'

const route = getRouteApi('/_authenticated/schedules/')
const ALL = '__all__'

export function Schedules() {
  const { canWrite } = useCapabilities()
  const navigate = route.useNavigate()
  const search = route.useSearch()
  const queryClient = useQueryClient()

  const tab = (search.tab ?? 'planning') as ScheduleTab
  const projectId = search.project_id ?? ''
  const q = search.q ?? ''
  const kind = search.kind ?? ''
  const status = search.status ?? ''
  const page = search.page ?? 1
  const pageSize = search.pageSize ?? 10

  const schedulesQuery = useSchedules()
  const projectsQuery = useScheduleProjects()
  const strategiesQuery = useScheduleStrategies()
  const presetsQuery = useSchedulePresets()

  const schedules = useMemo(
    () => schedulesQuery.data ?? [],
    [schedulesQuery.data]
  )
  const projects = useMemo(() => projectsQuery.data ?? [], [projectsQuery.data])
  const strategies = useMemo(
    () => strategiesQuery.data?.strategies ?? [],
    [strategiesQuery.data]
  )
  const presets = useMemo(
    () => presetsQuery.data?.presets ?? [],
    [presetsQuery.data]
  )
  const projectNames = useMemo(() => {
    const map: Record<string, string> = {}
    for (const project of projects) map[project.id] = project.name
    return map
  }, [projects])

  const setSearch = (patch: Partial<SchedulesSearch>) => {
    void navigate({
      to: '/schedules',
      search: {
        tab,
        project_id: projectId,
        q,
        kind,
        status,
        page,
        pageSize,
        ...patch,
      },
      replace: true,
    })
  }

  const [searchText, setSearchText] = useState(q)
  const [prevQ, setPrevQ] = useState(q)
  if (q !== prevQ) {
    setPrevQ(q)
    setSearchText(q)
  }

  useEffect(() => {
    if (searchText === q) return
    const timer = setTimeout(() => setSearch({ q: searchText, page: 1 }), 350)
    return () => clearTimeout(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [searchText, q])

  const [rowSelection, setRowSelection] = useState<Record<string, boolean>>({})
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Api.Schedule.Schedule | null>(null)
  const [deleteTarget, setDeleteTarget] =
    useState<Api.Schedule.Schedule | null>(null)
  const [changesTarget, setChangesTarget] =
    useState<Api.Schedule.Schedule | null>(null)
  const [monitorOpen, setMonitorOpen] = useState(false)
  const [toggleBusyId, setToggleBusyId] = useState<string | null>(null)
  const [runningId, setRunningId] = useState<string | null>(null)
  const [deleting, setDeleting] = useState(false)

  const filtered = useMemo(() => {
    const keyword = q.trim().toLowerCase()
    return schedules.filter((schedule) => {
      if (
        tab === 'monitor'
          ? schedule.kind !== 'monitor'
          : schedule.kind === 'monitor'
      )
        return false
      if (projectId && schedule.project_id !== projectId) return false
      if (kind && schedule.kind !== kind) return false
      if (status && String(schedule.enabled) !== status) return false
      if (!keyword) return true
      const text = `${schedule.name} ${schedule.strategy ?? ''} ${
        schedule.pipeline ?? ''
      } ${schedule.targets.join(' ')}`.toLowerCase()
      return text.includes(keyword)
    })
  }, [schedules, tab, projectId, kind, status, q])

  const pageCount = Math.max(1, Math.ceil(filtered.length / pageSize))
  const safePage = Math.min(page, pageCount)
  const paged = useMemo(
    () => filtered.slice((safePage - 1) * pageSize, safePage * pageSize),
    [filtered, safePage, pageSize]
  )
  const selected = useMemo(
    () => filtered.filter((schedule) => rowSelection[schedule.id]),
    [filtered, rowSelection]
  )

  const resetFilters = () =>
    setSearch({ project_id: '', q: '', kind: '', status: '', page: 1 })

  async function toggle(schedule: Api.Schedule.Schedule, enabled: boolean) {
    setToggleBusyId(schedule.id)
    try {
      await fetchSetScheduleEnabled(schedule.id, enabled)
      toast.success(enabled ? '已启用调度' : '已停用调度')
      await queryClient.invalidateQueries({ queryKey: queryKeys.schedules.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '切换调度状态失败'))
    } finally {
      setToggleBusyId(null)
    }
  }

  async function runNow(schedule: Api.Schedule.Schedule) {
    if (runningId) return
    setRunningId(schedule.id)
    try {
      const result = await fetchRunScheduleNow(schedule.id)
      toast.success('已触发扫描')
      await queryClient.invalidateQueries({ queryKey: queryKeys.schedules.all })
      if (result.last_scan_id) {
        await navigate({
          to: '/scans/$scanId',
          params: { scanId: result.last_scan_id },
        })
      }
    } catch (error) {
      toast.error(getErrorMessage(error, '触发扫描失败'))
    } finally {
      setRunningId(null)
    }
  }

  async function remove() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await fetchDeleteSchedule(deleteTarget.id)
      toast.success('调度已删除')
      setDeleteTarget(null)
      await queryClient.invalidateQueries({ queryKey: queryKeys.schedules.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '删除调度失败'))
    } finally {
      setDeleting(false)
    }
  }

  const columns = buildScheduleColumns({
    canWrite,
    projectName: (id) => projectNames[id] ?? id,
    toggleBusyId,
    runningId,
    onToggle: (schedule, enabled) => void toggle(schedule, enabled),
    onRun: (schedule) => void runNow(schedule),
    onEdit: (schedule) => {
      setEditing(schedule)
      setFormOpen(true)
    },
    onChanges: setChangesTarget,
    onDelete: setDeleteTarget,
  })

  const hasFilters = Boolean(projectId || q || kind || status)

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='计划与监控'
        description='按 Cron 周期自动执行扫描，持续监控资产变化'
        actions={
          <>
            {tab === 'monitor' ? (
              <Button
                type='button'
                variant='outline'
                size='sm'
                onClick={() => setMonitorOpen(true)}
              >
                <DatabaseIcon />
                新增资产
              </Button>
            ) : null}
            {canWrite ? (
              <Button
                type='button'
                size='sm'
                onClick={() => {
                  setEditing(null)
                  setFormOpen(true)
                }}
              >
                <PlusIcon />
                {tab === 'monitor' ? '新建监控' : '新建计划'}
              </Button>
            ) : null}
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() => void schedulesQuery.refetch()}
              disabled={schedulesQuery.isFetching}
            >
              <RotateCwIcon
                className={schedulesQuery.isFetching ? 'animate-spin' : ''}
              />
              刷新
            </Button>
          </>
        }
      />

      <div className='flex flex-col gap-3'>
        <Tabs
          value={tab}
          onValueChange={(next) =>
            setSearch({ tab: next as ScheduleTab, kind: '', page: 1 })
          }
        >
          <TabsList className='w-full justify-start'>
            <TabsTrigger value='planning' className='flex-none'>
              计划任务
            </TabsTrigger>
            <TabsTrigger value='monitor' className='flex-none'>
              资产持续监控
            </TabsTrigger>
          </TabsList>
        </Tabs>

        <div className='flex flex-wrap items-center gap-2'>
          <Select
            value={projectId || ALL}
            onValueChange={(value) =>
              setSearch({
                project_id: value === ALL ? '' : value,
                page: 1,
              })
            }
          >
            <SelectTrigger size='sm' className='w-44' aria-label='按项目筛选'>
              <SelectValue placeholder='全部项目' />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>全部项目</SelectItem>
              {projects.map((project) => (
                <SelectItem key={project.id} value={project.id}>
                  {project.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <Input
            value={searchText}
            onChange={(event) => setSearchText(event.target.value)}
            placeholder='搜索任务名 / 策略 / 目标'
            aria-label='搜索计划任务'
            className='h-9 w-full max-w-72'
          />

          {tab === 'planning' ? (
            <Select
              value={kind || ALL}
              onValueChange={(value) =>
                setSearch({ kind: value === ALL ? '' : value, page: 1 })
              }
            >
              <SelectTrigger
                size='sm'
                className='w-32'
                aria-label='按计划类型筛选'
              >
                <SelectValue placeholder='全部类型' />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>全部类型</SelectItem>
                <SelectItem value='cron'>周期任务</SelectItem>
                <SelectItem value='once'>单次任务</SelectItem>
              </SelectContent>
            </Select>
          ) : null}

          <Select
            value={status || ALL}
            onValueChange={(value) =>
              setSearch({ status: value === ALL ? '' : value, page: 1 })
            }
          >
            <SelectTrigger size='sm' className='w-32' aria-label='按状态筛选'>
              <SelectValue placeholder='全部状态' />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>全部状态</SelectItem>
              <SelectItem value='true'>启用</SelectItem>
              <SelectItem value='false'>停用</SelectItem>
            </SelectContent>
          </Select>

          {hasFilters ? (
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={resetFilters}
            >
              重置
            </Button>
          ) : null}
        </div>

        <ServerDataTable
          caption={tab === 'monitor' ? '资产持续监控列表' : '计划任务列表'}
          columns={columns}
          data={paged}
          total={filtered.length}
          pagination={{ pageIndex: safePage - 1, pageSize }}
          onPaginationChange={(updater) => {
            const next =
              typeof updater === 'function'
                ? updater({ pageIndex: safePage - 1, pageSize })
                : updater
            setSearch({
              page: Math.max(1, next.pageIndex + 1),
              pageSize: next.pageSize,
            })
          }}
          isLoading={schedulesQuery.isLoading}
          isFetching={schedulesQuery.isFetching}
          error={
            schedulesQuery.error instanceof Error ? schedulesQuery.error : null
          }
          onRetry={() => void schedulesQuery.refetch()}
          emptyMessage={
            hasFilters
              ? '当前筛选条件下没有匹配的调度'
              : tab === 'monitor'
                ? '还没有资产监控，新建一个持续监控任务'
                : '还没有计划任务，新建一个 Cron 扫描计划'
          }
          getRowId={(row) => row.id}
          rowSelection={canWrite ? rowSelection : undefined}
          onRowSelectionChange={canWrite ? setRowSelection : undefined}
          bulkActions={
            canWrite ? (
              <ScheduleBulkBar
                selected={selected}
                filteredCount={filtered.length}
                onClearSelection={() => setRowSelection({})}
              />
            ) : null
          }
        />
      </div>

      <ScheduleFormDialog
        open={formOpen}
        onOpenChange={(open) => {
          setFormOpen(open)
          if (!open) setEditing(null)
        }}
        schedule={editing}
        defaultKind={tab === 'monitor' ? 'monitor' : 'cron'}
        projects={projects}
        strategies={strategies}
        presets={presets}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null)
        }}
        title='删除调度'
        desc={
          deleteTarget
            ? `确认删除「${deleteTarget.name || `调度 #${deleteTarget.seq}`}」？该操作不可恢复。`
            : ''
        }
        confirmText='删除'
        destructive
        isLoading={deleting}
        handleConfirm={() => void remove()}
      />

      <ScheduleChangesSheet
        key={changesTarget?.id ?? 'changes-none'}
        schedule={changesTarget}
        onOpenChange={(open) => {
          if (!open) setChangesTarget(null)
        }}
      />

      <MonitorAssetsSheet open={monitorOpen} onOpenChange={setMonitorOpen} />
    </Main>
  )
}
