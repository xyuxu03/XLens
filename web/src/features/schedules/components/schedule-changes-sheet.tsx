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
import { DetailSheet, badgeToneStyles } from '@/components/shared'
import { useScheduleChanges } from '../query'
import { changeTypeMeta } from '../utils'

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
                        className={cn(
                          'text-xs',
                          badgeToneStyles({ tone: meta.tone })
                        )}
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
