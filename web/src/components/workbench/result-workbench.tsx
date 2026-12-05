'use client'

import {
  type ColumnDef,
  type OnChangeFn,
  type PaginationState,
} from '@tanstack/react-table'
import { Button } from '@/components/ui/button'
import { ServerDataTable } from '@/components/data-table/server-data-table'

/**
 * ResultWorkbench —— 共享的“结果工作台”骨架。
 *
 * ServerDataTable 的薄 slot 包装：所有数据/分页状态完全受控（父层持有），
 * 列 schema 由调用方以 TanStack ColumnDef 提供，过滤器/导出/详情都以
 * slot 注入。只读视图（viewer）由父层用 capabilities 控制 actionsSlot
 * 的内容渲染；原始正文入口由调用方以 canViewBody 单独把关（仅
 * admin/system_admin），本组件不猜权限。
 *
 * 行级“详情”动作用一个真实的按钮渲染（键盘可达 + 明确的可访问
 * 名称），不依赖整行点击的鼠标路径。
 */
type ResultWorkbenchDetailContext<TData> = {
  /** 当前选中的行（来自 onRowClick），null = 未选择 */
  row?: TData | null
  open?: boolean
  /** 只读角色（viewer）：按钮由父层隐藏，组件本身不做业务判断 */
  canWrite: boolean
  /** 原始正文/diff 权限（admin/system_admin） */
  canViewBody: boolean
}

type ResultWorkbenchProps<TData> = {
  /** 表格的可访问名称（caption + 滚动区域 aria-label） */
  caption: string
  columns: ColumnDef<TData>[]
  /** 服务端当前页行集 */
  rows: TData[]
  total: number
  pagination: PaginationState
  onPaginationChange: OnChangeFn<PaginationState>
  isLoading?: boolean
  isFetching?: boolean
  error?: Error | null
  onRetry?: () => void
  emptyMessage?: string
  /** 行详情入口：提供后渲染尾列“详情”按钮（可访问名称含行 id）并触发 */
  onRowClick?: (row: TData) => void
  /** 页级动作区（新建/全局写/导出…），通常与 capabilities 联动 */
  actionsSlot?: React.ReactNode
  /** 过滤工具栏（FilterBar/输入/下拉），渲染在表格上方 */
  filtersSlot?: React.ReactNode
  /** 详情内容（DetailSheet/Dialog 等），由父层控制开合 */
  detailSlot?: React.ReactNode
  detailContext?: ResultWorkbenchDetailContext<TData>
  getRowId?: (row: TData) => string
  pageSizes?: number[]
  className?: string
}

export function ResultWorkbench<TData>({
  caption,
  columns,
  rows,
  total,
  pagination,
  onPaginationChange,
  isLoading = false,
  isFetching = false,
  error,
  onRetry,
  emptyMessage = '暂无数据',
  onRowClick,
  actionsSlot,
  filtersSlot,
  detailSlot,
  detailContext,
  getRowId,
  pageSizes,
  className,
}: ResultWorkbenchProps<TData>) {
  const detailColumns = buildDetailColumns(
    columns,
    onRowClick,
    detailContext?.canViewBody ?? false
  )

  return (
    <>
      <ServerDataTable
        caption={caption}
        columns={detailColumns}
        data={rows}
        total={total}
        pagination={pagination}
        onPaginationChange={onPaginationChange}
        pageSizes={pageSizes}
        isLoading={isLoading}
        isFetching={isFetching}
        error={error}
        onRetry={onRetry}
        emptyMessage={emptyMessage}
        getRowId={getRowId}
        className={className}
        toolbar={
          <>
            {filtersSlot}
            {actionsSlot ? (
              <div className='flex flex-wrap items-center justify-end gap-2'>
                {actionsSlot}
              </div>
            ) : null}
          </>
        }
      />
      {detailSlot}
    </>
  )
}

/**
 * Appends the trailing 详情 column when onRowClick is provided; the same
 * schema drives both the read-only (viewer) and writable listings.
 */
function buildDetailColumns<TData>(
  columns: ColumnDef<TData>[],
  onRowClick: ((row: TData) => void) | undefined,
  canViewBody: boolean
): ColumnDef<TData>[] {
  if (!onRowClick) return columns
  const detailColumn: ColumnDef<TData> = {
    id: 'workbench-detail',
    header: () => <span className='sr-only'>详情操作</span>,
    enableSorting: false,
    enableHiding: false,
    cell: ({ row }) => (
      <div className='flex justify-end'>
        <Button
          type='button'
          variant='link'
          size='sm'
          className='h-8 px-1'
          onClick={() => onRowClick(row.original)}
        >
          {canViewBody ? '详情 / 正文' : '详情'}
        </Button>
      </div>
    ),
    meta: { className: 'w-24 text-right' },
  }
  return [...columns, detailColumn]
}
