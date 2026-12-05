import { useState } from 'react'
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
import { AlertCircle } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { DataTablePagination } from './pagination'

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
  className,
}: ServerDataTableProps<TData>) {
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({})
  const pageCount = Math.max(1, Math.ceil(total / pagination.pageSize))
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

  const visibleColumnCount = table.getVisibleLeafColumns().length
  const showInitialLoading = isLoading && data.length === 0

  return (
    <section
      className={cn('flex flex-col gap-4', className)}
      aria-busy={isFetching}
    >
      {toolbar}
      {error ? (
        <Alert variant='destructive'>
          <AlertCircle className='size-4' />
          <AlertTitle>数据加载失败</AlertTitle>
          <AlertDescription className='flex flex-wrap items-center justify-between gap-3'>
            <span>{error.message || '请检查网络连接后重试。'}</span>
            {onRetry ? (
              <Button
                type='button'
                variant='outline'
                size='sm'
                onClick={onRetry}
              >
                重试
              </Button>
            ) : null}
          </AlertDescription>
        </Alert>
      ) : null}
      <div
        className='overflow-x-auto rounded-md border'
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
            {showInitialLoading
              ? Array.from(
                  { length: Math.min(pagination.pageSize, 10) },
                  (_, rowIndex) => (
                    <TableRow key={`loading-${rowIndex}`}>
                      {table.getVisibleLeafColumns().map((column) => (
                        <TableCell key={column.id}>
                          <Skeleton className='h-4 w-full max-w-40' />
                        </TableCell>
                      ))}
                    </TableRow>
                  )
                )
              : null}
            {!showInitialLoading && table.getRowModel().rows.length
              ? table.getRowModel().rows.map((row) => (
                  <TableRow
                    key={row.id}
                    data-state={row.getIsSelected() ? 'selected' : undefined}
                    className={rowClassName?.(row.original)}
                  >
                    {row.getVisibleCells().map((cell) => (
                      <TableCell
                        key={cell.id}
                        className={cn(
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
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <p className='text-sm text-muted-foreground'>
          共 {total.toLocaleString('zh-CN')} 条
          {isFetching && !showInitialLoading ? ' · 正在刷新…' : ''}
        </p>
        <DataTablePagination table={table} pageSizes={pageSizes} />
      </div>
      {bulkActions}
    </section>
  )
}
