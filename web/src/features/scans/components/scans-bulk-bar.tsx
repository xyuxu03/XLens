import { useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { fetchBatchScans, queryKeys } from '@/api'
import { LoaderCircleIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { BulkActionBar } from '@/components/shared'
import { BATCH_ACTION_LABELS, type ScanBatchAction } from '../utils'
import { ScansBatchFailuresDialog } from './scans-batch-failures-dialog'

const CHUNK_SIZE = 100

type ScansBulkBarProps = {
  selected: Api.Scan.Scan[]
  /** 当前筛选结果总数，用于跨页提示 */
  filteredCount: number
  onClearSelection: () => void
}

/**
 * 跨行选择的批量操作。后端无批量接口，逐条处理并按 100 条分片；
 * 成功项从选择中移除，失败项收进明细弹窗，不因单项失败回滚。
 */
export function ScansBulkBar({
  selected,
  filteredCount,
  onClearSelection,
}: ScansBulkBarProps) {
  const queryClient = useQueryClient()
  const [running, setRunning] = useState<ScanBatchAction | null>(null)
  const [lastAction, setLastAction] = useState<ScanBatchAction>('delete')
  const [failures, setFailures] = useState<Api.Scan.BatchScanItem[]>([])
  const [failuresOpen, setFailuresOpen] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)

  const busy = running !== null
  const selectedById = useMemo(() => {
    const map = new Map<string, Api.Scan.Scan>()
    for (const scan of selected) map.set(scan.id, scan)
    return map
  }, [selected])

  async function run(action: ScanBatchAction, ids: string[]) {
    if (!ids.length || busy) return
    setRunning(action)
    setLastAction(action)
    const succeeded: string[] = []
    const failed: Api.Scan.BatchScanItem[] = []

    for (let offset = 0; offset < ids.length; offset += CHUNK_SIZE) {
      const chunk = ids.slice(offset, offset + CHUNK_SIZE)
      try {
        const response = await fetchBatchScans({
          action,
          ids: chunk,
          mode: action === 'pause' ? 'drain' : undefined,
        })
        const returned = new Set(response.items.map((item) => item.id))
        for (const item of response.items) {
          if (item.ok) succeeded.push(item.id)
          else failed.push(item)
        }
        for (const id of chunk) {
          if (!returned.has(id))
            failed.push({ id, ok: false, error: '未返回处理结果' })
        }
      } catch (error) {
        const message = getErrorMessage(error, '请求失败')
        failed.push(
          ...chunk.map((id) => ({ id, ok: false, error: message }) as const)
        )
      }
    }

    setRunning(null)
    await queryClient.invalidateQueries({ queryKey: queryKeys.scans.all })

    if (succeeded.length) {
      toast.success(`${BATCH_ACTION_LABELS[action]}成功 ${succeeded.length} 项`)
    }
    if (failed.length) {
      setFailures(failed)
      setFailuresOpen(true)
      toast.error(`${BATCH_ACTION_LABELS[action]}失败 ${failed.length} 项`)
    }
    onClearSelection()
  }

  const ids = selected.map((scan) => scan.id)

  return (
    <>
      <BulkActionBar
        selectedCount={selected.length}
        onClearSelection={onClearSelection}
        notice={`当前选择仅覆盖已加载的行，操作只作用于选中项（共 ${filteredCount} 条）`}
      >
        <div className='flex flex-wrap items-center gap-2'>
          {(['pause', 'resume', 'cancel', 'retry'] as ScanBatchAction[]).map(
            (action) => (
              <Button
                key={action}
                type='button'
                variant='outline'
                size='sm'
                disabled={busy}
                onClick={() => void run(action, ids)}
              >
                {BATCH_ACTION_LABELS[action]}
              </Button>
            )
          )}
          <Button
            type='button'
            variant='destructive'
            size='sm'
            disabled={busy}
            onClick={() => setDeleteOpen(true)}
          >
            删除
          </Button>
          {running ? (
            <span className='flex items-center gap-1 text-xs text-muted-foreground'>
              <LoaderCircleIcon className='size-3.5 animate-spin' />
              {BATCH_ACTION_LABELS[running]}中…
            </span>
          ) : null}
        </div>
      </BulkActionBar>

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title='删除扫描记录'
        desc={`删除选中的 ${selected.length} 条扫描记录？已发现的资产会保留，扫描记录不可恢复。`}
        confirmText='全部删除'
        destructive
        isLoading={running === 'delete'}
        handleConfirm={() => {
          setDeleteOpen(false)
          void run('delete', ids)
        }}
      />

      <ScansBatchFailuresDialog
        open={failuresOpen}
        onOpenChange={setFailuresOpen}
        failures={failures}
        selectedById={selectedById}
        action={lastAction}
        onRetry={(failedIds) => {
          setFailuresOpen(false)
          void run(lastAction, failedIds)
        }}
      />
    </>
  )
}
