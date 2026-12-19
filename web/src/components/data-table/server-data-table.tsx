import { type CSSProperties, useEffect, useRef, useState } from 'react'
import {
  type ColumnDef,
  type OnChangeFn,
  type PaginationState,
  type RowSelectionState,
  type VisibilityState,
  flexRender,
  getCoreRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { cn } from '@/lib/utils'
import {
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ErrorState } from '@/components/shared/error-state'
import { RefreshIndicator } from '@/components/shared/refresh-indicator'
import { DataTablePagination } from './pagination'
import {
  TABLE_DENSITY_STYLES,
  TABLE_ROW_HEIGHT,
  getSkeletonRowCount,
  type TableDensity,
} from './table-density'
import { TableSkeletonRows } from './table-loading'
import { useDelayedSkeleton } from './use-table-skeleton'

type ServerDataTableProps<TData> = {
  caption: string
  columns: ColumnDef<TData>[]
  data: TData[]
  total: number
  pagination: PaginationState
  onPaginationChange: OnChangeFn<PaginationState>
  pageSizes?: number[]
  isLoading?: boolean
  isFetching?: boolean
  error?: Error | null
  onRetry?: () => void
  emptyMessage?: string
  rowSelection?: RowSelectionState
  onRowSelectionChange?: OnChangeFn<RowSelectionState>
  getRowId?: (row: TData) => string
  toolbar?: React.ReactNode
  bulkActions?: React.ReactNode
  /** 行级 class（例如高亮运行中的阶段） */
  rowClassName?: (row: TData) => string | undefined
  /** 行密度：紧凑 / 默认 / 宽松；同时约束骨架行高，避免加载完成时跳动。 */
  density?: TableDensity
  /**
   * 首次加载骨架的显示延迟（毫秒）。快速请求不会闪烁骨架，但占位行仍会
   * 保留布局高度（透明），所以表格不会在数据到达时跳一下。
   */
  loadingDelay?: number
  className?: string
}

export function ServerDataTable<TData>({
  caption,
  columns,
  data,
  total,
  pagination,
  onPaginationChange,
  pageSizes,
  isLoading = false,
  isFetching = false,
  error,
  onRetry,
  emptyMessage = '暂无数据',
  rowSelection,
  onRowSelectionChange,
  getRowId,
  toolbar,
  bulkActions,
  rowClassName,
  density = 'default',
  loadingDelay,
  className,
}: ServerDataTableProps<TData>) {
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({})
  const sectionRef = useRef<HTMLElement | null>(null)
  const lastTotalRef = useRef(total)

  const showInitialLoading = isLoading && data.length === 0
  const skeletonVisible = useDelayedSkeleton(showInitialLoading, loadingDelay)
  const rowHeight = TABLE_ROW_HEIGHT[density]
  const densityStyles = TABLE_DENSITY_STYLES[density]
  const skeletonRowCount = getSkeletonRowCount({
    pageSize: pagination.pageSize,
  })

  // Keep the last meaningful total around so pagination and the summary never
  // flash "0" while a background request is in flight.
  useEffect(() => {
    if (total > 0) lastTotalRef.current = total
  }, [total])

  const displayTotal =
    total > 0
      ? total
      : showInitialLoading || isFetching
        ? lastTotalRef.current
        : total

  const pageCount = Math.max(1, Math.ceil(displayTotal / pagination.pageSize))
  // TanStack Table's controlled state is intentionally used for server pagination.
  // eslint-disable-next-line react-hooks/incompatible-library
  const table = useReactTable({
    data,
    columns,
    pageCount,
    state: {
      pagination,
      columnVisibility,
      rowSelection: rowSelection ?? {},
    },
    manualPagination: true,
    getCoreRowModel: getCoreRowModel(),
    getRowId,
    enableRowSelection: Boolean(onRowSelectionChange),
    onPaginationChange,
    onRowSelectionChange,
    onColumnVisibilityChange: setColumnVisibility,
  })

  const visibleColumns = table.getVisibleLeafColumns()
  const visibleColumnCount = visibleColumns.length
  const hasData = data.length > 0

  return (
    <section
      ref={sectionRef}
      className={cn('flex flex-col gap-4', className)}
      aria-busy={isFetching}
      data-density={density}
      style={{ '--table-row-height': `${rowHeight}px` } as CSSProperties}
    >
      {toolbar}
      {error ? (
        <ErrorState compact={hasData} error={error} onRetry={onRetry} />
      ) : null}
      {skeletonVisible ? (
        <span role='status' className='sr-only'>
          正在加载
        </span>
      ) : null}
      <div
        className='min-w-0 overflow-x-auto rounded-md border'
        role='region'
        aria-label={caption}
        tabIndex={0}
      >
        <Table>
          <TableCaption className='sr-only'>{caption}</TableCaption>
          <TableHeader className='bg-muted/40'>
            {table.getHeaderGroups().map((headerGroup) => (
              <TableRow key={headerGroup.id}>
                {headerGroup.headers.map((header) => (
                  <TableHead
                    key={header.id}
                    colSpan={header.colSpan}
                    scope='col'
                    className={cn(
                      densityStyles.header,
                      header.column.columnDef.meta?.className,
                      header.column.columnDef.meta?.thClassName
                    )}
                  >
                    {header.isPlaceholder
                      ? null
                      : flexRender(
                          header.column.columnDef.header,
                          header.getContext()
                        )}
                  </TableHead>
                ))}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody>
            {showInitialLoading ? (
              <TableSkeletonRows
                columnCount={visibleColumnCount}
                rowCount={skeletonRowCount}
                density={density}
                visible={skeletonVisible}
                cellClassName={(columnIndex) =>
                  cn(
                    visibleColumns[columnIndex]?.columnDef.meta?.className,
                    visibleColumns[columnIndex]?.columnDef.meta?.tdClassName
                  )
                }
              />
            ) : null}
            {!showInitialLoading && table.getRowModel().rows.length
              ? table.getRowModel().rows.map((row) => (
                  <TableRow
                    key={row.id}
                    data-state={row.getIsSelected() ? 'selected' : undefined}
                    className={cn(
                      'h-[var(--table-row-height)]',
                      rowClassName?.(row.original)
                    )}
                  >
                    {row.getVisibleCells().map((cell) => (
                      <TableCell
                        key={cell.id}
                        className={cn(
                          densityStyles.cell,
                          cell.column.columnDef.meta?.className,
                          cell.column.columnDef.meta?.tdClassName
                        )}
                      >
                        {flexRender(
                          cell.column.columnDef.cell,
                          cell.getContext()
                        )}
                      </TableCell>
                    ))}
                  </TableRow>
                ))
              : null}
            {!showInitialLoading && !table.getRowModel().rows.length ? (
              <TableRow>
                <TableCell
                  colSpan={Math.max(visibleColumnCount, 1)}
                  className='h-28 text-center text-muted-foreground'
                >
                  {emptyMessage}
                </TableCell>
              </TableRow>
            ) : null}
          </TableBody>
        </Table>
      </div>
      <div
        data-slot='table-footer'
        className='flex min-h-9 flex-wrap items-center justify-between gap-x-4 gap-y-2'
      >
        <p
          className='flex min-w-16 items-center gap-2 text-sm text-muted-foreground tabular-nums'
          aria-live='polite'
        >
          <span>共 {displayTotal.toLocaleString('zh-CN')} 条</span>
          <RefreshIndicator active={isFetching && !showInitialLoading} />
        </p>
        <DataTablePagination table={table} pageSizes={pageSizes} />
      </div>
      {bulkActions}
    </section>
  )
}
