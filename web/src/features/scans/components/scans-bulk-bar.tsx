import { useMemo, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { fetchBatchScans } from '@/api'
import { LoaderCircleIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { invalidateAfterScanMutation } from '@/lib/query/query-invalidation'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { BulkActionBar } from '@/components/shared'
import {
  BATCH_ACTION_LABELS,
  scanStatusMeta,
  type ScanBatchAction,
} from '../utils'
import { ScansBatchFailuresDialog } from './scans-batch-failures-dialog'

const CHUNK_SIZE = 100

type ScansBulkBarProps = {
  selected: Api.Scan.Scan[]
  /** 当前筛选结果总数，用于跨页提示 */
  filteredCount: number
  onClearSelection: () => void
  /** optional: remove only succeeded ids from the parent selection */
  onRemoveSelected?: (ids: string[]) => void
  /** optional: keep only failed ids selected (preferred partial-failure UX) */
  onRetainSelection?: (ids: string[]) => void
}

/**
 * 跨行选择的批量操作。后端按项返回结果并按 100 条分片；
 * 成功项从选择中移除，失败项保留并收进明细弹窗，不因单项失败回滚。
 */
export function ScansBulkBar({
  selected,
  filteredCount,
  onClearSelection,
  onRemoveSelected,
  onRetainSelection,
}: ScansBulkBarProps) {
  const queryClient = useQueryClient()
  const [running, setRunning] = useState<ScanBatchAction | null>(null)
  const [lastAction, setLastAction] = useState<ScanBatchAction>('delete')
  const [failures, setFailures] = useState<Api.Scan.BatchScanItem[]>([])
  const [failuresOpen, setFailuresOpen] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)
  // Synchronous guard: state updates alone can let a double click through.
  const inFlightRef = useRef(false)

  const busy = running !== null

  const uniqueScans = useMemo(() => {
    const seen = new Set<string>()
    const out: Api.Scan.Scan[] = []
    for (const scan of selected) {
      const idKey = scan.id ? `id:${scan.id}` : ''
      const seqKey =
        scan.seq !== undefined && scan.seq !== null
          ? `seq:${String(scan.seq)}`
          : ''
      if ((idKey && seen.has(idKey)) || (seqKey && seen.has(seqKey))) continue
      if (idKey) seen.add(idKey)
      if (seqKey) seen.add(seqKey)
      // Also record the id/seq cross-reference so `"12"` and `"scan_..."` for
      // the same task collapse even if a mixed projection supplied both.
      if (scan.id && seqKey) seen.add(`x:${scan.id}:${seqKey}`)
      out.push(scan)
    }
    return out
  }, [selected])

  const selectedById = useMemo(() => {
    const map = new Map<string, Api.Scan.Scan>()
    for (const scan of uniqueScans) {
      map.set(scan.id, scan)
      if (scan.seq !== undefined && scan.seq !== null)
        map.set(String(scan.seq), scan)
    }
    return map
  }, [uniqueScans])

  const aliasToCanonical = useMemo(() => {
    const map = new Map<string, string>()
    for (const scan of uniqueScans) {
      const canonical = scan.id || String(scan.seq)
      if (scan.id) map.set(scan.id, canonical)
      if (scan.seq !== undefined && scan.seq !== null) {
        map.set(String(scan.seq), canonical)
        map.set(`seq:${String(scan.seq)}`, canonical)
      }
    }
    return map
  }, [uniqueScans])

  const canonicalOf = (id: string): string => {
    const raw = String(id ?? '').trim()
    if (!raw) return raw
    return (
      aliasToCanonical.get(raw) ?? aliasToCanonical.get(`seq:${raw}`) ?? raw
    )
  }

  function normalizeFailure(
    item: Api.Scan.BatchScanItem,
    id: string
  ): Api.Scan.BatchScanItem {
    const status = item.current_status ?? item.status
    const statusText = status ? scanStatusMeta(status).label : ''
    const baseError = item.error?.trim() || '操作失败'
    const error = statusText
      ? (status && baseError.includes(status)) || baseError.includes(statusText)
        ? baseError
        : `${baseError}（当前状态：${statusText}）`
      : baseError
    return { ...item, id, ok: false, error }
  }

  async function run(action: ScanBatchAction, rawIds: string[]) {
    const ids = [...new Set(rawIds.map(canonicalOf).filter(Boolean))]
    if (!ids.length || inFlightRef.current) return
    inFlightRef.current = true
    setRunning(action)
    setLastAction(action)
    const succeeded = new Set<string>()
    const failed = new Map<string, Api.Scan.BatchScanItem>()

    try {
      for (let offset = 0; offset < ids.length; offset += CHUNK_SIZE) {
        const chunk = ids.slice(offset, offset + CHUNK_SIZE)
        try {
          const response = await fetchBatchScans({
            action,
            ids: chunk,
            mode: action === 'pause' ? 'drain' : undefined,
          })
          const returned = new Set<string>()
          for (const rawItem of response.items ?? []) {
            const id = canonicalOf(rawItem.id)
            returned.add(id)
            if (rawItem.ok) {
              succeeded.add(id)
              failed.delete(id)
            } else {
              failed.set(id, normalizeFailure({ ...rawItem, id }, id))
            }
          }
          for (const id of chunk) {
            if (!returned.has(id)) {
              failed.set(id, {
                id,
                ok: false,
                error: '未返回处理结果',
              })
            }
          }
        } catch (error) {
          const message = getErrorMessage(error, '请求失败')
          for (const id of chunk) {
            if (succeeded.has(id)) continue
            const scan = selectedById.get(id)
            const status = scan?.status
            failed.set(
              id,
              normalizeFailure(
                { id, ok: false, error: message, current_status: status },
                id
              )
            )
          }
        }
      }

      for (const id of succeeded) failed.delete(id)
      const succeededIds = [...succeeded]
      const failedItems = [...failed.values()]
      const failedIds = failedItems.map((item) => item.id)

      try {
        await invalidateAfterScanMutation(queryClient)
      } catch {
        // Keep the per-item outcome visible even if cache invalidation fails.
      }

      if (succeededIds.length) {
        toast.success(
          `${BATCH_ACTION_LABELS[action]}成功 ${succeededIds.length} 项`
        )
      }
      if (failedItems.length) {
        setFailures(failedItems)
        setFailuresOpen(true)
        toast.error(
          `${BATCH_ACTION_LABELS[action]}失败 ${failedItems.length} 项`
        )
        if (onRetainSelection) onRetainSelection(failedIds)
        else if (onRemoveSelected) onRemoveSelected(succeededIds)
        else onClearSelection()
      } else {
        onClearSelection()
      }
    } finally {
      inFlightRef.current = false
      setRunning(null)
    }
  }

  const ids = uniqueScans.map((scan) => scan.id)

  return (
    <>
      <BulkActionBar
        selectedCount={uniqueScans.length}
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
        desc={`删除选中的 ${uniqueScans.length} 条扫描记录？已发现的资产会保留，扫描记录不可恢复。`}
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
