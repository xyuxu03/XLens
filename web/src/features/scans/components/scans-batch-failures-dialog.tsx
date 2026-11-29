import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { BATCH_ACTION_LABELS, type ScanBatchAction } from '../utils'

type ScansBatchFailuresDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  failures: Api.Scan.BatchScanItem[]
  selectedById: Map<string, Api.Scan.Scan>
  action: ScanBatchAction
  onRetry: (failedIds: string[]) => void
}

/** 批量操作失败明细：逐项展示任务序号与后端错误，可只重试失败项 */
export function ScansBatchFailuresDialog({
  open,
  onOpenChange,
  failures,
  selectedById,
  action,
  onRetry,
}: ScansBatchFailuresDialogProps) {
  const failedIds = failures.map((item) => item.id)

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>
            {BATCH_ACTION_LABELS[action]}失败 {failures.length} 项
          </DialogTitle>
          <DialogDescription>
            以下任务未能完成操作，可修正后只重试失败项。
          </DialogDescription>
        </DialogHeader>
        <ul className='max-h-72 divide-y overflow-y-auto rounded-md border'>
          {failures.map((item) => (
            <li
              key={item.id}
              className='flex items-start gap-3 px-3 py-2 text-sm'
            >
              <span className='shrink-0 font-mono text-xs text-muted-foreground'>
                #{selectedById.get(item.id)?.seq ?? item.id.slice(0, 8)}
              </span>
              <span className='min-w-0 break-words text-destructive'>
                {item.error || '操作失败'}
              </span>
            </li>
          ))}
        </ul>
        <DialogFooter>
          <Button
            type='button'
            variant='outline'
            onClick={() => onOpenChange(false)}
          >
            关闭
          </Button>
          <Button
            type='button'
            disabled={!failedIds.length}
            onClick={() => onRetry(failedIds)}
          >
            只重试失败项
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
