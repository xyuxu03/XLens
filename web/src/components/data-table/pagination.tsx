import { type Table } from '@tanstack/react-table'
import {
  ChevronLeft,
  ChevronRight,
  ChevronsLeft,
  ChevronsRight,
} from 'lucide-react'
import { cn, getPageNumbers } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

type DataTablePaginationProps<TData> = {
  table: Table<TData>
  className?: string
  pageSizes?: number[]
}

export function DataTablePagination<TData>({
  table,
  className,
  pageSizes = [10, 20, 30, 40, 50],
}: DataTablePaginationProps<TData>) {
  const currentPage = table.getState().pagination.pageIndex + 1
  const totalPages = Math.max(table.getPageCount(), 1)
  const pageNumbers = getPageNumbers(currentPage, totalPages)

  return (
    <div
      data-slot='table-pagination'
      className={cn(
        // A stable minimum height stops the footer from collapsing while a page
        // is loading (the summary briefly has no page buttons).
        'flex min-h-9 items-center justify-between gap-2 overflow-clip px-2',
        '@max-2xl/content:flex-col-reverse @max-2xl/content:gap-3',
        className
      )}
      style={{ overflowClipMargin: 1 }}
    >
      <div className='flex w-full items-center justify-between gap-2'>
        <div className='flex w-25 items-center justify-center text-sm font-medium tabular-nums sm:hidden'>
          第 {currentPage} / {totalPages} 页
        </div>
        <div className='flex items-center gap-2 @max-2xl/content:flex-row-reverse'>
          <Select
            value={`${table.getState().pagination.pageSize}`}
            onValueChange={(value) => {
              table.setPageSize(Number(value))
            }}
          >
            <SelectTrigger className='h-8 w-17.5'>
              <SelectValue placeholder={table.getState().pagination.pageSize} />
            </SelectTrigger>
            <SelectContent side='top'>
              <SelectGroup>
                {pageSizes.map((pageSize) => (
                  <SelectItem key={pageSize} value={`${pageSize}`}>
                    {pageSize}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
          <p className='hidden text-sm font-medium sm:block'>每页条数</p>
        </div>
      </div>

      <div className='flex flex-wrap items-center justify-between gap-2 sm:flex-nowrap sm:gap-6 lg:gap-8'>
        <div className='flex w-25 items-center justify-center text-sm font-medium tabular-nums @max-3xl/content:hidden'>
          第 {currentPage} / {totalPages} 页
        </div>
        <div className='flex items-center gap-1 sm:gap-2'>
          <Button
            variant='outline'
            className='size-8 p-0 @max-md/content:hidden'
            onClick={() => table.setPageIndex(0)}
            disabled={!table.getCanPreviousPage()}
          >
            <span className='sr-only'>第一页</span>
            <ChevronsLeft />
          </Button>
          <Button
            variant='outline'
            className='size-8 p-0'
            onClick={() => table.previousPage()}
            disabled={!table.getCanPreviousPage()}
          >
            <span className='sr-only'>上一页</span>
            <ChevronLeft />
          </Button>

          {/* Page number buttons collapse on phones; the prev/next controls and
              the "第 x / y 页" label keep the footer usable there. */}
          <div className='hidden items-center gap-1 sm:flex sm:gap-2'>
            {pageNumbers.map((pageNumber, index) => (
              <div key={`${pageNumber}-${index}`} className='flex items-center'>
                {pageNumber === '...' ? (
                  <span className='px-1 text-sm text-muted-foreground'>
                    ...
                  </span>
                ) : (
                  <Button
                    variant={currentPage === pageNumber ? 'default' : 'outline'}
                    className='h-8 min-w-8 px-2 tabular-nums'
                    onClick={() =>
                      table.setPageIndex((pageNumber as number) - 1)
                    }
                  >
                    <span className='sr-only'>第 {pageNumber} 页</span>
                    {pageNumber}
                  </Button>
                )}
              </div>
            ))}
          </div>

          <Button
            variant='outline'
            className='size-8 p-0'
            onClick={() => table.nextPage()}
            disabled={!table.getCanNextPage()}
          >
            <span className='sr-only'>下一页</span>
            <ChevronRight />
          </Button>
          <Button
            variant='outline'
            className='size-8 p-0 @max-md/content:hidden'
            onClick={() => table.setPageIndex(table.getPageCount() - 1)}
            disabled={!table.getCanNextPage()}
          >
            <span className='sr-only'>最后一页</span>
            <ChevronsRight />
          </Button>
        </div>
      </div>
    </div>
  )
}
