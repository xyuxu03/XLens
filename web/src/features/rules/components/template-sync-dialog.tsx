import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { fetchSyncNucleiTemplates, queryKeys } from '@/api'
import { LoaderCircleIcon, CloudDownloadIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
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
import { SYNC_SOURCE_OPTIONS } from '../utils'

type TemplateSyncDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  status?: Api.Rules.SyncStatus
}

/** 后台同步 Nuclei 模板：自动源 / 镜像 / 自定义 zip */
export function TemplateSyncDialog({
  open,
  onOpenChange,
  status,
}: TemplateSyncDialogProps) {
  const queryClient = useQueryClient()
  const [source, setSource] = useState('auto')
  const [customSource, setCustomSource] = useState('')
  const [starting, setStarting] = useState(false)

  const isCustom = source === '__custom__'
  const canStart = !isCustom || Boolean(customSource.trim())

  async function start() {
    if (!canStart) return
    setStarting(true)
    try {
      const result = await fetchSyncNucleiTemplates(
        isCustom ? customSource.trim() : source === 'auto' ? undefined : source
      )
      toast.info(
        result.running
          ? '后台同步已启动，可以切换界面；下载不会随页面请求中断'
          : '同步任务已提交'
      )
      onOpenChange(false)
      await queryClient.invalidateQueries({ queryKey: queryKeys.rules.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '启动模板同步失败'))
    } finally {
      setStarting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle className='flex items-center gap-2'>
            <CloudDownloadIcon className='size-4 text-primary' />
            同步 Nuclei 模板
          </DialogTitle>
          <DialogDescription>
            同步在后台运行，切换页面不会中断任务；完成后自动重建索引。
          </DialogDescription>
        </DialogHeader>

        <div className='flex flex-col gap-4'>
          {status?.running ? (
            <Alert>
              <LoaderCircleIcon className='animate-spin' />
              <AlertTitle>正在后台同步</AlertTitle>
              <AlertDescription>
                已提取 {status.extracted} / {status.total} 个模板
              </AlertDescription>
            </Alert>
          ) : null}

          <div className='flex flex-col gap-1.5'>
            <Label>同步源</Label>
            <Select value={source} onValueChange={setSource}>
              <SelectTrigger className='w-full' aria-label='同步源'>
                <SelectValue placeholder='自动选择源（推荐）' />
              </SelectTrigger>
              <SelectContent>
                {SYNC_SOURCE_OPTIONS.map((option) => (
                  <SelectItem
                    key={option.value || 'auto'}
                    value={option.value || 'auto'}
                  >
                    {option.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className='text-xs text-muted-foreground'>
              国内服务器建议使用镜像源；自动模式会按内置列表回退。
            </p>
          </div>

          {source === '__custom__' ? (
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='sync-custom'>自定义模板包地址</Label>
              <Input
                id='sync-custom'
                value={customSource}
                onChange={(event) => setCustomSource(event.target.value)}
                placeholder='https://…/nuclei-templates.zip'
                className='font-mono text-xs'
              />
            </div>
          ) : null}
        </div>

        <DialogFooter>
          <Button
            type='button'
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={starting}
          >
            取消
          </Button>
          <Button
            type='button'
            onClick={() => void start()}
            disabled={starting || !canStart}
          >
            {starting ? (
              <LoaderCircleIcon className='animate-spin' />
            ) : (
              <CloudDownloadIcon />
            )}
            开始同步
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
