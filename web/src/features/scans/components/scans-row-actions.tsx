import { LoaderCircleIcon, MoreHorizontalIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  LIFECYCLE_LABELS,
  isTerminalStatus,
  lifecycleActionsFor,
  type ScanLifecycleAction,
} from '../utils'

export type ScanRowContext = {
  canWrite: boolean
  /** 正在执行生命周期请求的任务 id，用于禁用单项操作 */
  pendingId?: string | null
  onDetail: (scan: Api.Scan.Scan) => void
  onLifecycle: (scan: Api.Scan.Scan, action: ScanLifecycleAction) => void
  onRestart: (scan: Api.Scan.Scan) => void
  onDelete: (scan: Api.Scan.Scan) => void
}

type ScansRowActionsProps = {
  scan: Api.Scan.Scan
  context: ScanRowContext
}

/** 行操作：详情固定可见，其余收进下拉菜单 */
export function ScansRowActions({ scan, context }: ScansRowActionsProps) {
  const { canWrite, pendingId, onDetail, onLifecycle, onRestart, onDelete } =
    context
  const busy = pendingId === scan.id
  const lifecycle = canWrite ? lifecycleActionsFor(scan.status) : []
  const terminal = canWrite && isTerminalStatus(scan.status)

  return (
    <div className='flex items-center justify-end gap-1'>
      <Button
        type='button'
        variant='link'
        size='sm'
        className='h-8 px-1'
        onClick={() => onDetail(scan)}
      >
        详情
      </Button>
      {canWrite ? (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              type='button'
              variant='ghost'
              size='icon'
              className='size-8'
              aria-label={`更多任务操作：${scan.name || `#${scan.seq}`}`}
              disabled={busy}
            >
              {busy ? (
                <LoaderCircleIcon className='animate-spin' />
              ) : (
                <MoreHorizontalIcon />
              )}
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align='end' className='w-40'>
            <DropdownMenuItem onSelect={() => onDetail(scan)}>
              查看详情
            </DropdownMenuItem>
            {lifecycle.map((action) => (
              <DropdownMenuItem
                key={action}
                variant={action === 'cancel' ? 'destructive' : 'default'}
                onSelect={() => onLifecycle(scan, action)}
              >
                {LIFECYCLE_LABELS[action]}任务
              </DropdownMenuItem>
            ))}
            {terminal ? (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem onSelect={() => onRestart(scan)}>
                  重新扫描
                </DropdownMenuItem>
                <DropdownMenuItem
                  variant='destructive'
                  onSelect={() => onDelete(scan)}
                >
                  删除记录
                </DropdownMenuItem>
              </>
            ) : null}
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
    </div>
  )
}
