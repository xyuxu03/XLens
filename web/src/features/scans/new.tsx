import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { z } from 'zod'
import { useForm, useWatch, type FieldErrors } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { getRouteApi, useBlocker } from '@tanstack/react-router'
import {
  fetchCreateBatch,
  fetchCreateDiscovery,
  fetchEstimateScan,
  fetchListPolicies,
  queryKeys,
} from '@/api'
import {
  AlertCircleIcon,
  ArrowLeftIcon,
  GaugeIcon,
  PlayIcon,
  SparklesIcon,
  XIcon,
} from 'lucide-react'
import { toast } from 'sonner'
import { formatCount, formatNsDuration } from '@/lib/format'
import { getErrorMessage } from '@/lib/handle-server-error'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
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
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { Main } from '@/components/layout/main'
import { PageHeader } from '@/components/shared'
import {
  useBackendCapabilities,
  useProjectOptions,
  useStrategies,
} from './query'
import {
  estimateReasonText,
  executionLabel,
  parseTargets,
  SCAN_CREATE_COPY,
  strategyDescription,
  strategyVisual,
} from './utils'

const route = getRouteApi('/_authenticated/scans/new')

const createScanSchema = z.object({
  projectId: z.string().min(1, '请选择项目'),
  name: z.string().trim().max(120, '任务名称过长'),
  targetsText: z
    .string()
    .trim()
    .min(1, '请输入至少一个扫描目标')
    .refine((value) => parseTargets(value).length > 0, '请输入有效的扫描目标'),
  strategy: z.string().min(1, '请选择发现策略'),
  preset: z.string().min(1, '请选择规则预设'),
  execution: z.enum(['auto', 'single', 'split']),
  tags: z.string(),
  severities: z.string(),
  brute: z.boolean(),
  dast: z.boolean(),
})

type CreateScanForm = z.infer<typeof createScanSchema>

const BRUTE_STRATEGIES = new Set(['subdomain', 'web', 'full', 'vuln'])

/**
 * Radix Select 不接受空字符串作为受控值：值为空时用哨兵占位，
 * 避免挂载时用空值回写表单、把自动选中的项目/预设清空。
 */
const SELECT_EMPTY = '__empty__'

/** 预设的后端值保持英文，界面只展示中文档位名 */
const PRESET_LABELS: Record<string, string> = {
  normal: '标准',
  stealth: '隐蔽',
  aggressive: '激进',
  custom: '自定义',
}

type ConfirmState =
  | { kind: 'single'; estimate: Api.Policy.ExpansionEstimate }
  | {
      kind: 'batch'
      estimates: Array<{
        target: string
        estimate: Api.Policy.ExpansionEstimate
      }>
    }

function splitList(text: string): string[] {
  return text
    .split(/[,，\s]+/)
    .map((item) => item.trim())
    .filter(Boolean)
}

export function ScanCreate() {
  const navigate = route.useNavigate()
  const search = route.useSearch()

  const projectsQuery = useProjectOptions()
  const strategiesQuery = useStrategies()
  const capabilitiesQuery = useBackendCapabilities()
  const policiesQuery = useQuery({
    queryKey: queryKeys.meta.policyPresets(),
    queryFn: fetchListPolicies,
    staleTime: 5 * 60_000,
  })

  const projects = useMemo(() => projectsQuery.data ?? [], [projectsQuery.data])
  const strategies = useMemo(() => {
    // 后端 map 迭代顺序不稳定，按产品推荐顺序固定展示
    const order = ['subdomain', 'web', 'network', 'full', 'tls', 'vuln']
    const rank = (name: string) => {
      const index = order.indexOf(name)
      return index === -1 ? order.length : index
    }
    const list = strategiesQuery.data?.strategies ?? []
    return [...list].sort((a, b) => rank(a.name) - rank(b.name))
  }, [strategiesQuery.data])
  const presets = useMemo(
    () => policiesQuery.data?.presets ?? [],
    [policiesQuery.data]
  )
  const capabilities = capabilitiesQuery.data

  const form = useForm<CreateScanForm>({
    resolver: zodResolver(createScanSchema),
    defaultValues: {
      projectId: search.project_id ?? '',
      name: '',
      targetsText: '',
      strategy: '',
      preset: '',
      execution: 'auto',
      tags: '',
      severities: '',
      brute: true,
      dast: false,
    },
  })

  const projectId = useWatch({ control: form.control, name: 'projectId' })
  const strategy = useWatch({ control: form.control, name: 'strategy' })
  const execution = useWatch({ control: form.control, name: 'execution' })
  const targetsText = useWatch({ control: form.control, name: 'targetsText' })
  const brute = useWatch({ control: form.control, name: 'brute' })

  const selectedProject = projects.find((project) => project.id === projectId)
  const scopeText = useMemo(
    () =>
      [
        ...(selectedProject?.scope_domains ?? []),
        ...(selectedProject?.scope_cidrs ?? []),
      ].join('\n'),
    [selectedProject]
  )

  // 项目 Scope 自动带入：只在本字段为空或仍是上次自动带入值时覆盖
  const autoTargetsRef = useRef('')
  useEffect(() => {
    if (!scopeText) return
    const current = form.getValues('targetsText')
    if (current.trim() === '' || current === autoTargetsRef.current) {
      autoTargetsRef.current = scopeText
      form.setValue('targetsText', scopeText, {
        shouldValidate: false,
        shouldDirty: false,
      })
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [projectId, scopeText])

  // 项目/策略/预设默认值：数据到达后补一次（不标记为用户脏输入）
  useEffect(() => {
    if (!form.getValues('projectId') && projects.length)
      form.setValue('projectId', projects[0]!.id, {
        shouldDirty: false,
        shouldValidate: false,
      })
  }, [projects, form])

  useEffect(() => {
    if (form.getValues('strategy')) return
    if (!strategies.length) return
    const preferred = strategies.find((item) => item.name === 'web')
    form.setValue('strategy', preferred?.name ?? strategies[0]!.name, {
      shouldDirty: false,
      shouldValidate: false,
    })
  }, [strategies, form])

  useEffect(() => {
    if (form.getValues('preset')) return
    if (!presets.length) return
    const preferred = presets.includes('normal') ? 'normal' : presets[0]!
    form.setValue('preset', preferred, {
      shouldDirty: false,
      shouldValidate: false,
    })
  }, [presets, form])

  // 深链 preset 参数
  useEffect(() => {
    const preset = search.preset
    if (preset && presets.includes(preset))
      form.setValue('preset', preset, {
        shouldDirty: false,
        shouldValidate: false,
      })
  }, [search.preset, presets, form])

  const targets = useMemo(() => parseTargets(targetsText), [targetsText])
  const isVuln = strategy === 'vuln'
  const supportsBrute = BRUTE_STRATEGIES.has(strategy)
  const hasAdvanced = isVuln || supportsBrute
  const vulnUnavailable = capabilities?.vuln_configured === false

  const resolvedExecution =
    execution === 'auto' ? (targets.length > 1 ? 'split' : 'single') : execution

  const [submitting, setSubmitting] = useState(false)
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [confirmState, setConfirmState] = useState<ConfirmState | null>(null)
  const [estimating, setEstimating] = useState(false)
  const [estimatePreview, setEstimatePreview] =
    useState<Api.Policy.ExpansionEstimate | null>(null)
  const submittingRef = useRef(false)
  const estimatingRef = useRef(false)
  const allowLeaveRef = useRef(false)
  const dirtyRef = useRef(false)
  const isDirty = form.formState.isDirty

  useEffect(() => {
    dirtyRef.current = isDirty && !submitting
  }, [isDirty, submitting])

  // 离开浏览器/刷新时提醒未保存（草稿不写入本地存储，避免敏感目标残留）
  useEffect(() => {
    const onBeforeUnload = (event: BeforeUnloadEvent) => {
      if (!dirtyRef.current || allowLeaveRef.current) return
      event.preventDefault()
      event.returnValue = ''
    }
    window.addEventListener('beforeunload', onBeforeUnload)
    return () => window.removeEventListener('beforeunload', onBeforeUnload)
  }, [])

  const shouldBlockFn = useCallback(() => {
    if (allowLeaveRef.current || submittingRef.current) return false
    return dirtyRef.current
  }, [])

  const blocker = useBlocker({
    shouldBlockFn,
    enableBeforeUnload: false,
    withResolver: true,
  })

  function buildParams(): Api.Meta.DiscoveryParams {
    const values = form.getValues()
    const params: Api.Meta.DiscoveryParams = {}
    if (isVuln) {
      const tags = splitList(values.tags)
      if (tags.length) params.tags = tags
      const severities = splitList(values.severities).map((item) =>
        item.toLowerCase()
      )
      if (severities.length) params.severities = severities
      if (values.dast) params.dast = true
    }
    if (supportsBrute && !values.brute) params.no_brute = true
    return params
  }

  async function previewEstimate() {
    if (estimatingRef.current) return
    if (!targets.length) {
      setSubmitError('请先输入至少一个扫描目标')
      return
    }
    estimatingRef.current = true
    setEstimating(true)
    setSubmitError(null)
    try {
      const result = await fetchEstimateScan({
        project_id: form.getValues('projectId'),
        targets,
        strategy: form.getValues('strategy'),
        preset: form.getValues('preset') as Api.Policy.PolicyPreset,
        params: buildParams(),
      })
      setEstimatePreview(result.estimate ?? null)
      if (!result.estimate) setSubmitError('暂未获取到范围预估，请稍后重试')
    } catch (error) {
      setSubmitError(getErrorMessage(error, '范围预估失败'))
    } finally {
      estimatingRef.current = false
      setEstimating(false)
    }
  }

  async function submit(confirm: boolean) {
    if (submittingRef.current) return
    const values = form.getValues()
    const parsed = parseTargets(values.targetsText)
    if (!parsed.length) {
      setSubmitError('请输入至少一个扫描目标')
      return
    }
    submittingRef.current = true
    setSubmitting(true)
    setSubmitError(null)
    const payload = {
      project_id: values.projectId,
      name: values.name.trim() || undefined,
      targets: parsed,
      strategy: values.strategy,
      preset: values.preset as Api.Policy.PolicyPreset,
      params: buildParams(),
      confirm,
    }
    try {
      if (resolvedExecution === 'split') {
        const view = await fetchCreateBatch(payload)
        if (view.requires_confirmation && !confirm) {
          const estimates = Object.entries(view.estimates ?? {})
            .filter(
              ([, result]) => result?.requires_confirmation && result.estimate
            )
            .map(([target, result]) => ({
              target,
              estimate: result.estimate!,
            }))
          setConfirmState({ kind: 'batch', estimates })
          return
        }
        const started = view.scans.length
        if (!started) {
          setSubmitError('没有任务被创建，请检查目标是否在项目范围内')
          return
        }
        toast.success(`已拆分为 ${started} 个任务`)
        allowLeaveRef.current = true
        await navigate({
          to: '/scans',
          search: view.batch?.id ? { batch_id: view.batch.id } : {},
          viewTransition: true,
        })
        return
      }

      const result = await fetchCreateDiscovery(payload)
      if (result.requires_confirmation && !confirm) {
        if (result.estimate)
          setConfirmState({ kind: 'single', estimate: result.estimate })
        else setSubmitError('需要二次确认，但暂未获取到范围信息')
        return
      }
      if (!result.scan) {
        setSubmitError('任务创建失败：未返回任务信息')
        return
      }
      toast.success('扫描任务已启动')
      allowLeaveRef.current = true
      await navigate({
        to: '/scans/$scanId',
        params: { scanId: String(result.scan.seq) },
        viewTransition: true,
      })
    } catch (error) {
      setSubmitError(getErrorMessage(error, '创建扫描任务失败'))
    } finally {
      submittingRef.current = false
      setSubmitting(false)
    }
  }

  const FIELD_ORDER = [
    'projectId',
    'targetsText',
    'strategy',
    'preset',
    'name',
  ] as const

  const onInvalid = (errors: FieldErrors<CreateScanForm>) => {
    const first = FIELD_ORDER.find((field) => errors[field])
    if (first) {
      requestAnimationFrame(() => {
        const element =
          document.getElementById(first) ??
          document.querySelector<HTMLElement>(`[name="${first}"]`)
        element?.scrollIntoView({ block: 'center', behavior: 'smooth' })
        form.setFocus(first)
      })
    }
    setSubmitError('请检查表单中标红的必填项后再提交')
  }

  // eslint-disable-next-line react-hooks/refs
  const onSubmit = form.handleSubmit(() => void submit(false), onInvalid)

  const confirmCount =
    confirmState?.kind === 'batch'
      ? confirmState.estimates.length
      : confirmState
        ? 1
        : 0

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='新建扫描任务'
        description='选择项目、扫描目标和策略'
        breadcrumbs={[
          { label: '扫描任务', href: '/scans' },
          { label: '新建任务' },
        ]}
        actions={
          <Button
            type='button'
            variant='outline'
            size='sm'
            disabled={submitting}
            onClick={() =>
              void navigate({ to: '/scans', viewTransition: true })
            }
          >
            <ArrowLeftIcon />
            返回列表
          </Button>
        }
      />

      <Form {...form}>
        <form
          onSubmit={(event) => {
            void onSubmit(event)
          }}
          className='flex flex-col gap-4'
        >
          <Card>
            <CardHeader>
              <CardTitle>任务信息</CardTitle>
              <CardDescription>
                {SCAN_CREATE_COPY.targetDescription}
              </CardDescription>
            </CardHeader>
            <CardContent className='grid gap-4 sm:grid-cols-2'>
              <FormField
                control={form.control}
                name='projectId'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>项目</FormLabel>
                    <Select
                      value={field.value || SELECT_EMPTY}
                      onValueChange={(value) => {
                        // 挂载时 Radix 会回写空值；忽略它，避免清空自动选中的项目
                        if (!value || value === SELECT_EMPTY) return
                        field.onChange(value)
                      }}
                      disabled={projectsQuery.isLoading}
                    >
                      <FormControl>
                        <SelectTrigger className='w-full' aria-label='选择项目'>
                          <SelectValue placeholder='选择项目'>
                            <span>{selectedProject?.name}</span>
                          </SelectValue>
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        {projects.map((project) => (
                          <SelectItem key={project.id} value={project.id}>
                            {project.name}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='name'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>任务名称</FormLabel>
                    <FormControl>
                      <Input
                        {...field}
                        placeholder='例如：某集团外部暴露面'
                        aria-label='任务名称'
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <div className='sm:col-span-2'>
                <FormField
                  control={form.control}
                  name='targetsText'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>扫描目标</FormLabel>
                      <FormControl>
                        <Textarea
                          {...field}
                          rows={6}
                          className='font-mono text-sm'
                          placeholder={
                            'example.com\napi.example.com\n1.2.3.0/24'
                          }
                          aria-label='扫描目标'
                        />
                      </FormControl>
                      <FormDescription className='flex flex-wrap items-center gap-2'>
                        <span>
                          {targets.length
                            ? `将创建 ${targets.length} 个目标`
                            : SCAN_CREATE_COPY.targetPlaceholder}
                        </span>
                        {scopeText ? (
                          <>
                            <span className='text-muted-foreground'>·</span>
                            <span>项目范围已自动带入，可在上方修改</span>
                            <Button
                              type='button'
                              variant='link'
                              size='sm'
                              className='h-auto px-0'
                              onClick={() => {
                                autoTargetsRef.current = ''
                                form.setValue('targetsText', '')
                              }}
                            >
                              <XIcon />
                              清除
                            </Button>
                          </>
                        ) : null}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>扫描策略</CardTitle>
              <CardDescription>
                {SCAN_CREATE_COPY.strategyCardDescription}
              </CardDescription>
            </CardHeader>
            <CardContent className='flex flex-col gap-4'>
              <FormField
                control={form.control}
                name='strategy'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>发现策略</FormLabel>
                    <FormControl>
                      <RadioGroup
                        value={field.value}
                        onValueChange={field.onChange}
                        className='grid gap-2 sm:grid-cols-2 lg:grid-cols-3'
                      >
                        {strategies.map((item) => {
                          const visual = strategyVisual(item.name)
                          const Icon = visual.icon
                          const disabled =
                            item.name === 'vuln' && vulnUnavailable
                          return (
                            <Label
                              key={item.name}
                              htmlFor={`strategy-${item.name}`}
                              className={cn(
                                'flex cursor-pointer items-start gap-3 rounded-lg border p-3 transition-colors hover:bg-muted/50',
                                field.value === item.name &&
                                  'border-primary bg-primary/5',
                                disabled && 'cursor-not-allowed opacity-50'
                              )}
                            >
                              <RadioGroupItem
                                id={`strategy-${item.name}`}
                                value={item.name}
                                disabled={disabled}
                                className='mt-0.5'
                              />
                              <span className='min-w-0'>
                                <span className='flex items-center gap-1.5 font-medium'>
                                  <Icon
                                    aria-hidden='true'
                                    className={cn('size-4', visual.className)}
                                  />
                                  {item.title}
                                  {disabled ? (
                                    <span className='text-xs text-destructive'>
                                      不可用
                                    </span>
                                  ) : null}
                                </span>
                                <span className='mt-1 block text-xs leading-relaxed text-muted-foreground'>
                                  {strategyDescription(item.name)}
                                </span>
                              </span>
                            </Label>
                          )
                        })}
                      </RadioGroup>
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              {isVuln ? (
                <FormField
                  control={form.control}
                  name='dast'
                  render={({ field }) => (
                    <FormItem className='flex flex-row items-start justify-between gap-4 rounded-lg border bg-muted/30 p-3'>
                      <div className='space-y-1'>
                        <FormLabel>{SCAN_CREATE_COPY.dastLabel}</FormLabel>
                        <FormDescription>
                          {SCAN_CREATE_COPY.dastDescription}
                        </FormDescription>
                      </div>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                          aria-label='深度注入检测'
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
              ) : null}

              <div className='grid gap-4 sm:grid-cols-2'>
                <FormField
                  control={form.control}
                  name='preset'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>规则预设</FormLabel>
                      <Select
                        value={field.value || SELECT_EMPTY}
                        onValueChange={(value) => {
                          // 同上：忽略挂载期的空值回写
                          if (!value || value === SELECT_EMPTY) return
                          field.onChange(value)
                        }}
                        disabled={policiesQuery.isLoading}
                      >
                        <FormControl>
                          <SelectTrigger
                            className='w-full'
                            aria-label='规则预设'
                          >
                            <SelectValue placeholder='选择规则预设' />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          {presets.map((preset) => (
                            <SelectItem key={preset} value={preset}>
                              {PRESET_LABELS[preset] ?? preset}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <FormDescription>
                        {SCAN_CREATE_COPY.presetDescription}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <div className='flex items-end'>
                  <Button
                    type='button'
                    variant='outline'
                    onClick={() => void previewEstimate()}
                    disabled={estimating || !targets.length}
                  >
                    <GaugeIcon className={estimating ? 'animate-pulse' : ''} />
                    预估范围
                  </Button>
                </div>
              </div>

              {estimatePreview ? (
                <Alert>
                  <SparklesIcon />
                  <AlertTitle>范围预估</AlertTitle>
                  <AlertDescription>
                    将覆盖 {formatCount(estimatePreview.addresses)} 个地址、
                    {formatCount(estimatePreview.targets)} 个目标，预计耗时{' '}
                    {formatNsDuration(estimatePreview.est_duration)}。
                    {estimatePreview.reasons?.length ? (
                      <span className='mt-1 block text-xs'>
                        {estimateReasonText(estimatePreview.reasons)}
                      </span>
                    ) : null}
                  </AlertDescription>
                </Alert>
              ) : null}

              {vulnUnavailable ? (
                <Alert>
                  <AlertCircleIcon />
                  <AlertTitle>能力提示</AlertTitle>
                  <AlertDescription>
                    {SCAN_CREATE_COPY.vulnUnavailable}
                  </AlertDescription>
                </Alert>
              ) : null}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>执行方式</CardTitle>
              <CardDescription>
                多目标默认拆分为独立任务：单个目标失败或停止不会影响其他目标。
              </CardDescription>
            </CardHeader>
            <CardContent className='flex flex-col gap-3'>
              <FormField
                control={form.control}
                name='execution'
                render={({ field }) => (
                  <FormItem>
                    <FormControl>
                      <RadioGroup
                        value={field.value}
                        onValueChange={field.onChange}
                        className='grid gap-2 sm:grid-cols-3'
                      >
                        {[
                          {
                            value: 'auto',
                            title: '自动',
                            desc: '单目标合并，多目标拆分',
                          },
                          {
                            value: 'single',
                            title: '合并为一个任务',
                            desc: '所有目标在同一任务中执行',
                          },
                          {
                            value: 'split',
                            title: '按目标拆分',
                            desc: '每个目标独立生命周期',
                          },
                        ].map((option) => (
                          <Label
                            key={option.value}
                            htmlFor={`execution-${option.value}`}
                            className={cn(
                              'flex cursor-pointer items-start gap-3 rounded-lg border p-3 transition-colors hover:bg-muted/50',
                              field.value === option.value &&
                                'border-primary bg-primary/5'
                            )}
                          >
                            <RadioGroupItem
                              id={`execution-${option.value}`}
                              value={option.value}
                              className='mt-0.5'
                            />
                            <span>
                              <span className='font-medium'>
                                {option.title}
                              </span>
                              <span className='mt-1 block text-xs text-muted-foreground'>
                                {option.desc}
                              </span>
                            </span>
                          </Label>
                        ))}
                      </RadioGroup>
                    </FormControl>
                  </FormItem>
                )}
              />
              <p className='text-sm text-muted-foreground'>
                {targets.length
                  ? resolvedExecution === 'split'
                    ? executionLabel(targets.length)
                    : targets.length > 1
                      ? `合并为一个任务，包含 ${targets.length} 个目标`
                      : executionLabel(1)
                  : '输入目标后显示执行方式摘要'}
              </p>
            </CardContent>
          </Card>

          {hasAdvanced ? (
            <Card>
              <Collapsible defaultOpen={false}>
                <CardHeader>
                  <CollapsibleTrigger className='flex w-full items-center justify-between text-start'>
                    <div>
                      <CardTitle>高级设置</CardTitle>
                      <CardDescription className='mt-1'>
                        留空表示使用策略默认值。
                      </CardDescription>
                    </div>
                    <span className='text-sm text-muted-foreground'>展开</span>
                  </CollapsibleTrigger>
                </CardHeader>
                <CollapsibleContent>
                  <CardContent className='flex flex-col gap-4'>
                    {isVuln ? (
                      <>
                        <FormField
                          control={form.control}
                          name='tags'
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>漏洞模板标签</FormLabel>
                              <FormControl>
                                <Input
                                  {...field}
                                  placeholder={SCAN_CREATE_COPY.tagPlaceholder}
                                  aria-label='漏洞模板标签'
                                />
                              </FormControl>
                              <FormMessage />
                            </FormItem>
                          )}
                        />
                        <FormField
                          control={form.control}
                          name='severities'
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>风险等级过滤</FormLabel>
                              <FormControl>
                                <Input
                                  {...field}
                                  placeholder={
                                    SCAN_CREATE_COPY.severityPlaceholder
                                  }
                                  aria-label='风险等级过滤'
                                />
                              </FormControl>
                              <FormMessage />
                            </FormItem>
                          )}
                        />
                      </>
                    ) : null}

                    {supportsBrute ? (
                      <FormField
                        control={form.control}
                        name='brute'
                        render={({ field }) => (
                          <FormItem className='flex flex-row items-center justify-between rounded-lg border p-3'>
                            <div className='space-y-0.5'>
                              <FormLabel>主动子域枚举</FormLabel>
                              <FormDescription>
                                {SCAN_CREATE_COPY.bruteDescription}
                              </FormDescription>
                            </div>
                            <FormControl>
                              <Switch
                                checked={field.value}
                                onCheckedChange={field.onChange}
                                aria-label='主动子域枚举'
                              />
                            </FormControl>
                          </FormItem>
                        )}
                      />
                    ) : null}
                    <p className='text-xs text-muted-foreground'>
                      当前：{brute ? '主动枚举子域名' : '只使用已有情报'}
                    </p>
                  </CardContent>
                </CollapsibleContent>
              </Collapsible>
            </Card>
          ) : null}

          {submitError ? (
            <Alert variant='destructive' role='alert'>
              <AlertCircleIcon />
              <AlertTitle>无法创建任务</AlertTitle>
              <AlertDescription>{submitError}</AlertDescription>
            </Alert>
          ) : null}

          <div className='sticky bottom-0 z-10 flex flex-wrap items-center justify-end gap-2 border-t bg-background pt-3'>
            <Button
              type='button'
              variant='outline'
              onClick={() =>
                void navigate({ to: '/scans', viewTransition: true })
              }
              disabled={submitting}
            >
              取消
            </Button>
            <Button type='submit' disabled={submitting}>
              {submitting ? (
                '创建中…'
              ) : (
                <>
                  <PlayIcon />
                  开始扫描
                </>
              )}
            </Button>
          </div>
        </form>
      </Form>

      <ConfirmDialog
        open={confirmState !== null}
        onOpenChange={(open) => {
          if (!open) setConfirmState(null)
        }}
        title='目标范围较大，确认继续？'
        desc={
          <div className='space-y-3 text-sm text-muted-foreground'>
            {confirmState?.kind === 'batch' ? (
              confirmState.estimates.length ? (
                confirmState.estimates.map((item) => (
                  <div key={item.target} className='space-y-1'>
                    <p className='font-mono break-all text-foreground'>
                      {item.target}
                    </p>
                    <p>
                      将覆盖{' '}
                      <b className='text-foreground tabular-nums'>
                        {formatCount(item.estimate.addresses)}
                      </b>{' '}
                      个地址、
                      <b className='text-foreground tabular-nums'>
                        {formatCount(item.estimate.targets)}
                      </b>{' '}
                      个目标，预计耗时{' '}
                      <b className='text-foreground'>
                        {formatNsDuration(item.estimate.est_duration)}
                      </b>
                      。
                    </p>
                    {item.estimate.reasons?.length ? (
                      <p className='text-xs'>
                        {estimateReasonText(item.estimate.reasons)}
                      </p>
                    ) : null}
                  </div>
                ))
              ) : (
                <p>将按多个目标创建独立任务。</p>
              )
            ) : confirmState?.kind === 'single' ? (
              <div className='space-y-2'>
                <p>
                  该任务将覆盖{' '}
                  <b className='text-foreground tabular-nums'>
                    {formatCount(confirmState.estimate.addresses)}
                  </b>{' '}
                  个地址、
                  <b className='text-foreground tabular-nums'>
                    {formatCount(confirmState.estimate.targets)}
                  </b>{' '}
                  个目标，预计耗时{' '}
                  <b className='text-foreground'>
                    {formatNsDuration(confirmState.estimate.est_duration)}
                  </b>
                  。
                </p>
                {confirmState.estimate.reasons?.length ? (
                  <p className='text-xs'>
                    {estimateReasonText(confirmState.estimate.reasons)}
                  </p>
                ) : null}
              </div>
            ) : null}
            <p className='text-xs'>
              这是安全 / 法律约束下的二次确认，确认后将按上述目标创建任务。
            </p>
            {confirmCount > 0 ? (
              <span className='sr-only'>共 {confirmCount} 项范围预估</span>
            ) : null}
          </div>
        }
        confirmText='确认开始'
        isLoading={submitting}
        handleConfirm={() => {
          setConfirmState(null)
          void submit(true)
        }}
      />

      {blocker.status === 'blocked' ? (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open) blocker.reset?.()
          }}
          title='放弃未保存的扫描任务？'
          desc='表单中的项目、目标和策略配置尚未提交；离开后这些内容不会保存，敏感目标也不会写入本地草稿。'
          confirmText='放弃并离开'
          destructive
          handleConfirm={() => {
            allowLeaveRef.current = true
            blocker.proceed?.()
          }}
        />
      ) : null}

      <span className='sr-only' aria-live='polite'>
        {targets.length ? `已输入 ${targets.length} 个目标` : ''}
      </span>
    </Main>
  )
}
