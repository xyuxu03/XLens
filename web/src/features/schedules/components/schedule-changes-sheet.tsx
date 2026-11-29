import { formatDateTime } from '@/lib/format'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { DetailSheet } from '@/components/shared'
import { useScheduleChanges } from '../query'
import { changeTypeMeta, type ChangeTone } from '../utils'

const TONE_CLASS: Record<ChangeTone, string> = {
  success: 'border-success/25 bg-success/10 text-success',
  info: 'border-info/25 bg-info/10 text-info',
  warning: 'border-warning/25 bg-warning/10 text-warning',
  destructive: 'border-destructive/25 bg-destructive/10 text-destructive',
  neutral: 'bg-muted text-muted-foreground',
}

type ScheduleChangesSheetProps = {
  schedule: Api.Schedule.Schedule | null
  onOpenChange: (open: boolean) => void
}

/** 监控变更：两次最新完成运行的资产 diff */
export function ScheduleChangesSheet({
  schedule,
  onOpenChange,
}: ScheduleChangesSheetProps) {
  const changesQuery = useScheduleChanges(schedule?.id)
  const changes = changesQuery.data?.items ?? []

  return (
    <DetailSheet
      open={schedule !== null}
      onOpenChange={onOpenChange}
      title={
        schedule
          ? `${schedule.name || `调度 #${schedule.seq}`} · 变更`
          : '资产变更'
      }
      description='两次最新完成运行之间的资产差异'
      width='2xl'
    >
      {changes.length ? (
        <div className='overflow-hidden rounded-md border'>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className='w-24'>类型</TableHead>
                <TableHead>资产</TableHead>
                <TableHead className='w-20'>变更</TableHead>
                <TableHead className='w-32'>时间</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {changes.map((change) => {
                const meta = changeTypeMeta(change.change_type)
                return (
                  <TableRow key={change.id}>
                    <TableCell className='font-mono text-xs'>
                      {change.asset_type}
                    </TableCell>
                    <TableCell
                      className='max-w-80 truncate font-mono text-xs'
                      title={change.asset_key}
                    >
                      {change.asset_key}
                    </TableCell>
                    <TableCell>
                      <Badge
                        variant='outline'
                        className={cn('text-xs', TONE_CLASS[meta.tone])}
                      >
                        {meta.label}
                      </Badge>
                    </TableCell>
                    <TableCell className='text-xs whitespace-nowrap text-muted-foreground'>
                      {formatDateTime(change.created_at)}
                    </TableCell>
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
        </div>
      ) : (
        <p className='py-12 text-center text-sm text-muted-foreground'>
          {changesQuery.isLoading
            ? '正在加载变更…'
            : '暂无变更：需要至少两次完成的运行才能对比'}
        </p>
      )}
    </DetailSheet>
  )
}
