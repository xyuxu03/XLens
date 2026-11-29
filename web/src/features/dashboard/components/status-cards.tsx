import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { StatusBadge } from '@/components/shared'
import { STATUS_ORDER } from '../utils'

type StatusCardsProps = {
  counts: Record<string, number>
  onSelect: (status: Api.Scan.ScanStatus) => void
}

/** 任务状态：8 个状态两列展示，点击进入对应筛选 */
export function StatusCards({ counts, onSelect }: StatusCardsProps) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>任务状态</CardTitle>
        <CardDescription>点击查看对应状态的任务</CardDescription>
      </CardHeader>
      <CardContent className='grid grid-cols-1 gap-1 sm:grid-cols-2'>
        {STATUS_ORDER.map((status) => (
          <button
            key={status}
            type='button'
            onClick={() => onSelect(status)}
            className='flex items-center justify-between gap-2 rounded-md px-2 py-1.5 text-start transition-colors hover:bg-muted/60'
            aria-label={`查看 ${status} 状态的任务`}
          >
            <StatusBadge status={status} />
            <span className='font-mono text-sm font-semibold tabular-nums'>
              {(counts[status] ?? 0).toLocaleString('zh-CN')}
            </span>
          </button>
        ))}
      </CardContent>
    </Card>
  )
}
