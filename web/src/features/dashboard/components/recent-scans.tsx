import { Link } from '@tanstack/react-router'
import { formatDuration, formatFromNow } from '@/lib/format'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { StatusBadge } from '@/components/shared'
import { scanDisplayName } from '@/features/scans/utils'

type RecentScansProps = {
  scans: Api.Scan.Scan[]
  strategyTitles: Record<string, string>
}

/** 最近扫描：点击行进入任务详情 */
export function RecentScans({ scans, strategyTitles }: RecentScansProps) {
  return (
    <Card>
      <CardHeader>
        <div className='flex items-center justify-between gap-2'>
          <div>
            <CardTitle>最近扫描</CardTitle>
            <CardDescription>最新创建的任务与执行结果</CardDescription>
          </div>
          <Button asChild variant='outline' size='sm'>
            <Link to='/scans'>全部任务</Link>
          </Button>
        </div>
      </CardHeader>
      <CardContent>
        {scans.length ? (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className='w-16'>ID</TableHead>
                <TableHead>任务</TableHead>
                <TableHead className='w-24'>状态</TableHead>
                <TableHead className='w-16 text-end'>发现</TableHead>
                <TableHead className='w-24'>耗时</TableHead>
                <TableHead className='w-24'>创建</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {scans.map((scan) => (
                <TableRow key={scan.id}>
                  <TableCell className='font-mono text-xs text-muted-foreground'>
                    <Link
                      to='/scans/$scanId'
                      params={{ scanId: String(scan.seq) }}
                      className='hover:underline'
                    >
                      #{scan.seq}
                    </Link>
                  </TableCell>
                  <TableCell className='max-w-56 truncate'>
                    <Link
                      to='/scans/$scanId'
                      params={{ scanId: String(scan.seq) }}
                      className='font-medium text-primary hover:underline'
                      title={scan.name || `#${scan.seq}`}
                    >
                      {scanDisplayName(scan, strategyTitles)}
                    </Link>
                  </TableCell>
                  <TableCell>
                    <StatusBadge status={scan.status} />
                  </TableCell>
                  <TableCell className='text-end font-mono text-xs tabular-nums'>
                    {(scan.progress?.findings ?? 0).toLocaleString('zh-CN')}
                  </TableCell>
                  <TableCell className='font-mono text-xs whitespace-nowrap text-muted-foreground tabular-nums'>
                    {formatDuration(scan.started_at, scan.finished_at)}
                  </TableCell>
                  <TableCell className='text-xs whitespace-nowrap text-muted-foreground'>
                    {formatFromNow(scan.created_at)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        ) : (
          <div className='flex flex-col items-center gap-2 py-12 text-center'>
            <p className='text-sm text-muted-foreground'>暂无扫描记录</p>
            <Button asChild size='sm'>
              <Link to='/scans/new'>发起第一次扫描</Link>
            </Button>
          </div>
        )}
      </CardContent>
    </Card>
  )
}
