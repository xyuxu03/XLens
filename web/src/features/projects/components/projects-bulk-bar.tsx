import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { fetchDeleteProject, fetchUpdateProjectGroup } from '@/api'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { invalidateAfterProjectMutation } from '@/lib/query/query-invalidation'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { BulkActionBar } from '@/components/shared'

type ProjectsBulkBarProps = {
  /** 已选项目（完整行数据，便于逐个调用 API） */
  selected: Api.Project.Project[]
  /** 操作完成后的回调（清空选择） */
  onClearSelection: () => void
  /** 当前筛选行数，用于跨页提示 */
  filteredCount: number
}

/**
 * 跨行选择的批量操作：移动集团、批量删除（报告部分失败）。
 * 所有请求逐个发出（后端无批量接口），用 allSettled 汇总失败项。
 */
export function ProjectsBulkBar({
  selected,
  onClearSelection,
  filteredCount,
}: ProjectsBulkBarProps) {
  const queryClient = useQueryClient()
  const [moveOpen, setMoveOpen] = useState(false)
  const [moveGroup, setMoveGroup] = useState('')
  const [deleteOpen, setDeleteOpen] = useState(false)

  const refresh = () => invalidateAfterProjectMutation(queryClient)

  const moveMutation = useMutation({
    mutationFn: async (group: string) => {
      const results = await Promise.allSettled(
        selected.map((project) => fetchUpdateProjectGroup(project.id, group))
      )
      const failed = results.filter((r) => r.status === 'rejected').length
      if (failed) throw new Error(`${failed} 个项目移动失败`)
      return true
    },
    onSuccess: async () => {
      await refresh()
      toast.success(
        `已将 ${selected.length} 个项目移动到「${moveGroup.trim() || '未分组'}」`
      )
      setMoveOpen(false)
      setMoveGroup('')
      onClearSelection()
    },
    onError: (error) => {
      toast.error(getErrorMessage(error))
      void refresh()
      onClearSelection()
      setMoveOpen(false)
    },
  })

  const deleteMutation = useMutation({
    mutationFn: async () => {
      const results = await Promise.allSettled(
        selected.map((project) => fetchDeleteProject(project.id))
      )
      const failed = results.filter((r) => r.status === 'rejected').length
      if (failed)
        throw new Error(`${failed} 个项目删除失败（可能存在进行中的扫描）`)
      return true
    },
    onSuccess: async () => {
      await refresh()
      toast.success(`已删除 ${selected.length} 个项目`)
      setDeleteOpen(false)
      onClearSelection()
    },
    onError: (error) => {
      toast.error(getErrorMessage(error))
      void refresh()
      onClearSelection()
      setDeleteOpen(false)
    },
  })

  if (!selected.length) return null

  return (
    <>
      <BulkActionBar
        selectedCount={selected.length}
        onClearSelection={onClearSelection}
        clearLabel='取消选择'
        notice={
          selected.length > 0 && filteredCount > selected.length
            ? '当前选择仅覆盖已加载的行，操作只作用于选中项'
            : undefined
        }
      >
        <Button
          variant='outline'
          size='sm'
          onClick={() => setMoveOpen(true)}
          disabled={moveMutation.isPending || deleteMutation.isPending}
        >
          移动到集团
        </Button>
        <Button
          variant='destructive'
          size='sm'
          onClick={() => setDeleteOpen(true)}
          disabled={moveMutation.isPending || deleteMutation.isPending}
        >
          批量删除
        </Button>
      </BulkActionBar>

      <Dialog open={moveOpen} onOpenChange={setMoveOpen}>
        <DialogContent className='sm:max-w-sm'>
          <DialogHeader>
            <DialogTitle>移动到集团</DialogTitle>
          </DialogHeader>
          <div className='flex flex-col gap-2'>
            <Label htmlFor='bulk-move-group'>目标集团</Label>
            <Input
              id='bulk-move-group'
              value={moveGroup}
              onChange={(event) => setMoveGroup(event.target.value)}
              placeholder='留空表示移到未分组'
              autoFocus
            />
            <p className='text-xs text-muted-foreground'>
              将把选中的 {selected.length} 个项目移到该集团。
            </p>
          </div>
          <DialogFooter className='mt-2'>
            <Button variant='outline' onClick={() => setMoveOpen(false)}>
              取消
            </Button>
            <Button
              onClick={() => moveMutation.mutate(moveGroup)}
              disabled={moveMutation.isPending}
            >
              {moveMutation.isPending ? '移动中…' : '确认移动'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title='批量删除项目'
        desc={`删除选中的 ${selected.length} 个项目及其资产、扫描与调度？该操作不可恢复。`}
        confirmText='全部删除'
        destructive
        isLoading={deleteMutation.isPending}
        handleConfirm={() => deleteMutation.mutate()}
        className='sm:max-w-md'
      />
    </>
  )
}
