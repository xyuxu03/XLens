import { useMemo, useState } from 'react'
import { createAITargetJS } from '@/api'
import { CopyIcon, LoaderCircleIcon, SparklesIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { useWebTargets } from '../query'
import { buildEndpointCurl } from '../utils'
import { ConfidenceBadge, MethodBadge } from './endpoint-badges'

type EndpointAIDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  projectId?: string
  projects: Api.Project.Project[]
}

/** AI API 发现：服务端抓取同源 JS，由模型提取接口候选 */
export function EndpointAIDialog({
  open,
  onOpenChange,
  projectId: defaultProjectId,
  projects,
}: EndpointAIDialogProps) {
  const [projectId, setProjectId] = useState(defaultProjectId ?? '')
  const [assetId, setAssetId] = useState('')
  const [prevOpen, setPrevOpen] = useState(open)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [result, setResult] = useState<Api.AI.JSAnalyzeResult | null>(null)

  if (open !== prevOpen) {
    setPrevOpen(open)
    if (open) {
      setProjectId(defaultProjectId ?? projects[0]?.id ?? '')
      setAssetId('')
      setError('')
      setResult(null)
    }
  }

  // 项目加载后自动补默认值
  if (open && !projectId && projects.length) {
    setProjectId(projects[0]!.id)
  }

  const targetsQuery = useWebTargets(projectId || undefined)
  const targets = useMemo(
    () => targetsQuery.data?.items ?? [],
    [targetsQuery.data]
  )

  // 项目切换后清空不属于该项目的目标
  if (assetId && !targets.some((target) => target.id === assetId)) {
    setAssetId('')
  }

  async function run() {
    if (!projectId || !assetId) return
    setLoading(true)
    setError('')
    setResult(null)
    try {
      const response = await createAITargetJS({
        project_id: projectId,
        asset_id: assetId,
      })
      setResult(response)
      if (!response.endpoints.length) {
        setError('未从 JS 中发现可确认的接口调用')
      }
    } catch (err) {
      setError(getErrorMessage(err, 'AI 分析失败'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-2xl'>
        <DialogHeader>
          <DialogTitle className='flex items-center gap-2'>
            <SparklesIcon className='size-4 text-primary' />
            AI API 发现
          </DialogTitle>
          <DialogDescription>
            服务端抓取目标同源
            JS，交由模型提取接口候选；结果需规则复现后才入库为正式资产。
          </DialogDescription>
        </DialogHeader>

        <div className='grid gap-4 sm:grid-cols-2'>
          <div className='flex flex-col gap-1.5'>
            <Label>项目</Label>
            <Select
              value={projectId}
              onValueChange={setProjectId}
              disabled={!projects.length}
            >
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
            <Label>Web 目标</Label>
            <Select
              value={assetId}
              onValueChange={setAssetId}
              disabled={!projectId || targetsQuery.isLoading}
            >
              <SelectTrigger className='w-full' aria-label='Web 目标'>
                <SelectValue placeholder='选择 webapp / URL' />
              </SelectTrigger>
              <SelectContent>
                {targets.map((target) => (
                  <SelectItem key={target.id} value={target.id}>
                    {target.value}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>

        {loading ? (
          <div className='flex items-center gap-2 text-sm text-muted-foreground'>
            <LoaderCircleIcon className='size-4 animate-spin' />
            抓取同源 JS 并交由模型提取接口（最长可达 1-2 分钟）…
          </div>
        ) : null}

        {error ? <p className='text-sm text-destructive'>{error}</p> : null}

        {result?.endpoints.length ? (
          <div className='flex max-h-80 flex-col gap-2 overflow-y-auto'>
            <div className='flex flex-wrap items-center gap-2 text-xs text-muted-foreground'>
              <Badge
                variant='outline'
                className='border-info/25 bg-info/10 text-info'
              >
                agent
              </Badge>
              <span>发现 {result.endpoints.length} 个接口候选</span>
              {result.run?.cache_hit ? (
                <Badge variant='secondary'>缓存命中</Badge>
              ) : null}
              {result.written ? <span>已写入 {result.written} 条</span> : null}
            </div>
            {result.endpoints.map((endpoint, index) => (
              <div
                key={`${endpoint.method}-${endpoint.url}-${index}`}
                className='rounded-md border p-2'
              >
                <div className='flex flex-wrap items-center gap-2'>
                  <MethodBadge method={endpoint.method} />
                  <span
                    className='min-w-0 flex-1 truncate font-mono text-xs'
                    title={endpoint.url}
                  >
                    {endpoint.url}
                  </span>
                  <ConfidenceBadge confidence={endpoint.confidence} />
                  {endpoint.auth_required ? (
                    <Badge
                      variant='outline'
                      className='text-xs text-destructive'
                    >
                      需认证
                    </Badge>
                  ) : null}
                  <Button
                    type='button'
                    variant='ghost'
                    size='sm'
                    className='h-7 px-2'
                    onClick={() => {
                      void navigator.clipboard.writeText(
                        buildEndpointCurl(endpoint)
                      )
                      toast.success('cURL 已复制')
                    }}
                  >
                    <CopyIcon />
                    cURL
                  </Button>
                </div>
                {endpoint.params?.length ? (
                  <div className='mt-1.5 flex flex-wrap gap-1'>
                    {endpoint.params.map((param) => (
                      <Badge
                        key={`${param.in}-${param.name}`}
                        variant='secondary'
                        className='font-mono text-xs font-normal'
                      >
                        {param.in ?? 'query'}:{param.name}
                        {param.type ? `:${param.type}` : ''}
                      </Badge>
                    ))}
                  </div>
                ) : null}
                {endpoint.from ? (
                  <p className='mt-1 truncate font-mono text-xs text-muted-foreground'>
                    {endpoint.from}
                  </p>
                ) : null}
              </div>
            ))}
          </div>
        ) : null}

        <DialogFooter>
          <Button
            type='button'
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={loading}
          >
            关闭
          </Button>
          <Button
            type='button'
            onClick={() => void run()}
            disabled={!projectId || !assetId || loading}
          >
            {loading ? (
              <>
                <LoaderCircleIcon className='animate-spin' />
                分析中…
              </>
            ) : result ? (
              '重新分析'
            ) : (
              '开始分析'
            )}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
