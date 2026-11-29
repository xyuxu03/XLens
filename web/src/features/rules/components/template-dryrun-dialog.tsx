import { useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { fetchDryRunNucleiTemplate } from '@/api'
import { LoaderCircleIcon, PlayIcon } from 'lucide-react'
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

type TemplateDryRunDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  template: Api.Rules.Template | null
  projects: Api.Project.Project[]
}

/** 单模板 DryRun：创建一个 vulnerability_scan 验证模板命中 */
export function TemplateDryRunDialog({
  open,
  onOpenChange,
  template,
  projects,
}: TemplateDryRunDialogProps) {
  const navigate = useNavigate()
  const [projectId, setProjectId] = useState('')
  const [target, setTarget] = useState('')
  const [prevOpen, setPrevOpen] = useState(open)
  const [running, setRunning] = useState(false)

  if (open !== prevOpen) {
    setPrevOpen(open)
    if (open) {
      setProjectId(projects[0]?.id ?? '')
      setTarget('')
    }
  }
  if (open && !projectId && projects.length) setProjectId(projects[0]!.id)

  async function run() {
    if (!template || !projectId || !target.trim()) return
    setRunning(true)
    try {
      const result = await fetchDryRunNucleiTemplate({
        project_id: projectId,
        target: target.trim(),
        path: template.path,
      })
      toast.success(`DryRun 已创建：${result.scan_id}`)
      onOpenChange(false)
      await navigate({
        to: '/scans/$scanId',
        params: { scanId: result.scan_id },
      })
    } catch (error) {
      toast.error(getErrorMessage(error, 'DryRun 创建失败'))
    } finally {
      setRunning(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>DryRun 模板</DialogTitle>
          <DialogDescription>
            使用单个模板对目标发起一次漏洞扫描，验证命中与证据。
          </DialogDescription>
        </DialogHeader>

        <div className='flex flex-col gap-4'>
          <div className='rounded-md border bg-muted/30 px-3 py-2'>
            <div className='font-mono text-xs text-muted-foreground'>
              {template?.id}
            </div>
            <div className='truncate text-sm font-medium'>{template?.name}</div>
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label>项目</Label>
            <Select value={projectId} onValueChange={setProjectId}>
              <SelectTrigger className='w-full' aria-label='项目'>
                <SelectValue placeholder='选择项目' />
              </SelectTrigger>
              <SelectContent>
                {projects.map((project) => (
                  <SelectItem key={project.id} value={project.id}>
                    {project.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='dryrun-target'>目标</Label>
            <Input
              id='dryrun-target'
              value={target}
              onChange={(event) => setTarget(event.target.value)}
              placeholder='https://example.com'
              className='font-mono text-xs'
            />
          </div>
        </div>

        <DialogFooter>
          <Button
            type='button'
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={running}
          >
            取消
          </Button>
          <Button
            type='button'
            onClick={() => void run()}
            disabled={running || !projectId || !target.trim()}
          >
            {running ? (
              <LoaderCircleIcon className='animate-spin' />
            ) : (
              <PlayIcon />
            )}
            开始 DryRun
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
