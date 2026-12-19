import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import {
  fetchCreateScan,
  fetchListPolicies,
  fetchListProjects,
  queryKeys,
} from '@/api'
import { LoaderCircleIcon } from 'lucide-react'
import { toast } from 'sonner'
import { formatCount, formatNsDuration } from '@/lib/format'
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
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { type AssetDimension, SEVERITY_OPTIONS } from '../utils'

type AssetRiskCruiseProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  dimension: AssetDimension
  projectId?: string
  selectedIds: string[]
  filteredCount: number
  assetQuery: Api.Scan.AssetSelectionQuery
}

function splitList(text: string): string[] {
  return [
    ...new Set(
      text
        .split(/[,，\s]+/)
        .map((item) => item.trim())
        .filter(Boolean)
    ),
  ]
}

/** 风险巡航：把选中/筛选出的资产作为漏洞扫描输入 */
export function AssetRiskCruise({
  open,
  onOpenChange,
  dimension,
  projectId: defaultProjectId,
  selectedIds,
  filteredCount,
  assetQuery,
}: AssetRiskCruiseProps) {
  const navigate = useNavigate()
  const projectsQuery = useQuery({
    queryKey: queryKeys.projects.list(),
    queryFn: fetchListProjects,
    enabled: open,
    staleTime: 60_000,
  })
  const policiesQuery = useQuery({
    queryKey: queryKeys.meta.policyPresets(),
    queryFn: fetchListPolicies,
    enabled: open,
    staleTime: 5 * 60_000,
  })

  const projects = useMemo(() => projectsQuery.data ?? [], [projectsQuery.data])
  const presets = useMemo(
    () => policiesQuery.data?.presets ?? ['normal'],
    [policiesQuery.data]
  )

  const [name, setName] = useState(`风险巡航-${dimension.label}`)
  const [projectId, setProjectId] = useState(defaultProjectId ?? '')
  const [preset, setPreset] = useState('normal')
  const [range, setRange] = useState<'selected' | 'filtered'>(
    selectedIds.length ? 'selected' : 'filtered'
  )
  const [tags, setTags] = useState('')
  const [severities, setSeverities] = useState<string[]>([])
  const [prevOpen, setPrevOpen] = useState(open)
  const [submitting, setSubmitting] = useState(false)
  const [estimate, setEstimate] = useState<Api.Policy.ExpansionEstimate | null>(
    null
  )
  const [confirmOpen, setConfirmOpen] = useState(false)

  // 打开时重置表单（渲染期调整，避免 effect 级联）
  if (open !== prevOpen) {
    setPrevOpen(open)
    if (open) {
      setName(`风险巡航-${dimension.label}`)
      setProjectId(defaultProjectId ?? '')
      setPreset(
        presets.includes('normal') ? 'normal' : (presets[0] ?? 'normal')
      )
      setRange(selectedIds.length ? 'selected' : 'filtered')
      setTags('')
      setSeverities([])
      setEstimate(null)
    }
  }
  // 项目加载后自动补默认值
  if (open && !projectId && projects.length) {
    setProjectId(projects[0]!.id)
  }

  const canSubmit =
    Boolean(projectId) &&
    (range === 'selected' ? selectedIds.length > 0 : filteredCount > 0)

  function toggleSeverity(value: string) {
    setSeverities((prev) =>
      prev.includes(value)
        ? prev.filter((item) => item !== value)
        : [...prev, value]
    )
  }

  async function submit(confirm: boolean) {
    if (!canSubmit || submitting) return
    setSubmitting(true)
    try {
      const payload: Api.Scan.CreateScanRequest = {
        project_id: projectId,
        name: name.trim() || undefined,
        targets: [],
        preset: preset as Api.Policy.PolicyPreset,
        pipeline: 'vulnerability_scan',
        confirm,
      }
      if (range === 'selected') payload.asset_ids = [...new Set(selectedIds)]
      else payload.asset_query = assetQuery

      const vuln: Api.Policy.VulnOptions = {}
      const parsedTags = splitList(tags)
      if (parsedTags.length) vuln.tags = parsedTags
      if (severities.length) vuln.severities = severities
      if (Object.keys(vuln).length) {
        payload.override = { capability: { vuln } }
      }

      const result = await fetchCreateScan(payload)
      if (result.requires_confirmation && !confirm) {
        setEstimate(result.estimate ?? null)
        setConfirmOpen(true)
        return
      }
      if (!result.scan?.seq) {
        toast.error('风险巡航创建失败：没有返回任务')
        return
      }
      toast.success(
        result.skipped?.length
          ? `任务已启动，跳过 ${result.skipped.length} 项`
          : '任务已启动'
      )
      onOpenChange(false)
      await navigate({
        to: '/scans/$scanId',
        params: { scanId: String(result.scan.seq) },
        viewTransition: true,
      })
    } catch (error) {
      toast.error(getErrorMessage(error, '风险巡航创建失败'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className='sm:max-w-lg'>
          <DialogHeader>
            <DialogTitle>风险巡航</DialogTitle>
            <DialogDescription>
              以「{dimension.label}」资产为输入创建漏洞扫描任务。
            </DialogDescription>
          </DialogHeader>

          <div className='flex flex-col gap-4'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='risk-name'>任务名</Label>
              <Input
                id='risk-name'
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder='风险巡航任务'
              />
            </div>

            <div className='grid gap-4 sm:grid-cols-2'>
              <div className='flex flex-col gap-1.5'>
                <Label>项目</Label>
                <Select
                  value={projectId}
                  onValueChange={setProjectId}
                  disabled={projectsQuery.isLoading}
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
                <Label>规则预设</Label>
                <Select value={preset} onValueChange={setPreset}>
                  <SelectTrigger className='w-full' aria-label='规则预设'>
                    <SelectValue placeholder='normal' />
                  </SelectTrigger>
                  <SelectContent>
                    {presets.map((item) => (
                      <SelectItem key={item} value={item}>
                        {item}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div className='flex flex-col gap-1.5'>
              <Label>范围</Label>
              <RadioGroup
                value={range}
                onValueChange={(value) =>
                  setRange(value as 'selected' | 'filtered')
                }
                className='grid gap-2 sm:grid-cols-2'
              >
                <Label
                  htmlFor='risk-range-selected'
                  className='flex cursor-pointer items-center gap-2 rounded-lg border p-3 hover:bg-muted/50'
                >
                  <RadioGroupItem
                    id='risk-range-selected'
                    value='selected'
                    disabled={!selectedIds.length}
                  />
                  选中资产（{selectedIds.length}）
                </Label>
                <Label
                  htmlFor='risk-range-filtered'
                  className='flex cursor-pointer items-center gap-2 rounded-lg border p-3 hover:bg-muted/50'
                >
                  <RadioGroupItem
                    id='risk-range-filtered'
                    value='filtered'
                    disabled={!filteredCount}
                  />
                  当前筛选（{filteredCount}）
                </Label>
              </RadioGroup>
            </div>

            <div className='grid gap-4 sm:grid-cols-2'>
              <div className='flex flex-col gap-1.5'>
                <Label htmlFor='risk-tags'>模板 Tags</Label>
                <Input
                  id='risk-tags'
                  value={tags}
                  onChange={(event) => setTags(event.target.value)}
                  placeholder='cve, exposure'
                />
              </div>
              <div className='flex flex-col gap-1.5'>
                <Label>扫描 severity</Label>
                <div className='flex flex-wrap gap-1.5'>
                  {SEVERITY_OPTIONS.map((option) => {
                    const active = severities.includes(option.value)
                    return (
                      <Button
                        key={option.value}
                        type='button'
                        size='sm'
                        variant={active ? 'default' : 'outline'}
                        className='h-8'
                        aria-pressed={active}
                        onClick={() => toggleSeverity(option.value)}
                      >
                        {option.label}
                      </Button>
                    )
                  })}
                </div>
              </div>
            </div>
          </div>

          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              onClick={() => onOpenChange(false)}
              disabled={submitting}
            >
              取消
            </Button>
            <Button
              type='button'
              onClick={() => void submit(false)}
              disabled={!canSubmit || submitting}
            >
              {submitting ? (
                <>
                  <LoaderCircleIcon className='animate-spin' />
                  创建中…
                </>
              ) : (
                '开始巡航'
              )}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title='确认开始风险巡航？'
        desc={
          estimate
            ? `预计 ${formatCount(estimate.targets)} 个目标 / ${formatCount(
                estimate.addresses
              )} 个地址，预估时长 ${formatNsDuration(estimate.est_duration)}。`
            : '该操作将创建漏洞扫描任务。'
        }
        confirmText='确认'
        isLoading={submitting}
        handleConfirm={() => {
          setConfirmOpen(false)
          void submit(true)
        }}
      />
    </>
  )
}
