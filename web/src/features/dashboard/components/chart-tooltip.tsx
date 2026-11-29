type TooltipItem = {
  name?: string | number
  value?: string | number
  color?: string
}

type ChartTooltipProps = {
  active?: boolean
  payload?: TooltipItem[]
  label?: string | number
  labelFormatter?: (label: string) => string
}

/** Recharts 统一工具提示：明暗主题下都使用 popover 配色 */
export function ChartTooltip({ active, payload, label }: ChartTooltipProps) {
  if (!active || !payload?.length) return null

  return (
    <div className='min-w-32 rounded-md border bg-popover px-2.5 py-1.5 text-xs shadow-md'>
      {label !== undefined ? (
        <div className='mb-1 font-medium text-popover-foreground'>
          {String(label)}
        </div>
      ) : null}
      <div className='flex flex-col gap-0.5'>
        {payload.map((item, index) => (
          <div
            key={`${item.name ?? index}-${index}`}
            className='flex items-center gap-1.5'
          >
            <span
              className='size-2 shrink-0 rounded-full'
              style={{ backgroundColor: item.color }}
            />
            <span className='text-muted-foreground'>{item.name}</span>
            <span className='ms-auto font-mono text-popover-foreground tabular-nums'>
              {item.value}
            </span>
          </div>
        ))}
      </div>
    </div>
  )
}
