type ChartSkeletonProps = {
  /** 固定高度，避免懒加载时产生布局抖动（CLS） */
  height?: number
  label?: string
}

/** Recharts 懒加载占位：固定高度 + 轻量柱状骨架 */
export function ChartSkeleton({
  height = 220,
  label = '图表加载中',
}: ChartSkeletonProps) {
  return (
    <div
      role='status'
      aria-label={label}
      aria-busy='true'
      className='flex w-full items-end justify-center gap-2 overflow-hidden rounded-md border border-dashed bg-muted/30 px-6 pb-6'
      style={{ height }}
    >
      <span className='sr-only'>{label}</span>
      <span className='h-1/3 w-3 animate-pulse rounded-t bg-muted-foreground/20' />
      <span className='h-2/3 w-3 animate-pulse rounded-t bg-muted-foreground/20' />
      <span className='h-1/2 w-3 animate-pulse rounded-t bg-muted-foreground/20' />
      <span className='h-4/5 w-3 animate-pulse rounded-t bg-muted-foreground/20' />
      <span className='h-2/5 w-3 animate-pulse rounded-t bg-muted-foreground/20' />
    </div>
  )
}
