import { useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import {
  fetchAssetScreenshot,
  fetchCaptureScreenshot,
  fetchCreateFalsePositive,
  fetchGetAssetGraph,
  fetchICP,
  fetchUpdateAssetTags,
  queryKeys,
} from '@/api'
import {
  CameraIcon,
  CopyIcon,
  ExternalLinkIcon,
  PlusIcon,
  XIcon,
} from 'lucide-react'
import { toast } from 'sonner'
import { formatDateTime } from '@/lib/format'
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
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import {
  CopyableText,
  DetailSheet,
  EvidenceViewer,
  KeyValueList,
  SeverityBadge,
} from '@/components/shared'
import { profileKindForAssetType } from '../utils'

const PRESET_TAGS = ['待测试', '入口', '高价值']

const RELATION_LABELS: Record<string, string> = {
  subdomain_of: '子域属于',
  cnames_to: 'CNAME 指向',
  resolves_to: '解析到',
  binds_on: '绑定于',
  listens_on: '监听于',
  served_by: '由…提供服务',
  belongs_to: '归属于',
  uses_tech: '使用技术',
  has_vuln: '存在漏洞',
  issued_for: '签发给',
  announced_by: '由…宣告',
  protected_by: '受…防护',
}

const SCREENSHOT_TYPES = new Set([
  'webapp',
  'url',
  'endpoint',
  'domain',
  'subdomain',
  'service',
  'port',
])
const ICP_TYPES = new Set(['domain', 'subdomain', 'webapp', 'url'])

function safeHttpUrl(value: unknown): string | null {
  if (typeof value !== 'string' || !value) return null
  try {
    const url = new URL(value)
    return url.protocol === 'http:' || url.protocol === 'https:'
      ? url.toString()
      : null
  } catch {
    return null
  }
}

function textOf(value: unknown): string {
  if (value === undefined || value === null) return ''
  return typeof value === 'string' ? value : String(value)
}

type AssetDetailSheetProps = {
  asset: Api.Asset.Asset | null
  canWrite: boolean
  onOpenChange: (open: boolean) => void
}

/** 资产详情侧滑：概览、属性、关联、截图、ICP、漏洞证据与误报 */
export function AssetDetailSheet({
  asset,
  canWrite,
  onOpenChange,
}: AssetDetailSheetProps) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [tags, setTags] = useState<string[]>(asset?.tags ?? [])
  const [draft, setDraft] = useState('')
  const [screenshotUrl, setScreenshotUrl] = useState('')
  const screenshotUrlRef = useRef('')
  const [capturing, setCapturing] = useState(false)
  const [icp, setIcp] = useState<Api.Enrich.ICPResult | null>(null)
  const [icpLoading, setIcpLoading] = useState(false)
  const [icpError, setIcpError] = useState('')
  const [suppressOpen, setSuppressOpen] = useState(false)
  const [suppressForm, setSuppressForm] = useState({
    target: '',
    matcher: '',
    reason: '',
  })

  const isVuln = asset?.type === 'vulnerability'
  const canScreenshot = !!asset && SCREENSHOT_TYPES.has(asset.type) && !isVuln
  const canICP = !!asset && ICP_TYPES.has(asset.type)
  const icpDomain = useMemo(() => {
    if (!asset) return ''
    const match = asset.value.match(/^(?:[a-z]+:\/\/)?([^/:?#]+)/i)
    return (match?.[1] ?? '').replace(/\.$/, '')
  }, [asset])

  // 关闭/切换资产时释放截图 object URL
  useEffect(
    () => () => {
      if (screenshotUrlRef.current) {
        URL.revokeObjectURL(screenshotUrlRef.current)
        screenshotUrlRef.current = ''
      }
    },
    []
  )

  function replaceScreenshotUrl(url: string) {
    if (screenshotUrlRef.current) URL.revokeObjectURL(screenshotUrlRef.current)
    screenshotUrlRef.current = url
    setScreenshotUrl(url)
  }

  const graphQuery = useQuery({
    queryKey: queryKeys.assets.graph(asset?.id ?? ''),
    queryFn: () => fetchGetAssetGraph(asset!.id),
    enabled: Boolean(asset?.id),
  })

  const graphGroups = useMemo(() => {
    const graph = graphQuery.data
    if (!graph) return []
    const byId = new Map(graph.peers.map((peer) => [peer.id, peer]))
    const grouped = new Map<string, Api.Asset.Asset[]>()
    for (const edge of graph.edges) {
      const other =
        edge.src_id === graph.asset.id
          ? byId.get(edge.dst_id)
          : byId.get(edge.src_id)
      if (!other) continue
      const list = grouped.get(edge.relation) ?? []
      if (!list.some((item) => item.id === other.id)) list.push(other)
      grouped.set(edge.relation, list)
    }
    return [...grouped.entries()].map(([relation, peers]) => ({
      relation,
      peers,
    }))
  }, [graphQuery.data])

  const tagMutation = useMutation({
    mutationFn: ({ add, remove }: { add: string[]; remove: string[] }) =>
      fetchUpdateAssetTags(asset!.id, add, remove),
    onSuccess: async () => {
      toast.success('标签已保存')
      await queryClient.invalidateQueries({ queryKey: queryKeys.assets.all })
    },
    onError: (error) => toast.error(getErrorMessage(error, '标签保存失败')),
  })

  const suppressMutation = useMutation({
    mutationFn: () =>
      fetchCreateFalsePositive({
        project_id: asset?.project_id,
        template_id: textOf(asset?.attrs?.template_id),
        target: suppressForm.target,
        matcher: suppressForm.matcher || undefined,
        reason: suppressForm.reason || undefined,
      }),
    onSuccess: async () => {
      toast.success('已加入误报黑名单')
      setSuppressOpen(false)
      await queryClient.invalidateQueries({ queryKey: queryKeys.assets.all })
    },
    onError: (error) => toast.error(getErrorMessage(error, '标记误报失败')),
  })

  const items = useMemo(
    () =>
      asset
        ? [
            {
              id: 'id',
              label: '资产 ID',
              value: (
                <CopyableText
                  value={asset.id}
                  label='资产 ID'
                  className='font-mono text-xs'
                />
              ),
            },
            {
              id: 'type',
              label: '类型',
              value: <span className='font-mono'>{asset.type}</span>,
            },
            { id: 'source', label: '来源', value: asset.source || '—' },
            {
              id: 'project',
              label: '所属项目',
              value: (
                <span className='font-mono text-xs'>{asset.project_id}</span>
              ),
            },
            {
              id: 'scan',
              label: '来源扫描',
              value: asset.source_scan_id ? (
                <span className='font-mono text-xs'>
                  {asset.source_scan_id}
                </span>
              ) : (
                '—'
              ),
            },
            {
              id: 'first',
              label: '首次发现',
              value: formatDateTime(asset.first_seen),
            },
            {
              id: 'last',
              label: '最近发现',
              value: formatDateTime(asset.last_seen),
            },
          ]
        : [],
    [asset]
  )

  function addTag(value: string) {
    const tag = value.trim()
    if (!tag || tags.includes(tag)) return
    setTags((prev) => [...prev, tag])
  }

  function saveTags() {
    if (!asset) return
    const before = new Set(asset.tags ?? [])
    const after = new Set(tags)
    const add = [...after].filter((tag) => !before.has(tag))
    const remove = [...before].filter((tag) => !after.has(tag))
    if (!add.length && !remove.length) {
      toast.info('标签没有变化')
      return
    }
    tagMutation.mutate({ add, remove })
  }

  async function capture(fullPage: boolean) {
    if (!asset) return
    setCapturing(true)
    try {
      await fetchCaptureScreenshot(asset.project_id, asset.id, fullPage)
      const blob = await fetchAssetScreenshot(asset.id)
      if (!blob.size) {
        toast.info('截图任务已提交，请稍后重新加载')
        return
      }
      replaceScreenshotUrl(URL.createObjectURL(blob))
      toast.success('截图已生成')
    } catch (error) {
      toast.error(getErrorMessage(error, '截图失败'))
    } finally {
      setCapturing(false)
    }
  }

  async function loadScreenshot() {
    if (!asset) return
    setCapturing(true)
    try {
      const blob = await fetchAssetScreenshot(asset.id)
      if (!blob.size) {
        toast.info('该资产还没有截图')
        return
      }
      replaceScreenshotUrl(URL.createObjectURL(blob))
    } catch {
      toast.info('该资产还没有截图')
    } finally {
      setCapturing(false)
    }
  }

  async function lookupICP() {
    if (!icpDomain) return
    setIcpLoading(true)
    setIcpError('')
    try {
      setIcp(await fetchICP(icpDomain))
    } catch (error) {
      setIcpError(getErrorMessage(error, 'ICP 查询失败'))
    } finally {
      setIcpLoading(false)
    }
  }

  function openSuppress() {
    if (!asset) return
    setSuppressForm({
      target: textOf(
        asset.attrs?.matched_url ??
          asset.value.split('@').slice(1).join('@') ??
          ''
      ),
      matcher: textOf(asset.attrs?.matcher),
      reason: '',
    })
    setSuppressOpen(true)
  }

  const references = useMemo(() => {
    const raw = asset?.attrs?.reference
    return Array.isArray(raw) ? raw.map((item) => String(item)) : []
  }, [asset])
  const templateUrl = safeHttpUrl(asset?.attrs?.template_url)
  const curl = textOf(asset?.attrs?.curl)
  const request = textOf(asset?.attrs?.request)
  const response = textOf(asset?.attrs?.response)

  return (
    <>
      <DetailSheet
        open={asset !== null}
        onOpenChange={onOpenChange}
        title={asset?.value ?? '资产详情'}
        description={
          asset ? `${asset.type} · ${asset.source || '未知来源'}` : undefined
        }
        width='2xl'
        footer={
          asset ? (
            <div className='flex justify-end gap-2'>
              <Button
                type='button'
                variant='outline'
                size='sm'
                onClick={() => {
                  void navigator.clipboard.writeText(asset.value)
                  toast.success('资产值已复制')
                }}
              >
                复制资产值
              </Button>
              <Button
                type='button'
                size='sm'
                onClick={() => onOpenChange(false)}
              >
                关闭
              </Button>
            </div>
          ) : null
        }
      >
        {asset ? (
          <Tabs defaultValue='overview' className='gap-3'>
            <TabsList className='h-auto w-full flex-wrap justify-start'>
              <TabsTrigger value='overview' className='h-8 flex-none'>
                概览
              </TabsTrigger>
              <TabsTrigger value='attrs' className='h-8 flex-none'>
                属性
              </TabsTrigger>
              <TabsTrigger value='relations' className='h-8 flex-none'>
                关联
              </TabsTrigger>
              {canScreenshot ? (
                <TabsTrigger value='screenshot' className='h-8 flex-none'>
                  截图
                </TabsTrigger>
              ) : null}
              {canICP ? (
                <TabsTrigger value='icp' className='h-8 flex-none'>
                  ICP
                </TabsTrigger>
              ) : null}
              {isVuln ? (
                <TabsTrigger value='evidence' className='h-8 flex-none'>
                  证据
                </TabsTrigger>
              ) : null}
            </TabsList>

            <TabsContent value='overview' className='mt-2 flex flex-col gap-5'>
              <KeyValueList columns={2} items={items} />
              <section className='flex flex-col gap-2'>
                <h3 className='text-sm font-medium'>标签</h3>
                {canWrite ? (
                  <div className='flex flex-col gap-2'>
                    <div className='flex flex-wrap gap-1.5'>
                      {tags.length ? (
                        tags.map((tag) => (
                          <Badge
                            key={tag}
                            variant='secondary'
                            className='gap-1'
                          >
                            {tag}
                            <button
                              type='button'
                              aria-label={`移除标签 ${tag}`}
                              onClick={() =>
                                setTags((prev) =>
                                  prev.filter((item) => item !== tag)
                                )
                              }
                              className='text-muted-foreground hover:text-foreground'
                            >
                              <XIcon className='size-3' />
                            </button>
                          </Badge>
                        ))
                      ) : (
                        <span className='text-sm text-muted-foreground'>
                          暂无标签
                        </span>
                      )}
                    </div>
                    <div className='flex flex-wrap items-center gap-2'>
                      <Input
                        value={draft}
                        onChange={(event) => setDraft(event.target.value)}
                        onKeyDown={(event) => {
                          if (event.key !== 'Enter') return
                          event.preventDefault()
                          addTag(draft)
                          setDraft('')
                        }}
                        placeholder='输入标签后回车'
                        aria-label='新增标签'
                        className='h-8 max-w-48'
                      />
                      <Button
                        type='button'
                        variant='outline'
                        size='sm'
                        onClick={() => {
                          addTag(draft)
                          setDraft('')
                        }}
                        disabled={!draft.trim()}
                      >
                        <PlusIcon />
                        添加
                      </Button>
                      <div className='flex flex-wrap gap-1'>
                        {PRESET_TAGS.filter((tag) => !tags.includes(tag)).map(
                          (tag) => (
                            <Button
                              key={tag}
                              type='button'
                              variant='ghost'
                              size='sm'
                              className='h-7 px-2 text-xs'
                              onClick={() => addTag(tag)}
                            >
                              + {tag}
                            </Button>
                          )
                        )}
                      </div>
                    </div>
                    <div>
                      <Button
                        type='button'
                        size='sm'
                        onClick={saveTags}
                        disabled={tagMutation.isPending}
                      >
                        {tagMutation.isPending ? '保存中…' : '保存标签'}
                      </Button>
                    </div>
                  </div>
                ) : tags.length ? (
                  <div className='flex flex-wrap gap-1.5'>
                    {tags.map((tag) => (
                      <Badge key={tag} variant='secondary'>
                        {tag}
                      </Badge>
                    ))}
                  </div>
                ) : (
                  <span className='text-sm text-muted-foreground'>
                    暂无标签
                  </span>
                )}
              </section>
            </TabsContent>

            <TabsContent value='attrs' className='mt-2'>
              <EvidenceViewer
                data={asset.attrs ?? {}}
                title='资产属性'
                maxHeight={440}
              />
            </TabsContent>

            <TabsContent value='relations' className='mt-2 flex flex-col gap-3'>
              <div className='flex items-center justify-between gap-2'>
                <span className='text-sm text-muted-foreground'>
                  共 {graphQuery.data?.peers.length ?? 0} 个关联资产
                </span>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  onClick={() =>
                    void navigate({
                      to: '/assets/graph',
                      search: { asset_id: asset.id },
                      viewTransition: true,
                    })
                  }
                >
                  查看完整图谱
                </Button>
              </div>
              {graphQuery.isLoading ? (
                <p className='text-sm text-muted-foreground'>加载关联…</p>
              ) : graphGroups.length ? (
                <div className='flex flex-col gap-3'>
                  {graphGroups.map((group) => (
                    <div key={group.relation} className='flex flex-col gap-1.5'>
                      <div className='flex items-center gap-2'>
                        <span className='text-xs font-medium text-muted-foreground'>
                          {RELATION_LABELS[group.relation] ?? group.relation}
                        </span>
                        <Badge
                          variant='secondary'
                          className='font-mono text-xs tabular-nums'
                        >
                          {group.peers.length}
                        </Badge>
                      </div>
                      <div className='flex flex-col gap-1'>
                        {group.peers.map((peer) => (
                          <button
                            key={peer.id}
                            type='button'
                            onClick={() =>
                              void navigate({
                                to: '/assets/profile',
                                search: {
                                  kind: profileKindForAssetType(peer.type),
                                  subject: peer.value,
                                  project_id: peer.project_id,
                                },
                                viewTransition: true,
                              })
                            }
                            className='flex items-center gap-2 rounded-md border px-2 py-1.5 text-start transition-colors hover:border-primary hover:bg-muted/50'
                          >
                            <Badge
                              variant='outline'
                              className='shrink-0 font-mono text-xs'
                            >
                              {peer.type}
                            </Badge>
                            <span className='truncate font-mono text-xs'>
                              {peer.value}
                            </span>
                          </button>
                        ))}
                      </div>
                    </div>
                  ))}
                </div>
              ) : (
                <p className='text-sm text-muted-foreground'>暂无关联资产</p>
              )}
            </TabsContent>

            {canScreenshot ? (
              <TabsContent
                value='screenshot'
                className='mt-2 flex flex-col gap-3'
              >
                <div className='flex flex-wrap gap-2'>
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    onClick={() => void loadScreenshot()}
                    disabled={capturing}
                  >
                    加载已有截图
                  </Button>
                  <Button
                    type='button'
                    size='sm'
                    onClick={() => void capture(false)}
                    disabled={capturing}
                  >
                    <CameraIcon />
                    截取视口
                  </Button>
                  <Button
                    type='button'
                    variant='secondary'
                    size='sm'
                    onClick={() => void capture(true)}
                    disabled={capturing}
                  >
                    完整页面
                  </Button>
                </div>
                {screenshotUrl ? (
                  <img
                    src={screenshotUrl}
                    alt={`${asset.value} 截图`}
                    className='w-full rounded-lg border'
                  />
                ) : (
                  <p className='text-sm text-muted-foreground'>
                    暂无截图，点击上方按钮采集。
                  </p>
                )}
              </TabsContent>
            ) : null}

            {canICP ? (
              <TabsContent value='icp' className='mt-2 flex flex-col gap-3'>
                <div className='flex items-center justify-between gap-2'>
                  <span className='font-mono text-sm text-muted-foreground'>
                    {icpDomain || '—'}
                  </span>
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    onClick={() => void lookupICP()}
                    disabled={icpLoading || !icpDomain}
                  >
                    {icpLoading ? '查询中…' : icp ? '刷新' : '查询备案'}
                  </Button>
                </div>
                {icpError ? (
                  <p className='text-sm text-destructive'>{icpError}</p>
                ) : icp?.records.length ? (
                  <ul className='divide-y rounded-md border'>
                    {icp.records.map((record, index) => (
                      <li key={index} className='flex flex-col gap-1 px-3 py-2'>
                        <div className='flex flex-wrap items-center gap-2'>
                          <span className='font-mono text-xs'>
                            {record.service_licence || record.domain}
                          </span>
                          {record.unit_name ? (
                            <span className='text-sm'>{record.unit_name}</span>
                          ) : null}
                        </div>
                        <span className='text-xs text-muted-foreground'>
                          {[
                            record.nature_name,
                            record.main_licence,
                            record.update_record_time,
                          ]
                            .filter(Boolean)
                            .join(' · ')}
                        </span>
                      </li>
                    ))}
                  </ul>
                ) : icp ? (
                  <p className='text-sm text-muted-foreground'>
                    未查询到备案信息
                  </p>
                ) : (
                  <p className='text-sm text-muted-foreground'>
                    未查询，点击右上角「查询备案」。
                  </p>
                )}
              </TabsContent>
            ) : null}

            {isVuln ? (
              <TabsContent
                value='evidence'
                className='mt-2 flex flex-col gap-4'
              >
                <div className='flex flex-wrap items-center gap-2'>
                  <SeverityBadge
                    severity={textOf(asset.attrs?.severity) || 'info'}
                  />
                  {asset.attrs?.cvss ? (
                    <Badge variant='outline' className='font-mono text-xs'>
                      CVSS {String(asset.attrs.cvss)}
                    </Badge>
                  ) : null}
                  {asset.attrs?.cve ? (
                    <Badge
                      variant='outline'
                      className='font-mono text-xs text-destructive'
                    >
                      {String(asset.attrs.cve)}
                    </Badge>
                  ) : null}
                  {asset.attrs?.cwe ? (
                    <span className='font-mono text-xs text-muted-foreground'>
                      {String(asset.attrs.cwe)}
                    </span>
                  ) : null}
                  {canWrite ? (
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      className='ms-auto'
                      onClick={openSuppress}
                    >
                      标记误报
                    </Button>
                  ) : null}
                </div>

                {asset.attrs?.description ? (
                  <p className='text-sm leading-relaxed whitespace-pre-wrap text-muted-foreground'>
                    {textOf(asset.attrs.description)}
                  </p>
                ) : null}

                {asset.attrs?.matched_url ? (
                  <div>
                    <h3 className='mb-1 text-sm font-medium'>触发 URL</h3>
                    <p className='rounded-md bg-muted px-2 py-1 font-mono text-xs break-all'>
                      {String(asset.attrs.matched_url)}
                    </p>
                  </div>
                ) : null}

                {curl ? (
                  <div>
                    <div className='mb-1 flex items-center justify-between'>
                      <h3 className='text-sm font-medium'>复现命令</h3>
                      <Button
                        type='button'
                        variant='ghost'
                        size='sm'
                        className='h-7 px-2'
                        onClick={() => {
                          void navigator.clipboard.writeText(curl)
                          toast.success('复现命令已复制')
                        }}
                      >
                        <CopyIcon />
                        复制
                      </Button>
                    </div>
                    <pre className='max-h-40 overflow-auto rounded-md bg-muted p-2 font-mono text-xs whitespace-pre-wrap'>
                      {curl}
                    </pre>
                  </div>
                ) : null}

                {request ? (
                  <div>
                    <h3 className='mb-1 text-sm font-medium'>请求</h3>
                    <EvidenceViewer
                      data={request}
                      title='请求'
                      maxHeight={240}
                    />
                  </div>
                ) : null}
                {response ? (
                  <div>
                    <h3 className='mb-1 text-sm font-medium'>响应</h3>
                    <EvidenceViewer
                      data={response}
                      title='响应'
                      maxHeight={240}
                    />
                  </div>
                ) : null}

                {references.length ? (
                  <div className='flex flex-col gap-1'>
                    <h3 className='text-sm font-medium'>参考链接</h3>
                    {references.map((reference, index) => {
                      const href = safeHttpUrl(reference)
                      return href ? (
                        <a
                          key={index}
                          href={href}
                          target='_blank'
                          rel='noopener noreferrer'
                          className='inline-flex items-center gap-1 text-sm break-all text-primary hover:underline'
                        >
                          {reference}
                          <ExternalLinkIcon className='size-3 shrink-0' />
                        </a>
                      ) : (
                        <span
                          key={index}
                          className='text-sm break-all text-muted-foreground'
                        >
                          {reference}
                        </span>
                      )
                    })}
                  </div>
                ) : null}

                {templateUrl ? (
                  <a
                    href={templateUrl}
                    target='_blank'
                    rel='noopener noreferrer'
                    className='inline-flex items-center gap-1 text-sm text-primary hover:underline'
                  >
                    查看模板源码
                    <ExternalLinkIcon className='size-3' />
                  </a>
                ) : null}
              </TabsContent>
            ) : null}
          </Tabs>
        ) : null}
      </DetailSheet>

      <Dialog open={suppressOpen} onOpenChange={setSuppressOpen}>
        <DialogContent className='sm:max-w-lg'>
          <DialogHeader>
            <DialogTitle>加入误报黑名单</DialogTitle>
            <DialogDescription>
              标记后该模板在该目标上的命中会被抑制。
            </DialogDescription>
          </DialogHeader>
          <div className='flex flex-col gap-3'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='suppress-target'>目标匹配</Label>
              <Input
                id='suppress-target'
                value={suppressForm.target}
                onChange={(event) =>
                  setSuppressForm((prev) => ({
                    ...prev,
                    target: event.target.value,
                  }))
                }
                className='font-mono'
              />
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='suppress-matcher'>Matcher</Label>
              <Input
                id='suppress-matcher'
                value={suppressForm.matcher}
                onChange={(event) =>
                  setSuppressForm((prev) => ({
                    ...prev,
                    matcher: event.target.value,
                  }))
                }
                className='font-mono'
              />
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='suppress-reason'>误报原因</Label>
              <Textarea
                id='suppress-reason'
                rows={3}
                value={suppressForm.reason}
                onChange={(event) =>
                  setSuppressForm((prev) => ({
                    ...prev,
                    reason: event.target.value,
                  }))
                }
              />
            </div>
          </div>
          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              onClick={() => setSuppressOpen(false)}
            >
              取消
            </Button>
            <Button
              type='button'
              onClick={() => suppressMutation.mutate()}
              disabled={
                suppressMutation.isPending ||
                !suppressForm.target.trim() ||
                !textOf(asset?.attrs?.template_id)
              }
            >
              {suppressMutation.isPending ? '提交中…' : '确认'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
