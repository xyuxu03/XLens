import { useMutation, useQueryClient } from '@tanstack/react-query'
import { fetchDeleteProject } from '@/api'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { invalidateAfterProjectMutation } from '@/lib/query/query-invalidation'
import { ConfirmDialog } from '@/components/confirm-dialog'

type ProjectsDeleteDialogProps = {
  /** 待删除的项目；由父组件条件渲染（有删除目标时才挂载） */
  project: Api.Project.Project
  /** 关闭回调（含失败后的关闭） */
  onOpenChange: (open: boolean) => void
}

/** 单项目删除确认：级联删除项目及其全部资产、扫描与调度，不可恢复 */
export function ProjectsDeleteDialog({
  project,
  onOpenChange,
}: ProjectsDeleteDialogProps) {
  const queryClient = useQueryClient()

  const deleteMutation = useMutation({
    mutationFn: (id: string) => fetchDeleteProject(id),
    onSuccess: async () => {
      await invalidateAfterProjectMutation(queryClient)
      toast.success(`项目「${project.name}」已删除`)
      onOpenChange(false)
    },
    onError: (error) => {
      toast.error(getErrorMessage(error, '删除失败，可能还有进行中的扫描'))
    },
  })

  return (
    <ConfirmDialog
      open
      onOpenChange={onOpenChange}
      title='删除项目'
      desc={`删除项目「${project.name}」及其全部资产、扫描与调度？该操作不可恢复。`}
      confirmText='删除'
      destructive
      isLoading={deleteMutation.isPending}
      handleConfirm={() => deleteMutation.mutate(project.id)}
      className='sm:max-w-md'
    />
  )
}
