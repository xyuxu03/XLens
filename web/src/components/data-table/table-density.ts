/**
 * Row density for server tables. The values must stay in sync with the
 * `--table-row-height` custom property applied by `ServerDataTable`, otherwise
 * the skeleton rows would no longer match the real rows and the table would
 * shift when data arrives (CLS).
 */
export type TableDensity = 'compact' | 'default' | 'comfortable'

export const TABLE_ROW_HEIGHT: Record<TableDensity, number> = {
  compact: 36,
  default: 44,
  comfortable: 52,
}

export const TABLE_HEADER_HEIGHT: Record<TableDensity, number> = {
  compact: 36,
  default: 40,
  comfortable: 44,
}

export const TABLE_DENSITY_STYLES: Record<
  TableDensity,
  { header: string; cell: string }
> = {
  compact: { header: 'h-9 px-2 text-xs', cell: 'px-2 py-1.5 text-xs' },
  default: { header: 'h-10 px-2 text-sm', cell: 'p-2 text-sm' },
  comfortable: { header: 'h-11 px-3 text-sm', cell: 'px-3 py-3 text-sm' },
}

/** Skeleton only appears if the request is still pending after this delay. */
export const SKELETON_SHOW_DELAY_MS = 120
/** Hard cap so a huge `pageSize` cannot mount an unbounded skeleton. */
export const MAX_SKELETON_ROWS = 100

/**
 * Pure calculation of how many skeleton rows to mount. Reserving the full
 * page (bounded by MAX_SKELETON_ROWS) keeps the loading table the same height
 * as the loaded page, so rows do not jump when data arrives (CLS).
 */
export function getSkeletonRowCount({
  pageSize,
}: {
  pageSize: number
  rowHeight?: number
  availableHeight?: number
  headerHeight?: number
}) {
  const rows = Number.isFinite(pageSize) ? Math.floor(pageSize) : 1
  return Math.min(Math.max(rows, 1), MAX_SKELETON_ROWS)
}
