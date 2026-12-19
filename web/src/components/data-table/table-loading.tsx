import { cn } from '@/lib/utils'
import { Skeleton } from '@/components/ui/skeleton'
import { TableCell, TableRow } from '@/components/ui/table'
import { TABLE_DENSITY_STYLES, type TableDensity } from './table-density'

const SKELETON_BAR_WIDTHS = [
  'w-24',
  'w-32',
  'w-20',
  'w-28',
  'w-16',
  'w-36',
  'w-20',
  'w-24',
] as const

type TableSkeletonRowsProps = {
  columnCount: number
  rowCount: number
  density: TableDensity
  visible: boolean
  cellClassName?: (columnIndex: number) => string | undefined
}

/**
 * Skeleton rows rendered inside a real `<table>`. Each row uses the shared
 * `--table-row-height` so the placeholder matches the eventual data row.
 */
export function TableSkeletonRows({
  columnCount,
  rowCount,
  density,
  visible,
  cellClassName,
}: TableSkeletonRowsProps) {
  const densityStyles = TABLE_DENSITY_STYLES[density]

  return (
    <>
      {Array.from({ length: rowCount }, (_, rowIndex) => (
        <TableRow
          key={`table-skeleton-${rowIndex}`}
          data-slot='table-skeleton-row'
          aria-hidden={!visible}
          className={cn(
            'h-[var(--table-row-height)] border-b',
            !visible && 'opacity-0'
          )}
          style={{
            transition: 'opacity var(--motion-normal) var(--ease-standard)',
          }}
        >
          {Array.from({ length: columnCount }, (_, columnIndex) => (
            <TableCell
              key={`table-skeleton-cell-${rowIndex}-${columnIndex}`}
              className={cn(densityStyles.cell, cellClassName?.(columnIndex))}
            >
              {/* Same 32px content box as the row action buttons so the
                  placeholder row height matches the loaded row exactly. */}
              <div className='flex h-8 items-center'>
                <Skeleton
                  className={cn(
                    'h-4 max-w-full',
                    SKELETON_BAR_WIDTHS[
                      (rowIndex + columnIndex) % SKELETON_BAR_WIDTHS.length
                    ]
                  )}
                />
              </div>
            </TableCell>
          ))}
        </TableRow>
      ))}
    </>
  )
}
