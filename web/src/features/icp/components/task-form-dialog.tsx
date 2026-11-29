import { useState } from 'react'
import { fetchCreateICPTask } from '@/api'
import { LoaderCircleIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ICP_QUERY_TYPES, ICP_QUERY_TYPE_LABELS } from '../utils'

type TaskFormDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  projects: Api.Project.Project[]
  onSaved: () => void
}

type FormState = {
  project_id: string
  query: string
  query_type: Api.Enrich.ICPQueryType
  max_pages: string
}

const NO_PROJECT = '__none__'

function initialForm(): FormState {
  return {
    project_id: '',
    query: '',
    query_type: 'web',
    max_pages: '10',
  }
}

/** 新建 ICP 异步查询任务 */
export function TaskFormDialog({
  open,
  onOpenChange,
  projects,
  onSaved,
}: TaskFormDialogProps) {
  const [form, setForm] = useState<FormState>(initialForm)
  const [prevOpen, setPrevOpen] = useState(open)
  const [saving, setSaving] = useState(false)

  if (open !== prevOpen) {
    setPrevOpen(open)
    if (open) setForm(initialForm())
  }

  function patch(next: Partial<FormState>) {
    setForm((prev) => ({ ...prev, ...next }))
  }

  async function save() {
    const query = form.query.trim()
    if (!query) {
      toast.error('请输入查询内容')
      return
    }
    const maxPages = Number(form.max_pages)
    if (!Number.isFinite(maxPages) || maxPages < 1) {
      toast.error('最大页数需为大于 0 的整数')
      return
    }

    setSaving(true)
    try {
      await fetchCreateICPTask({
        project_id: form.project_id || undefined,
        query,
        query_type: form.query_type,
        max_pages: Math.min(Math.floor(maxPages), 30),
      })
      toast.success('ICP 查询任务已创建')
      onOpenChange(false)
      onSaved()
    } catch (error) {
      toast.error(getErrorMessage(error, '创建 ICP 任务失败'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>新建 ICP 查询任务</DialogTitle>
          <DialogDescription>
            异步任务会分页抓取工信部备案记录，可在任务列表中查看进度与结果。
          </DialogDescription>
        </DialogHeader>

        <div className='flex flex-col gap-4'>
          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='icp-task-query'>查询内容</Label>
            <Input
              id='icp-task-query'
              value={form.query}
              onChange={(event) => patch({ query: event.target.value })}
              placeholder='example.com / 网站名称 / 企业名称'
              className='font-mono'
            />
          </div>

          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='flex flex-col gap-1.5'>
              <Label>查询类型</Label>
              <Select
                value={form.query_type}
                onValueChange={(value) =>
                  patch({ query_type: value as Api.Enrich.ICPQueryType })
                }
              >
                <SelectTrigger className='w-full' aria-label='查询类型'>
                  <SelectValue placeholder='网站' />
                </SelectTrigger>
                <SelectContent>
                  {ICP_QUERY_TYPES.map((type) => (
                    <SelectItem key={type} value={type}>
                      {ICP_QUERY_TYPE_LABELS[type]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='icp-task-pages'>最大页数</Label>
              <Input
                id='icp-task-pages'
                type='number'
                min={1}
                max={30}
                value={form.max_pages}
                onChange={(event) => patch({ max_pages: event.target.value })}
                aria-label='最大页数'
              />
            </div>
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label>关联项目（可选）</Label>
            <Select
              value={form.project_id || NO_PROJECT}
              onValueChange={(value) =>
                patch({ project_id: value === NO_PROJECT ? '' : value })
              }
            >
              <SelectTrigger className='w-full' aria-label='关联项目'>
                <SelectValue placeholder='不关联项目' />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NO_PROJECT}>不关联项目</SelectItem>
                {projects.map((project) => (
                  <SelectItem key={project.id} value={project.id}>
                    {project.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className='text-xs text-muted-foreground'>
              关联后任务会出现在项目筛选下，方便按项目归档。
            </p>
          </div>
        </div>

        <DialogFooter>
          <Button
            type='button'
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={saving}
          >
            取消
          </Button>
          <Button type='button' onClick={() => void save()} disabled={saving}>
            {saving ? (
              <>
                <LoaderCircleIcon className='animate-spin' />
                创建中…
              </>
            ) : (
              '创建任务'
            )}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
