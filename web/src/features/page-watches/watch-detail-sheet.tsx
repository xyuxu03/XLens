import { useState } from 'react'
import { LoaderCircleIcon, TriangleAlertIcon } from 'lucide-react'
import { formatDateTime } from '@/lib/format'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import {
  CopyableText,
  DetailSheet,
  KeyValueList,
  StatusBadge,
  badgeToneStyles,
} from '@/components/shared'
import {
  useObservationBody,
  useWatchDiff,
  useWatchLatestBody,
  useWatchObservations,
} from './query'
import {
  CHANGE_KIND_META,
  WATCH_KIND_LABELS,
  similarityPercent,
  watchIntervalLabel,
} from './utils'

type WatchDetailSheetProps = {
  watches: Api.PageWatch.Watch | null
  projectId: string
  /** admin/system_admin 才为 true：可查看正文与 diff；viewer 只见元数据 */
  canViewBody: boolean
  onOpenChange: (open: boolean) => void
}

/**
 * 监控详情：观测历史（元数据对所有角色可见）+ 原始正文与 diff
 * （仅 admin/system_admin —— 由 canViewBody 控制，与后端 403 一致）。
 *
 * 正文以 <pre> 纯文本渲染，绝不 innerHTML/HTML 解析：页面正文可能
 * 携带凭据或恶意脚本，只有文本节点是安全的。diff 截断时给出明确提示。
 */
export function WatchDetailSheet({
  watches: watch,
  projectId,
  canViewBody,
  onOpenChange,
}: WatchDetailSheetProps) {
  const observationsQuery = useWatchObservations(watch?.id, projectId)
  const observations = observationsQuery.data
  const items = Array.isArray(observations)
    ? observations
    : (observations?.items ?? [])

  const [bodyFor, setBodyFor] = useState<
    | {
        kind: 'latest'
      }
    | { kind: 'obs'; id: number }
    | null
  >(null)
  const [diffOpen, setDiffOpen] = useState(false)

  // 正文与 diff 仅在 admin 明确点击后才启用请求（viewer 侧按钮不渲染）。
  const latestBodyQuery = useWatchLatestBody(
    watch?.id,
    projectId,
    canViewBody && bodyFor?.kind === 'latest'
  )
  const obsBodyQuery = useObservationBody(
    watch?.id,
    bodyFor?.kind === 'obs' ? bodyFor.id : null,
    projectId,
    canViewBody && bodyFor?.kind === 'obs'
  )
  const diffQuery = useWatchDiff(
    watch?.id,
    projectId,
    items.length > 1 ? items[1]!.id : null,
    items.length > 0 ? items[0]!.id : null,
    canViewBody && diffOpen
  )

  const body =
    bodyFor?.kind === 'latest'
      ? (latestBodyQuery.data?.body ?? null)
      : bodyFor?.kind === 'obs'
        ? (obsBodyQuery.data?.body ?? null)
        : null
  const bodyBusy =
    bodyFor?.kind === 'latest'
      ? latestBodyQuery.isLoading
      : bodyFor?.kind === 'obs'
        ? obsBodyQuery.isLoading
        : false

  return (
    <DetailSheet
      open={watch !== null}
      onOpenChange={onOpenChange}
      title={
        watch
          ? `监控详情 · ${WATCH_KIND_LABELS[watch.kind] ?? watch.kind}`
          : '监控详情'
      }
      description={
        watch ? `${watch.url} · ${watchIntervalLabel(watch)}` : undefined
      }
      width='2xl'
    >
      {watch ? (
        <div className='flex flex-col gap-4'>
          <KeyValueList
            items={[
              {
                label: '监控 URL',
                value: <CopyableText value={watch.url} className='max-w-80' />,
              },
              {
                label: '最新正文哈希',
                value: (
                  <span className='font-mono text-xs'>
                    {watch.last_hash ? (
                      <CopyableText
                        value={watch.last_hash}
                        className='max-w-72'
                      />
                    ) : (
                      '尚未抓取'
                    )}
                  </span>
                ),
              },
              {
                label: '上次抓取',
                value: watch.last_fetched_at
                  ? `${formatDateTime(watch.last_fetched_at)} · HTTP ${watch.last_status ?? '—'}`
                  : '尚未抓取',
              },
              {
                label: '上次变化',
                value: watch.last_changed_at
                  ? formatDateTime(watch.last_changed_at)
                  : '—',
              },
            ]}
          />

          <section className='flex flex-col gap-2' aria-label='观测历史'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <h3 className='text-sm font-medium'>观测历史（元数据）</h3>
              {canViewBody ? (
                <div className='flex flex-wrap gap-2'>
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    onClick={() => {
                      setDiffOpen(true)
                      setBodyFor(null)
                    }}
                  >
                    对比最近两次
                  </Button>
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    onClick={() => {
                      setBodyFor({ kind: 'latest' })
                      setDiffOpen(false)
                    }}
                  >
                    查看最新正文
                  </Button>
                </div>
              ) : (
                <p className='text-xs text-muted-foreground'>
                  正文与对比仅管理员可见
                </p>
              )}
            </div>
            <div
              className='overflow-x-auto rounded-md border'
              role='region'
              aria-label='观测历史表格'
              tabIndex={0}
            >
              <Table>
                <TableHeader className='bg-muted/40'>
                  <TableRow>
                    <TableHead scope='col' className='w-20'>
                      状态码
                    </TableHead>
                    <TableHead scope='col' className='w-24'>
                      变化
                    </TableHead>
                    <TableHead scope='col' className='w-20'>
                      相似度
                    </TableHead>
                    <TableHead scope='col' className='w-20'>
                      长度
                    </TableHead>
                    <TableHead scope='col' className='w-36'>
                      抓取时间
                    </TableHead>
                    <TableHead scope='col'>正文哈希</TableHead>
                    <TableHead scope='col' className='w-24'>
                      <span className='sr-only'>正文操作</span>
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {items.length === 0 ? (
                    <TableRow>
                      <TableCell
                        colSpan={7}
                        className='h-20 text-center text-sm text-muted-foreground'
                      >
                        {observationsQuery.isLoading
                          ? '正在加载观测…'
                          : '暂无观测：固定管线尚无抓取记录'}
                      </TableCell>
                    </TableRow>
                  ) : (
                    items.map((observation) => {
                      const meta =
                        CHANGE_KIND_META[observation.change_kind] ??
                        CHANGE_KIND_META.unchanged
                      return (
                        <TableRow key={observation.id}>
                          <TableCell className='font-mono text-xs'>
                            {observation.status_code}
                          </TableCell>
                          <TableCell>
                            <Badge
                              variant='outline'
                              className={cn(
                                'text-xs',
                                badgeToneStyles({ tone: meta.tone })
                              )}
                            >
                              {meta.label}
                            </Badge>
                          </TableCell>
                          <TableCell className='text-xs tabular-nums'>
                            {similarityPercent(observation.similarity)}
                          </TableCell>
                          <TableCell className='text-xs tabular-nums'>
                            {observation.length.toLocaleString('zh-CN')}
                          </TableCell>
                          <TableCell className='text-xs whitespace-nowrap text-muted-foreground'>
                            {formatDateTime(observation.fetched_at)}
                          </TableCell>
                          <TableCell>
                            <span
                              className='block max-w-40 truncate font-mono text-xs'
                              title={observation.body_hash}
                            >
                              {observation.body_hash.slice(0, 16)}…
                            </span>
                          </TableCell>
                          <TableCell>
                            {canViewBody ? (
                              <Button
                                type='button'
                                variant='link'
                                size='sm'
                                className='h-8 px-1'
                                onClick={() => {
                                  setBodyFor({
                                    kind: 'obs',
                                    id: observation.id,
                                  })
                                  setDiffOpen(false)
                                }}
                              >
                                正文
                              </Button>
                            ) : (
                              <StatusBadge status='disabled' />
                            )}
                          </TableCell>
                        </TableRow>
                      )
                    })
                  )}
                </TableBody>
              </Table>
            </div>
          </section>

          {canViewBody && bodyFor ? (
            <section className='flex flex-col gap-2' aria-label='观测正文'>
              <h3 className='text-sm font-medium'>
                {bodyFor.kind === 'latest'
                  ? '最新正文（纯文本）'
                  : `观测 #${bodyFor.id} 正文（纯文本）`}
              </h3>
              <BodyPane busy={bodyBusy} body={body} />
            </section>
          ) : null}

          {canViewBody && diffOpen ? (
            <section className='flex flex-col gap-2' aria-label='两次观测对比'>
              <h3 className='text-sm font-medium'>两次最新观测对比</h3>
              {diffQuery.isLoading ? (
                <p className='flex items-center gap-2 text-sm text-muted-foreground'>
                  <LoaderCircleIcon
                    className='size-4 animate-spin'
                    aria-hidden='true'
                  />
                  正在生成对比…
                </p>
              ) : diffQuery.data ? (
                <div className='flex flex-col gap-2'>
                  <p className='text-xs text-muted-foreground'>
                    相似度 {similarityPercent(diffQuery.data.similarity)} · 从{' '}
                    {diffQuery.data.from_length.toLocaleString('zh-CN')}{' '}
                    字节改为 {diffQuery.data.to_length.toLocaleString('zh-CN')}{' '}
                    字节
                  </p>
                  {diffQuery.data.truncated ? (
                    <Alert>
                      <TriangleAlertIcon className='size-4' />
                      <AlertDescription>
                        对比内容过大，已截断（无界运行开销不安全）；如需完整对比，
                        请用导出或在服务器端调整阈值。
                      </AlertDescription>
                    </Alert>
                  ) : null}
                  {diffQuery.data.diff ? (
                    <pre className='max-h-80 overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs break-words whitespace-pre-wrap focus-visible:outline-2 focus-visible:outline-ring'>
                      {diffQuery.data.diff}
                    </pre>
                  ) : (
                    <p className='text-sm text-muted-foreground'>
                      两次正文无差异
                    </p>
                  )}
                </div>
              ) : diffQuery.error ? (
                <Alert variant='destructive'>
                  <TriangleAlertIcon className='size-4' />
                  <AlertDescription>
                    {diffQuery.error.message || '对比生成失败'}
                  </AlertDescription>
                </Alert>
              ) : null}
            </section>
          ) : null}
        </div>
      ) : null}
    </DetailSheet>
  )
}

/** 纯文本正文面板：文本节点渲染，永不解析 HTML。 */
function BodyPane({ busy, body }: { busy: boolean; body: string | null }) {
  if (busy) {
    return (
      <p className='flex items-center gap-2 text-sm text-muted-foreground'>
        <LoaderCircleIcon className='size-4 animate-spin' aria-hidden='true' />
        正在加载正文…
      </p>
    )
  }
  if (body === null) {
    return <p className='text-sm text-muted-foreground'>正文尚未就绪</p>
  }
  return (
    <pre className='max-h-96 overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs break-words whitespace-pre-wrap focus-visible:outline-2 focus-visible:outline-ring'>
      {body}
    </pre>
  )
}
