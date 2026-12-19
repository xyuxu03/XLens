import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { fetchUpdateProjectGroup, fetchUpdateProjectScope } from '@/api'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { invalidateAfterProjectMutation } from '@/lib/query/query-invalidation'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { projectScopeList, splitScopeText } from '../utils'

type ProjectsScopeDialogProps = {
  /** 待编辑的项目；由父组件条件渲染，挂载时以 project 初值化表单 */
  project: Api.Project.Project
  onOpenChange: (open: boolean) => void
}

/** 行内「编辑范围与集团」：同时保存 Scope 与集团两个 PATCH */
export function ProjectsScopeDialog({
  project,
  onOpenChange,
}: ProjectsScopeDialogProps) {
  const queryClient = useQueryClient()
  const [group, setGroup] = useState(project.group ?? '')
  const [scopeText, setScopeText] = useState(() =>
    projectScopeList(project).join('\n')
  )

  const saveMutation = useMutation({
    mutationFn: async () => {
      const scope = splitScopeText(scopeText)
      const [scopeResult, groupResult] = await Promise.allSettled([
        fetchUpdateProjectScope(project.id, scope),
        fetchUpdateProjectGroup(project.id, group.trim()),
      ])
      if (scopeResult.status === 'rejected')
        throw scopeResult.reason instanceof Error
          ? scopeResult.reason
          : new Error('范围保存失败')
      if (groupResult.status === 'rejected')
        throw groupResult.reason instanceof Error
          ? groupResult.reason
          : new Error('集团保存失败')
      return scopeResult.value
    },
    onSuccess: async () => {
      await invalidateAfterProjectMutation(queryClient)
      toast.success('范围约束与集团已更新')
      onOpenChange(false)
    },
    onError: (error) => {
      toast.error(getErrorMessage(error, '保存失败，请稍后重试'))
    },
  })

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>编辑范围与集团</DialogTitle>
          <DialogDescription>
            项目：{project.name}（每行一个域名、IP 或 CIDR）
          </DialogDescription>
        </DialogHeader>
        <div className='flex flex-col gap-4'>
          <div className='flex flex-col gap-2'>
            <Label htmlFor='project-scope-group'>所属集团</Label>
            <Input
              id='project-scope-group'
              value={group}
              onChange={(event) => setGroup(event.target.value)}
              placeholder='留空表示未分组'
            />
          </div>
          <div className='flex flex-col gap-2'>
            <Label htmlFor='project-scope-text'>扫描范围约束</Label>
            <Textarea
              id='project-scope-text'
              value={scopeText}
              onChange={(event) => setScopeText(event.target.value)}
              rows={8}
              className='font-mono'
              placeholder={'example.com&#10;1.2.3.0/24'}
            />
            <p className='text-xs text-muted-foreground'>
              留空表示不限制目标；设置后，新建任务的目标必须落在该范围内。
            </p>
          </div>
        </div>
        <DialogFooter className='mt-2'>
          <Button variant='outline' onClick={() => onOpenChange(false)}>
            取消
          </Button>
          <Button
            onClick={() => saveMutation.mutate()}
            disabled={saveMutation.isPending}
          >
            {saveMutation.isPending ? '保存中…' : '保存'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
