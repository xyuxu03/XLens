import { LoaderCircleIcon, MoreHorizontalIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  LIFECYCLE_LABELS,
  actionsForScan,
  lifecycleActionsForScan,
  scanStatusMeta,
  type ScanLifecycleAction,
  type ScanKnownAction,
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
  /** optional backend hint overriding scan.allowed_actions */
  allowedActions?: string[]
}

function hasAction(
  actions: ScanKnownAction[],
  action: ScanKnownAction
): boolean {
  return actions.includes(action)
}

/** 行操作：详情固定可见，其余收进下拉菜单 */
export function ScansRowActions({
  scan,
  context,
  allowedActions,
}: ScansRowActionsProps) {
  const { canWrite, pendingId, onDetail, onLifecycle, onRestart, onDelete } =
    context
  const busy = pendingId === scan.id
  const effectiveScan = allowedActions
    ? { ...scan, allowed_actions: allowedActions }
    : scan
  const actions = canWrite ? actionsForScan(effectiveScan, true) : []
  const lifecycle = canWrite ? lifecycleActionsForScan(effectiveScan, true) : []
  const canRestart = canWrite && hasAction(actions, 'restart')
  const canDelete = canWrite && hasAction(actions, 'delete')
  const meta = scanStatusMeta(scan.status)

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
          <DropdownMenuContent align='end' className='w-48'>
            <DropdownMenuLabel className='text-xs font-normal text-muted-foreground'>
              {meta.known ? meta.label : meta.hint}
            </DropdownMenuLabel>
            <DropdownMenuItem onSelect={() => onDetail(scan)}>
              查看详情
            </DropdownMenuItem>
            {lifecycle.map((action) => (
              <DropdownMenuItem
                key={action}
                variant={action === 'cancel' ? 'destructive' : 'default'}
                disabled={busy}
                onSelect={() => {
                  if (!busy) onLifecycle(scan, action)
                }}
              >
                {LIFECYCLE_LABELS[action]}任务
              </DropdownMenuItem>
            ))}
            {canRestart || canDelete ? (
              <>
                <DropdownMenuSeparator />
                {canRestart ? (
                  <DropdownMenuItem
                    disabled={busy}
                    onSelect={() => {
                      if (!busy) onRestart(scan)
                    }}
                  >
                    重新扫描
                  </DropdownMenuItem>
                ) : null}
                {canDelete ? (
                  <DropdownMenuItem
                    variant='destructive'
                    disabled={busy}
                    onSelect={() => {
                      if (!busy) onDelete(scan)
                    }}
                  >
                    删除记录
                  </DropdownMenuItem>
                ) : null}
              </>
            ) : null}
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
    </div>
  )
}
