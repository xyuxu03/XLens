import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { fetchDeleteSchedule, fetchSetScheduleEnabled, queryKeys } from '@/api'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { BulkActionBar } from '@/components/shared'

type ScheduleBulkBarProps = {
  selected: Api.Schedule.Schedule[]
  filteredCount: number
  onClearSelection: () => void
}

/** 调度跨页选择：批量停用 / 批量删除，逐项汇总成功失败 */
export function ScheduleBulkBar({
  selected,
  filteredCount,
  onClearSelection,
}: ScheduleBulkBarProps) {
  const queryClient = useQueryClient()
  const [running, setRunning] = useState<'disable' | 'delete' | null>(null)
  const [confirmOpen, setConfirmOpen] = useState(false)

  async function run(action: 'disable' | 'delete') {
    if (!selected.length || running) return
    setRunning(action)
    let succeeded = 0
    let failed = 0
    let lastError = ''
    for (const schedule of selected) {
      try {
        if (action === 'delete') await fetchDeleteSchedule(schedule.id)
        else await fetchSetScheduleEnabled(schedule.id, false)
        succeeded += 1
      } catch (error) {
        failed += 1
        lastError = getErrorMessage(error, '操作失败')
      }
    }
    setRunning(null)
    setConfirmOpen(false)
    onClearSelection()
    await queryClient.invalidateQueries({ queryKey: queryKeys.schedules.all })
    if (failed) {
      toast.warning(
        `成功 ${succeeded} 项，失败 ${failed} 项${lastError ? `：${lastError}` : ''}`
      )
    } else {
      toast.success(
        `${action === 'delete' ? '已删除' : '已停用'} ${succeeded} 项`
      )
    }
  }

  return (
    <>
      <BulkActionBar
        selectedCount={selected.length}
        onClearSelection={onClearSelection}
        notice={`当前选择仅覆盖已加载的行，操作只作用于选中项（共 ${filteredCount} 条）`}
      >
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={running !== null}
          onClick={() => void run('disable')}
        >
          批量停用
        </Button>
        <Button
          type='button'
          variant='destructive'
          size='sm'
          disabled={running !== null}
          onClick={() => setConfirmOpen(true)}
        >
          批量删除
        </Button>
      </BulkActionBar>

      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title='批量删除调度'
        desc={`删除选中的 ${selected.length} 个调度？该操作不可恢复。`}
        confirmText='全部删除'
        destructive
        isLoading={running === 'delete'}
        handleConfirm={() => void run('delete')}
      />
    </>
  )
}
