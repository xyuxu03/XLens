import { assetTypeLabel } from '../utils'

type AssetTypeListProps = {
  counts: Record<string, number>
  total: number
  onSelect: (type: string) => void
}

/** 资产类型分布：按数量倒序，点击下钻到资产中心 */
export function AssetTypeList({ counts, total, onSelect }: AssetTypeListProps) {
  const rows = Object.entries(counts)
    .filter(([, count]) => count > 0)
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .slice(0, 10)

  if (!rows.length) {
    return (
      <div className='flex h-[220px] items-center justify-center text-sm text-muted-foreground'>
        暂无资产数据
      </div>
    )
  }

  return (
    <ul className='flex h-[220px] flex-col justify-center gap-1.5 overflow-y-auto pe-1'>
      {rows.map(([type, count]) => {
        const percent = total ? Math.round((count / total) * 100) : 0
        return (
          <li key={type}>
            <button
              type='button'
              onClick={() => onSelect(type)}
              className='flex w-full items-center gap-2 rounded-md px-1.5 py-1 text-start transition-colors hover:bg-muted/60'
              aria-label={`查看 ${assetTypeLabel(type)} 资产`}
            >
              <span className='w-20 shrink-0 truncate text-xs text-muted-foreground'>
                {assetTypeLabel(type)}
              </span>
              <span
                role='progressbar'
                aria-valuenow={percent}
                aria-valuemin={0}
                aria-valuemax={100}
                aria-label={`${assetTypeLabel(type)} 占比`}
                className='h-1.5 flex-1 overflow-hidden rounded-full bg-muted'
              >
                <span
                  className='block h-full rounded-full bg-primary'
                  style={{ width: `${percent}%` }}
                />
              </span>
              <span className='w-10 shrink-0 text-end font-mono text-xs tabular-nums'>
                {count.toLocaleString('zh-CN')}
              </span>
            </button>
          </li>
        )
      })}
    </ul>
  )
}
