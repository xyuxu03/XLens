import {
  ArrowLeftIcon,
  DownloadIcon,
  PauseIcon,
  PlayIcon,
  RotateCwIcon,
  SquareIcon,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  actionsForScan,
  scanStatusMeta,
  type ScanLifecycleAction,
} from '../../utils'

type ScanActionsProps = {
  status: string
  canWrite: boolean
  pending: boolean
  onLifecycle: (action: ScanLifecycleAction) => void
  onRestart: () => void
  onExport: (format: 'md' | 'html' | 'json') => void
  onBack: () => void
  /** optional backend hint overriding the local status matrix */
  allowedActions?: string[]
}

/** 详情页头操作：生命周期按钮 + 报告下载 + 返回列表 */
export function ScanActions({
  status,
  canWrite,
  pending,
  onLifecycle,
  onRestart,
  onExport,
  onBack,
  allowedActions,
}: ScanActionsProps) {
  const actions = actionsForScan(
    { status: status as Api.Scan.ScanStatus, allowed_actions: allowedActions },
    canWrite
  )
  const can = (action: (typeof actions)[number]) =>
    canWrite && actions.includes(action)
  const meta = scanStatusMeta(status)
  const showStatusHint =
    !meta.known || status === 'pausing' || status === 'cancelling'

  return (
    <div className='flex flex-wrap items-center gap-2'>
      {showStatusHint ? (
        <span className='max-w-56 text-xs text-muted-foreground'>
          {meta.hint}
        </span>
      ) : null}
      {can('pause') ? (
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={pending}
          onClick={() => onLifecycle('pause')}
        >
          <PauseIcon />
          暂停
        </Button>
      ) : null}
      {can('resume') ? (
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={pending}
          onClick={() => onLifecycle('resume')}
        >
          <PlayIcon />
          恢复
        </Button>
      ) : null}
      {can('retry') ? (
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={pending}
          onClick={() => onLifecycle('retry')}
        >
          <RotateCwIcon />
          重试
        </Button>
      ) : null}
      {can('restart') ? (
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={pending}
          onClick={onRestart}
        >
          <RotateCwIcon />
          重新扫描
        </Button>
      ) : null}
      {can('cancel') ? (
        <Button
          type='button'
          variant='destructive'
          size='sm'
          disabled={pending}
          onClick={() => onLifecycle('cancel')}
        >
          <SquareIcon />
          终止
        </Button>
      ) : null}

      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button type='button' size='sm' variant='default'>
            <DownloadIcon />
            下载报告
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align='end' className='w-40'>
          <DropdownMenuItem onSelect={() => onExport('md')}>
            Markdown 报告
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => onExport('html')}>
            HTML 报告
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => onExport('json')}>
            JSON 数据
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <Button
        type='button'
        variant='ghost'
        size='icon'
        className='size-9'
        aria-label='返回任务列表'
        onClick={onBack}
      >
        <ArrowLeftIcon />
      </Button>
    </div>
  )
}
