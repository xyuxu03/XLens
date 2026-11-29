import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { cancelAIRun, createAIAnalysis, createAIAssist, queryKeys } from '@/api'
import { LoaderCircleIcon, PlayIcon, SearchIcon } from 'lucide-react'
import { toast } from 'sonner'
import { formatDateTime } from '@/lib/format'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { DetailSheet, KeyValueList } from '@/components/shared'
import { useAIRuns } from '../query'
import { formatTokens, isRunActive, RUN_MODE_LABELS } from '../utils'
import { AIStatusBadge } from './ai-status-badge'

type RunsTabProps = {
  projectId?: string
  canWrite: boolean
}

/** 运行记录：发起资产分析 / Assist，查看 run 详情与取消 */
export function RunsTab({ projectId, canWrite }: RunsTabProps) {
  const queryClient = useQueryClient()
  const runsQuery = useAIRuns(projectId)
  const [assetId, setAssetId] = useState('')
  const [busy, setBusy] = useState<'analyze' | 'assist' | null>(null)
  const [detail, setDetail] = useState<Api.AI.Run | null>(null)

  const runs = runsQuery.data ?? []

  async function run(mode: 'analyze' | 'assist') {
    const id = assetId.trim()
    if (!id) {
      toast.warning('请输入要分析的资产 ID')
      return
    }
    setBusy(mode)
    try {
      if (mode === 'analyze') {
        await createAIAnalysis(id)
        toast.success('资产分析已完成')
      } else {
        await createAIAssist(id)
        toast.success('Assist 已启动，请在「审批」中处理建议动作')
      }
      setAssetId('')
      await queryClient.invalidateQueries({ queryKey: queryKeys.ai.all })
    } catch (error) {
      toast.error(
        getErrorMessage(
          error,
          mode === 'analyze' ? '资产分析失败' : 'Assist 启动失败'
        )
      )
    } finally {
      setBusy(null)
    }
  }

  async function cancel(run: Api.AI.Run) {
    try {
      await cancelAIRun(run.id)
      toast.success('已取消运行')
      await queryClient.invalidateQueries({ queryKey: queryKeys.ai.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '取消运行失败'))
    }
  }

  return (
    <div className='flex flex-col gap-4'>
      <Card>
        <CardHeader>
          <CardTitle>发起分析</CardTitle>
          <CardDescription>
            输入资产 ID，让模型分析该资产；Assist 会生成需要人工审批的写操作。
          </CardDescription>
        </CardHeader>
        <CardContent className='flex flex-wrap items-end gap-2'>
          <Input
            value={assetId}
            onChange={(event) => setAssetId(event.target.value)}
            placeholder='资产 ID（asset id）'
            aria-label='资产 ID'
            className='h-9 w-full max-w-md font-mono'
          />
          <Button
            type='button'
            size='sm'
            onClick={() => void run('analyze')}
            disabled={!canWrite || busy !== null}
          >
            {busy === 'analyze' ? (
              <LoaderCircleIcon className='animate-spin' />
            ) : (
              <SearchIcon />
            )}
            资产分析
          </Button>
          <Button
            type='button'
            size='sm'
            variant='outline'
            onClick={() => void run('assist')}
            disabled={!canWrite || busy !== null}
          >
            {busy === 'assist' ? (
              <LoaderCircleIcon className='animate-spin' />
            ) : (
              <PlayIcon />
            )}
            启动 Assist
          </Button>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            className='ms-auto'
            onClick={() => void runsQuery.refetch()}
            disabled={runsQuery.isFetching}
          >
            刷新
          </Button>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>运行记录</CardTitle>
          <CardDescription>共 {runs.length} 条</CardDescription>
        </CardHeader>
        <CardContent>
          {runs.length ? (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>模式</TableHead>
                  <TableHead>状态</TableHead>
                  <TableHead>模型</TableHead>
                  <TableHead className='text-end'>Token</TableHead>
                  <TableHead>缓存</TableHead>
                  <TableHead>创建</TableHead>
                  <TableHead className='text-end'>操作</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {runs.map((run) => (
                  <TableRow key={run.id}>
                    <TableCell className='text-sm'>
                      {RUN_MODE_LABELS[run.mode] ?? run.mode}
                    </TableCell>
                    <TableCell>
                      <AIStatusBadge status={run.status} />
                    </TableCell>
                    <TableCell className='max-w-40 truncate font-mono text-xs text-muted-foreground'>
                      {run.model || '—'}
                    </TableCell>
                    <TableCell className='text-end font-mono text-xs tabular-nums'>
                      {formatTokens(run.input_tokens + run.output_tokens)}
                    </TableCell>
                    <TableCell className='text-xs text-muted-foreground'>
                      {run.cache_hit ? '命中' : '—'}
                    </TableCell>
                    <TableCell className='text-xs whitespace-nowrap text-muted-foreground'>
                      {formatDateTime(run.created_at)}
                    </TableCell>
                    <TableCell className='text-end'>
                      <div className='flex justify-end gap-1'>
                        <Button
                          type='button'
                          variant='link'
                          size='sm'
                          className='h-8 px-1'
                          onClick={() => setDetail(run)}
                        >
                          详情
                        </Button>
                        {canWrite && isRunActive(run.status) ? (
                          <Button
                            type='button'
                            variant='ghost'
                            size='sm'
                            className='h-8 px-1 text-destructive'
                            onClick={() => void cancel(run)}
                          >
                            取消
                          </Button>
                        ) : null}
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : (
            <p className='py-12 text-center text-sm text-muted-foreground'>
              {runsQuery.isLoading ? '正在加载运行记录…' : '暂无运行记录'}
            </p>
          )}
        </CardContent>
      </Card>

      <DetailSheet
        open={detail !== null}
        onOpenChange={(open) => {
          if (!open) setDetail(null)
        }}
        title={detail ? `运行 ${detail.id.slice(0, 12)}…` : '运行详情'}
        description={
          detail
            ? `${RUN_MODE_LABELS[detail.mode] ?? detail.mode} · ${detail.status}`
            : undefined
        }
        width='2xl'
      >
        {detail ? (
          <div className='flex flex-col gap-4'>
            <KeyValueList
              columns={2}
              items={[
                {
                  id: 'id',
                  label: 'Run ID',
                  value: <span className='font-mono text-xs'>{detail.id}</span>,
                },
                {
                  id: 'project',
                  label: '项目',
                  value: (
                    <span className='font-mono text-xs'>
                      {detail.project_id}
                    </span>
                  ),
                },
                {
                  id: 'asset',
                  label: '资产',
                  value: (
                    <span className='font-mono text-xs'>
                      {detail.asset_id || '—'}
                    </span>
                  ),
                },
                {
                  id: 'scan',
                  label: '扫描',
                  value: (
                    <span className='font-mono text-xs'>
                      {detail.scan_id || '—'}
                    </span>
                  ),
                },
                { id: 'kind', label: '类型', value: detail.kind },
                {
                  id: 'mode',
                  label: '模式',
                  value: RUN_MODE_LABELS[detail.mode] ?? detail.mode,
                },
                {
                  id: 'provider',
                  label: 'Provider',
                  value: detail.provider || '—',
                },
                { id: 'model', label: '模型', value: detail.model || '—' },
                {
                  id: 'prompt',
                  label: 'Prompt 版本',
                  value: detail.prompt_version || '—',
                },
                { id: 'calls', label: '模型调用', value: detail.model_calls },
                {
                  id: 'input',
                  label: '输入 Token',
                  value: formatTokens(detail.input_tokens),
                },
                {
                  id: 'output',
                  label: '输出 Token',
                  value: formatTokens(detail.output_tokens),
                },
                {
                  id: 'cache',
                  label: '缓存命中',
                  value: detail.cache_hit ? '是' : '否',
                },
                { id: 'round', label: '审批轮次', value: detail.action_round },
                {
                  id: 'created',
                  label: '创建',
                  value: formatDateTime(detail.created_at),
                },
                {
                  id: 'finished',
                  label: '完成',
                  value: detail.finished_at
                    ? formatDateTime(detail.finished_at)
                    : '—',
                },
              ]}
            />
            {detail.summary ? (
              <div>
                <h3 className='mb-1 text-sm font-medium'>摘要</h3>
                <p className='text-sm whitespace-pre-wrap text-muted-foreground'>
                  {detail.summary}
                </p>
              </div>
            ) : null}
            {detail.error ? (
              <div>
                <h3 className='mb-1 text-sm font-medium text-destructive'>
                  错误
                </h3>
                <pre className='overflow-auto rounded-md bg-destructive/5 p-2 text-xs whitespace-pre-wrap text-destructive'>
                  {detail.error}
                </pre>
              </div>
            ) : null}
          </div>
        ) : null}
      </DetailSheet>
    </div>
  )
}
