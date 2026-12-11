import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { fetchListProjects, queryKeys } from '@/api'
import { PlusIcon } from 'lucide-react'
import { useCapabilities } from '@/hooks/use-capabilities'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { Main } from '@/components/layout/main'
import { PageHeader, FilterBar, type FilterChip } from '@/components/shared'
import { AssetsExportButton, ResultWorkbench } from '@/components/workbench'
import { usePageWatches, usePageWatchMutations } from './query'
import { buildWatchColumns } from './watch-columns'
import { WatchDetailSheet } from './watch-detail-sheet'
import { WatchFormDialog } from './watch-form-dialog'

type PageWatchesPageProps = {
  /** 路由集成后对接 ?project_id 搜索参数 */
  projectId?: string
}

/**
 * 页面 / JS 监控页（预留给路由 /_authenticated/page-watches）。
 *
 * 权限矩阵：
 *   - 监控列表/观测元数据所有角色可见（viewer 可读）
 *   - 写操作（CRUD/启停）admin/system_admin；viewer 被 read-only 中间件挡
 *   - 原始正文与 diff 只有 admin/system_admin：按钮隐藏 + 后端 403 兜底
 *   - 没有任何“立即抓取”入口 —— 抓取属于固定管线，避免第二条扫描链
 */
export function PageWatchesPage({ projectId }: PageWatchesPageProps) {
  const { canWrite } = useCapabilities()
  const canViewBody = canWrite // admin/system_admin；viewer 不见正文

  const projectsQuery = useQuery({
    queryKey: queryKeys.projects.list(),
    queryFn: fetchListProjects,
    staleTime: 60_000,
  })
  const projectOptions = (projectsQuery.data ?? []).map((project) => ({
    label: project.name,
    value: project.id,
  }))

  // 项目列表是异步加载的，挂载时 projectOptions 一定为空；因此不能用它
  // 初始化 state（否则空 project_id 会立刻发请求并显示 422 加载失败）。
  // 这里以“显式选择 → URL 锚点 → 列表首项”推导有效项目，列表到达后
  // 自动落到首项；未选中/没有项目时 usePageWatches 保持 disabled。
  const [selectedProjectId, setSelectedProjectId] = useState(projectId ?? '')
  const effectiveProjectId =
    selectedProjectId || projectId || projectOptions[0]?.value || ''
  const [page, setPage] = useState(0)
  const pageSize = 20

  const watchesParams: Api.PageWatch.WatchListParams = {
    project_id: effectiveProjectId,
    limit: pageSize,
    offset: page * pageSize,
  }
  const watchesQuery = usePageWatches(watchesParams)
  const pageData = Array.isArray(watchesQuery.data)
    ? { items: watchesQuery.data, total: watchesQuery.data.length }
    : (watchesQuery.data ?? { items: [], total: 0 })

  const mutations = usePageWatchMutations()
  const [formOpen, setFormOpen] = useState(false)
  const [editingWatch, setEditingWatch] = useState<Api.PageWatch.Watch | null>(
    null
  )
  const [deleteWatch, setDeleteWatch] = useState<Api.PageWatch.Watch | null>(
    null
  )
  const [detailWatch, setDetailWatch] = useState<Api.PageWatch.Watch | null>(
    null
  )

  const busyId =
    mutations.toggle.isPending && mutations.toggle.variables
      ? mutations.toggle.variables.id
      : null

  const columns = useMemo(
    () =>
      buildWatchColumns({
        canWrite,
        busyId,
        onToggle: (watch, enabled) =>
          mutations.toggle.mutate({
            id: watch.id,
            projectId: watch.project_id,
            enabled,
          }),
        onEdit: (watch) => {
          setEditingWatch(watch)
          setFormOpen(true)
        },
        onDelete: (watch) => setDeleteWatch(watch),
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [canWrite, busyId]
  )

  async function submitWatch(payload: {
    mode: 'create' | 'update'
    data: Api.PageWatch.CreateWatchRequest | Api.PageWatch.UpdateWatchRequest
  }) {
    const apiclient =
      payload.mode === 'create'
        ? mutations.create.mutateAsync(
            payload.data as Api.PageWatch.CreateWatchRequest
          )
        : editingWatch
          ? mutations.update.mutateAsync({
              id: editingWatch.id,
              projectId: editingWatch.project_id,
              data: payload.data as Api.PageWatch.UpdateWatchRequest,
            })
          : Promise.resolve(null)
    const done = await apiclient
    if (done) {
      setFormOpen(false)
      setEditingWatch(null)
    }
  }

  const chips: FilterChip[] = []
  const activeProject = projectOptions.find(
    (option) => option.value === effectiveProjectId
  )
  if (activeProject) {
    chips.push({
      id: 'project',
      label: `项目：${activeProject.label}`,
      onRemove: () => undefined,
    })
  }

  const emptyMessage = projectsQuery.isLoading
    ? '正在加载项目…'
    : projectsQuery.isSuccess && projectOptions.length === 0
      ? '暂无项目：请先创建项目后查看页面监控'
      : effectiveProjectId
        ? '当前项目暂无监控目标'
        : '请选择项目后查看监控'

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='页面监控'
        description='对外页面 / JS 资产的变更监控：状态码、正文哈希、相似度与历史观测；原始正文仅管理员可见。'
      />

      <ResultWorkbench
        caption='页面监控列表'
        columns={columns}
        rows={pageData.items}
        total={pageData.total}
        pagination={{ pageIndex: page, pageSize }}
        onPaginationChange={(updater) => {
          const next =
            typeof updater === 'function'
              ? updater({ pageIndex: page, pageSize })
              : updater
          setPage(next.pageIndex)
        }}
        isLoading={watchesQuery.isLoading}
        isFetching={watchesQuery.isFetching}
        error={watchesQuery.error}
        onRetry={() => void watchesQuery.refetch()}
        emptyMessage={emptyMessage}
        onRowClick={(watch) => setDetailWatch(watch)}
        filtersSlot={
          <FilterBar filters={[]}>
            <div className='flex flex-wrap items-center gap-3'>
              <div className='flex items-center gap-2'>
                <Label htmlFor='watch-project'>项目</Label>
                <Select
                  value={effectiveProjectId}
                  onValueChange={(value) => {
                    setSelectedProjectId(value)
                    setPage(0)
                  }}
                >
                  <SelectTrigger id='watch-project' className='h-9 w-44'>
                    <SelectValue placeholder='选择项目' />
                  </SelectTrigger>
                  <SelectContent>
                    {projectOptions.map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {option.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>
          </FilterBar>
        }
        actionsSlot={
          <>
            <AssetsExportButton
              params={{
                project_id: effectiveProjectId || undefined,
                type: ['url', 'webapp'],
              }}
              basename={`page-watches-${activeProject?.label ?? 'assets'}`}
              disabled={pageData.total === 0}
            />
            {canWrite && effectiveProjectId ? (
              <Button
                type='button'
                size='sm'
                onClick={() => {
                  setEditingWatch(null)
                  setFormOpen(true)
                }}
              >
                <PlusIcon aria-hidden='true' />
                新建监控
              </Button>
            ) : null}
          </>
        }
        detailSlot={
          <WatchDetailSheet
            watches={detailWatch}
            projectId={detailWatch?.project_id ?? effectiveProjectId}
            canViewBody={canViewBody}
            onOpenChange={(open) => {
              if (!open) setDetailWatch(null)
            }}
          />
        }
        detailContext={{ canWrite, canViewBody }}
      />

      <WatchFormDialog
        open={formOpen}
        onOpenChange={(open) => {
          setFormOpen(open)
          if (!open) setEditingWatch(null)
        }}
        watch={editingWatch}
        projectId={effectiveProjectId}
        onSubmit={(payload) => void submitWatch(payload)}
        saving={mutations.create.isPending || mutations.update.isPending}
      />

      <ConfirmDialog
        open={deleteWatch !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteWatch(null)
        }}
        title='删除监控'
        desc={
          deleteWatch
            ? `确定删除对「${deleteWatch.url}」的监控？关联的观测历史将一并删除，该操作不可撤销。`
            : ''
        }
        destructive
        confirmText='删除'
        isLoading={mutations.remove.isPending}
        handleConfirm={() => {
          if (!deleteWatch) return
          void mutations.remove
            .mutateAsync({
              id: deleteWatch.id,
              projectId: deleteWatch.project_id,
            })
            .then(() => setDeleteWatch(null))
        }}
      />
    </Main>
  )
}
